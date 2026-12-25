// Package matching lays the statement of a bank, a mobile money company or a
// payment switch beside the books. Lines that fit are tied together; every
// other line has an owner and a last day (A4.9).
package matching

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// How the audit trail calls the records.
const (
	sourceRecord = "matching.source"
	lineRecord   = "matching.line"
	matchRecord  = "matching.match"
)

// LoadRight is what somebody needs to bring in a statement.
const LoadRight action.Name = "matching.line.save"

func Actions() []action.Definition {
	needs := []action.Name{"organisation.office.view", "ledger.account.view", "matching.line.view"}
	return []action.Definition{
		{Name: "matching.line.view", Kind: action.View, Text: "See statements of banks and companies beside the books"},
		{Name: "matching.source.save", Kind: action.Change, Text: "Add or change an account at a bank or a company", Needs: append(needs, "organisation.employee.view")},
		{Name: "matching.line.save", Kind: action.Change, Text: "Load a statement, and give a line another owner or last day", Needs: needs},
		// It ties only lines that fit by themselves. It books nothing.
		{Name: "matching.source.run", Kind: action.Change, Check: action.Apart, Text: "Let the system match what fits", Needs: needs},
		{Name: "matching.match.add", Kind: action.Change, Text: "Match lines by hand", Needs: needs},
		{Name: "matching.match.undo", Kind: action.Change, Text: "Undo a match", Needs: needs},
		{Name: "matching.line.book", Kind: action.Money, Text: "Book a line of a statement that the books do not have", Needs: needs},
	}
}

func problem(code, message string) httpapi.Problem {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var (
	errSourceClosed = problem("statement_account_closed", "this account at the bank or company is closed here")
	errMatched      = problem("matched_already", "one of these lines is matched already")
	errUndone       = problem("match_undone", "this match was undone already")
	errSums         = httpapi.Wrong("lines", "match_sums", "the statement and the books must have the same sum")
	// ErrTwice: the same line of the bank came before.
	ErrTwice = httpapi.Wrong("number", "line_twice", "this line of the statement is here already")
)

var byConstraint = map[string]error{
	"source_name": httpapi.Wrong("name", "name_used", "another account has this name"),
	"source_pkey": record.Changed,
	"line_twice":  ErrTwice,
}

func inWords(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && byConstraint[pg.ConstraintName] != nil {
		return byConstraint[pg.ConstraintName]
	}
	return err
}

// Names gives the names of the records of this module among these keys.
func Names(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `SELECT id, name FROM matching.source WHERE id = ANY($1)
		UNION ALL SELECT id, coalesce(number, 'Entry ' || entry_number) || ', ' || trim_scale(amount) FROM matching.line WHERE id = ANY($1)`, ids)
}

// source is an account at a bank, as this module works with it.
type source struct {
	coreapi.MatchingSource
	collected *time.Time
}

func sources(ctx context.Context, q database.Querier, where string, args ...any) ([]source, error) {
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `
		SELECT s.id, s.version, s.name, s.kind, s.account_id, s.office_id, s.below, s.currency, s.starts_on, s.owner_id, s.days, s.status, s.collected_at, o.statement, o.books, o.late, o.oldest,
			(SELECT max(l.date) FROM matching.line l WHERE l.source_id = s.id AND l.side = 'statement')
		FROM matching.source s, LATERAL (SELECT count(*) FILTER (WHERE side = 'statement') AS statement, count(*) FILTER (WHERE side = 'books') AS books,
			count(*) FILTER (WHERE due_on < $1) AS late, coalesce(max($1::date - date), 0) AS oldest FROM matching.line l WHERE l.source_id = s.id AND l.match_id IS NULL) o
		WHERE `+where, append([]any{today}, args...)...)
	if err != nil {
		return nil, err
	}
	var places, accounts []uuid.UUID
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (s source, err error) {
		err = r.Scan(&s.Id, &s.Version, &s.Name, &s.Kind, &s.Account.Id, &s.Office.Id, &s.Below, &s.Currency, &s.StartsOn, &s.Owner.Id, &s.Days, &s.Status, &s.collected,
			&s.OpenStatement, &s.OpenBooks, &s.Late, &s.Oldest, &s.LastStatement)
		places, accounts = append(places, s.Office.Id, s.Owner.Id), append(accounts, s.Account.Id)
		return s, err
	})
	if err != nil {
		return nil, err
	}
	names, err := organisation.RecordNames(ctx, q, places)
	if err != nil {
		return nil, err
	}
	books, err := ledger.Names(ctx, q, accounts)
	if err != nil {
		return nil, err
	}
	for n := range list {
		s := &list[n]
		s.Office.Name, s.Owner.Name, s.Account.Name = names[s.Office.Id], names[s.Owner.Id], books[s.Account.Id]
	}
	return list, nil
}

// readSource gives one account, or nothing.
func readSource(ctx context.Context, q database.Querier, id uuid.UUID) (*source, error) {
	list, err := sources(ctx, q, `s.id = $2`, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], reach.Check(ctx, list[0].Office.Id)
}

func theSource(ctx context.Context, q database.Querier, id uuid.UUID) (source, error) {
	s, err := readSource(ctx, q, id)
	if err == nil && s == nil {
		err = record.NotFound
	}
	if err != nil {
		return source{}, err
	}
	return *s, nil
}

func Sources(ctx context.Context, q database.Querier) (coreapi.MatchingSourceList, error) {
	out := coreapi.MatchingSourceList{Items: []coreapi.MatchingSource{}}
	list, err := sources(ctx, q, `($2::uuid[] IS NULL OR s.office_id = ANY($2)) ORDER BY s.status, lower(s.name)`, reach.List(ctx))
	for _, s := range list {
		out.Items = append(out.Items, s.MatchingSource)
	}
	return out, err
}

// offices are those whose entries belong to the account.
func (s source) offices(ctx context.Context, q database.Querier) ([]uuid.UUID, error) {
	return officesOf(ctx, q, s.Office.Id, s.Below)
}

func officesOf(ctx context.Context, q database.Querier, office uuid.UUID, below bool) ([]uuid.UUID, error) {
	if !below {
		return []uuid.UUID{office}, nil
	}
	return organisation.OfficesBelow(ctx, q, office)
}

func SaveSource(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.MatchingSourceInput) (int, error) {
	if err := record.Texts(map[string]*string{"name": &in.Name}); err != nil {
		return 0, err
	}
	// Two people who add an account for the same offices wait for each other.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7310052)`); err != nil {
		return 0, err
	}
	old, err := readSource(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if old != nil && (old.Account.Id != in.AccountId || old.Office.Id != in.OfficeId || old.Below != in.Below || old.Currency != in.Currency || old.StartsOn != in.StartsOn) {
		return 0, httpapi.Wrong("account_id", "statement_account_fixed", "the account, office, currency and first day stay as they are")
	}
	if old == nil {
		if err := organisation.OpenOffice(ctx, tx, "office_id", in.OfficeId); err != nil {
			return 0, err
		}
		if _, err := organisation.ActiveCurrency(ctx, tx, "currency", in.Currency); err != nil {
			return 0, err
		}
		if err := bookable(ctx, tx, in.AccountId); err != nil {
			return 0, err
		}
	}
	if in.Status == coreapi.MatchingSourceInputStatusActive {
		if err := alone(ctx, tx, id, in); err != nil {
			return 0, err
		}
	}
	if err := organisation.OfficerFor(ctx, tx, "owner_id", in.OwnerId, in.OfficeId); err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: sourceRecord, ID: id, Office: in.OfficeId}, in.Version, byConstraint,
		func() (*coreapi.MatchingSource, error) {
			s, err := readSource(ctx, tx, id)
			if s == nil {
				return nil, err
			}
			return &s.MatchingSource, err
		}, func() error {
			return record.Write(ctx, tx, in.Version, `
				INSERT INTO matching.source (id, name, kind, account_id, office_id, below, currency, starts_on, owner_id, days, status, change_id, version)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13 + 1)`, `
				UPDATE matching.source SET name = $2, kind = $3, owner_id = $9, days = $10, status = $11, change_id = $12, version = version + 1
				WHERE id = $1 AND version = $13 AND account_id = $4 AND office_id = $5 AND below = $6 AND currency = $7 AND starts_on = $8`,
				id, in.Name, in.Kind, in.AccountId, in.OfficeId, in.Below, in.Currency, in.StartsOn, in.OwnerId, in.Days, in.Status, c.ID)
		})
}

// bookable refuses an account that no statement can fit.
func bookable(ctx context.Context, q database.Querier, id uuid.UUID) error {
	all, err := ledger.Accounts(ctx, q)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(all, func(a coreapi.LedgerAccount) bool { return a.Id == id })
	switch {
	case at < 0:
		return httpapi.Wrong("account_id", "account_unknown", "there is no such account")
	case all[at].Header:
		return httpapi.Wrong("account_id", "account_header", "a header takes no entries")
	case all[at].Kind != coreapi.Asset && all[at].Kind != coreapi.Liability:
		return httpapi.Wrong("account_id", "statement_account_kind", "money at a bank or a company is an asset or a liability")
	}
	return nil
}

// alone refuses an account whose entries another one has already, because a
// line of the ledger lies beside one statement only.
func alone(ctx context.Context, tx pgx.Tx, id uuid.UUID, in coreapi.MatchingSourceInput) error {
	mine, err := officesOf(ctx, tx, in.OfficeId, in.Below)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT office_id, below FROM matching.source WHERE id <> $1 AND status = 'active' AND account_id = $2 AND currency = $3`, id, in.AccountId, in.Currency)
	if err != nil {
		return err
	}
	type place struct {
		Office uuid.UUID
		Below  bool
	}
	others, err := pgx.CollectRows(rows, pgx.RowToStructByPos[place])
	if err != nil {
		return err
	}
	for _, o := range others {
		theirs, err := officesOf(ctx, tx, o.Office, o.Below)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(theirs, func(x uuid.UUID) bool { return slices.Contains(mine, x) }) {
			return httpapi.Wrong("account_id", "statement_account_twice", "another account has the entries of these offices already")
		}
	}
	return nil
}

// ActiveSource finds an account by its name, for the rows of a file.
func ActiveSource(ctx context.Context, q database.Querier, name string) (uuid.UUID, error) {
	var id uuid.UUID
	err := q.QueryRow(ctx, `SELECT id FROM matching.source WHERE lower(name) = lower($1) AND status = 'active'`, strings.TrimSpace(name)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return id, httpapi.Wrong("source", "not_found", "there is no open account with the name "+name)
	}
	return id, err
}
