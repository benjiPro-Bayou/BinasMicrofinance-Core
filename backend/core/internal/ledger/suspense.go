package ledger

import (
	"context"
	"net/http"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// suspense reads items with the names of what they point to.
func suspense(ctx context.Context, q database.Querier, where string, args ...any) ([]coreapi.SuspenseItem, error) {
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `
		SELECT s.id, s.version, s.office_id, s.currency, s.direction, s.amount::text, s.account_id, s.from_account_id, s.received_on, s.reference, s.known, s.owner_id, s.due_on,
			s.entry_id, (SELECT number FROM ledger.entry e WHERE e.id = s.entry_id), s.solution, s.solved_on, s.solved_entry_id, (SELECT number FROM ledger.entry e WHERE e.id = s.solved_entry_id)
		FROM ledger.suspense s WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	var places, accounts []uuid.UUID
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (s coreapi.SuspenseItem, err error) {
		var solved *uuid.UUID
		var number *int64
		err = r.Scan(&s.Id, &s.Version, &s.Office.Id, &s.Currency, &s.Direction, &s.Amount, &s.Account.Id, &s.FromAccount.Id, &s.ReceivedOn, &s.Reference, &s.Known, &s.Owner.Id, &s.DueOn,
			&s.Entry.Id, &s.Entry.Number, &s.Solution, &s.SolvedOn, &solved, &number)
		if solved != nil && number != nil {
			s.SolvedEntry = &coreapi.LedgerBooked{Id: *solved, Number: *number}
		}
		end := today
		if s.SolvedOn != nil {
			end = *s.SolvedOn
		}
		s.Days, s.Late = s.ReceivedOn.DaysTo(end), s.DueOn.Before(end)
		places, accounts = append(places, s.Office.Id, s.Owner.Id), append(accounts, s.Account.Id, s.FromAccount.Id)
		return s, err
	})
	if err != nil {
		return nil, err
	}
	names, err := organisation.RecordNames(ctx, q, places)
	if err != nil {
		return nil, err
	}
	books, err := Names(ctx, q, accounts)
	if err != nil {
		return nil, err
	}
	write := writer(ctx, q)
	for n := range list {
		s := &list[n]
		s.Office.Name, s.Owner.Name, s.Account.Name, s.FromAccount.Name = names[s.Office.Id], names[s.Owner.Id], books[s.Account.Id], books[s.FromAccount.Id]
		if err := write(s.Currency, &s.Amount); err != nil {
			return nil, err
		}
	}
	if list == nil {
		list = []coreapi.SuspenseItem{}
	}
	return list, nil
}

func readSuspense(ctx context.Context, q database.Querier, id uuid.UUID) (*coreapi.SuspenseItem, error) {
	list, err := suspense(ctx, q, `s.id = $1`, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], reach.Check(ctx, list[0].Office.Id)
}

func ReadSuspense(ctx context.Context, q database.Querier, id uuid.UUID) (coreapi.SuspenseItem, error) {
	s, err := readSuspense(ctx, q, id)
	if err == nil && s == nil {
		err = record.NotFound
	}
	if err != nil {
		return coreapi.SuspenseItem{}, err
	}
	return *s, nil
}

// SuspenseItems lists what waits, what is past its last day first, or what
// was solved, the newest first.
func SuspenseItems(ctx context.Context, q database.Querier, p coreapi.ListSuspenseParams) (coreapi.SuspenseList, error) {
	out := coreapi.SuspenseList{Items: []coreapi.SuspenseItem{}, Sums: []coreapi.SuspenseSum{}}
	where, err := offices(ctx, q, p.Below)
	if err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	at, after, err := readPlace(p.Cursor)
	if err != nil {
		return out, err
	}
	state := coreapi.ListSuspenseParamsStateSuspenseOpen
	if p.State != nil {
		state = *p.State
	}
	limit := listing.Limit(p.Limit)
	filter := ` AND ($3::uuid[] IS NULL OR s.office_id = ANY($3)) AND ($4::uuid IS NULL OR s.owner_id = $4)
		AND NOT EXISTS (SELECT FROM unnest($5::text[]) w WHERE strpos(lower(concat_ws(' ', s.reference, s.known, trim_scale(s.amount))), w) = 0)`
	switch state {
	case coreapi.ListSuspenseParamsStateSuspenseSolved:
		out.Items, err = suspense(ctx, q, `s.solved_on IS NOT NULL AND ($1::date IS NULL OR (s.solved_on, s.id) < ($1, $2::uuid))`+filter+` ORDER BY s.solved_on DESC, s.id DESC LIMIT $6`,
			at, after, where, p.Owner, listing.Words(p.Search), limit+1)
	default:
		var before *day.Date
		if state == coreapi.ListSuspenseParamsStateSuspenseLate {
			before = &today
		}
		out.Items, err = suspense(ctx, q, `s.solved_on IS NULL AND ($1::date IS NULL OR (s.due_on, s.id) > ($1, $2::uuid))`+filter+` AND ($7::date IS NULL OR s.due_on < $7) ORDER BY s.due_on, s.id LIMIT $6`,
			at, after, where, p.Owner, listing.Words(p.Search), limit+1, before)
	}
	if err != nil {
		return out, err
	}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		last := out.Items[limit-1]
		sort := last.DueOn
		if last.SolvedOn != nil {
			sort = *last.SolvedOn
		}
		out.Next = listing.Cursor{Sort: sort.String(), ID: last.Id}.Text()
	}
	rows, err := q.Query(ctx, `
		SELECT currency, coalesce(sum(amount) FILTER (WHERE direction = 'in'), 0)::text, coalesce(sum(amount) FILTER (WHERE direction = 'out'), 0)::text,
			count(*), count(*) FILTER (WHERE due_on < $1), max($1::date - received_on)
		FROM ledger.suspense WHERE solved_on IS NULL AND ($2::uuid[] IS NULL OR office_id = ANY($2)) GROUP BY 1 ORDER BY 1`, today, where)
	if err != nil {
		return out, err
	}
	var x coreapi.SuspenseSum
	var open, late, oldest int
	if _, err = pgx.ForEachRow(rows, []any{&x.Currency, &x.In, &x.Out, &open, &late, &oldest}, func() error {
		out.Sums, out.Open, out.Late, out.Oldest = append(out.Sums, x), out.Open+open, out.Late+late, max(out.Oldest, oldest)
		return nil
	}); err != nil {
		return out, err
	}
	write := writer(ctx, q)
	for n := range out.Sums {
		if err := write(out.Sums[n].Currency, &out.Sums[n].In, &out.Sums[n].Out); err != nil {
			return out, err
		}
	}
	return out, nil
}

func owner(ctx context.Context, tx pgx.Tx, c change.Record, id, office uuid.UUID, due day.Date) error {
	if due.Before(c.BusinessDate) {
		return httpapi.Wrong("due_on", "due_past", "the last day is today or later")
	}
	return organisation.OfficerFor(ctx, tx, "owner_id", id, office)
}

// PutAside books money that nobody can match yet on the account for it, and
// keeps who looks after it and until when.
func PutAside(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.SuspenseInput) (coreapi.SuspenseBooked, error) {
	var none coreapi.SuspenseBooked
	in.Reference = noEmpty(in.Reference)
	if err := record.Texts(map[string]*string{"reference": in.Reference, "known": &in.Known}); err != nil {
		return none, err
	}
	if err := organisation.OpenOffice(ctx, tx, "office_id", in.OfficeId); err != nil {
		return none, err
	}
	if err := owner(ctx, tx, c, in.OwnerId, in.OfficeId, in.DueOn); err != nil {
		return none, err
	}
	if c.BusinessDate.Before(in.ReceivedOn) {
		return none, httpapi.Wrong("received_on", "date_later", "the day is not after the business date")
	}
	currency, err := organisation.ActiveCurrency(ctx, tx, "currency", in.Currency)
	if err != nil {
		return none, err
	}
	amount, err := money.Parse(in.Amount, currency)
	if err != nil || !amount.IsPositive() {
		return none, httpapi.Wrong("amount", "amount_wrong", "write an amount above zero with the decimals of the currency")
	}
	aside, err := AccountFor(ctx, tx, Suspense)
	if err != nil {
		return none, err
	}
	from, err := account(ctx, tx, in.AccountId)
	if err != nil {
		return none, err
	}
	side, lines := "debit", []Line{{Office: in.OfficeId, Account: in.AccountId, Debit: amount}, {Office: in.OfficeId, Account: aside, Credit: amount}}
	if in.Direction == coreapi.MoneyOut {
		side, lines = "credit", []Line{{Office: in.OfficeId, Account: aside, Debit: amount}, {Office: in.OfficeId, Account: in.AccountId, Credit: amount}}
	}
	// The other side is where the money lies, or the account that the opening
	// balances of the old system went through.
	opened, err := chosen(ctx, tx, OpeningBalances)
	if err != nil {
		return none, err
	}
	if from == nil || !takes(*from, side) && (from.Id != opened || from.Status != coreapi.LedgerAccountStatusActive) {
		return none, httpapi.Wrong("account_id", "account_not_manual", "this account does not take this side by hand")
	}
	if err := moves(ctx, tx, c, in.Currency, amount.Decimal()); err != nil {
		return none, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return none, err
	}
	e := Entry{Source: "suspense.added", SourceID: id, Office: in.OfficeId, Comment: in.Known, Lines: lines}
	if in.Reference != nil {
		e.Reference = *in.Reference
	}
	b, err := Post(ctx, tx, c, e)
	if err != nil {
		return none, err
	}
	_, err = record.Save(ctx, tx, c, audit.Line{Record: "ledger.suspense", ID: id, Office: in.OfficeId}, 0, byConstraint,
		func() (*coreapi.SuspenseItem, error) { return readSuspense(ctx, tx, id) }, func() error {
			_, err := tx.Exec(ctx, `
				INSERT INTO ledger.suspense (id, office_id, currency, direction, amount, account_id, from_account_id, received_on, reference, known, owner_id, due_on, entry_id, version, change_id)
				VALUES ($1, $2, $3, $4, $5::numeric, $6, $7, $8, $9, $10, $11, $12, $13, 1, $14)`,
				id, in.OfficeId, in.Currency, in.Direction, amount.Decimal().String(), aside, in.AccountId, in.ReceivedOn, in.Reference, in.Known, in.OwnerId, in.DueOn, b.ID, c.ID)
			return err
		})
	return coreapi.SuspenseBooked{Id: id, Entry: coreapi.LedgerBooked{Id: b.ID, Number: b.Number}}, err
}

var errSolved = problem(http.StatusConflict, "solved_already", "this money was moved to where it belongs already")

// waiting gives an item that is not solved.
func waiting(ctx context.Context, tx pgx.Tx, id uuid.UUID) (*coreapi.SuspenseItem, error) {
	s, err := readSuspense(ctx, tx, id)
	switch {
	case err != nil:
		return nil, err
	case s == nil:
		return nil, record.NotFound
	case s.SolvedOn != nil:
		return nil, errSolved
	}
	return s, nil
}

func SaveSuspense(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.SuspenseChange) (int, error) {
	s, err := waiting(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if err := record.Texts(map[string]*string{"known": &in.Known}); err != nil {
		return 0, err
	}
	if err := owner(ctx, tx, c, in.OwnerId, s.Office.Id, in.DueOn); err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: "ledger.suspense", ID: id, Office: s.Office.Id}, in.Version, byConstraint,
		func() (*coreapi.SuspenseItem, error) { return readSuspense(ctx, tx, id) }, func() error {
			return updated(tx.Exec(ctx, `UPDATE ledger.suspense SET known = $3, owner_id = $4, due_on = $5, change_id = $6, version = version + 1 WHERE id = $1 AND version = $2 AND solved_on IS NULL`,
				id, in.Version, in.Known, in.OwnerId, in.DueOn, c.ID))
		})
}

func updated(done interface{ RowsAffected() int64 }, err error) error {
	if err == nil && done.RowsAffected() == 0 {
		return record.ErrVersion
	}
	return err
}

// Solve moves the whole amount to one or more accounts. Money that belongs to
// a client goes to the account of the client once there are accounts (2D).
func Solve(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.SuspenseSolution) (coreapi.LedgerBooked, error) {
	var none coreapi.LedgerBooked
	// Two people who solve the same one: the second one waits here and hears it.
	if _, err := tx.Exec(ctx, `SELECT FROM ledger.suspense WHERE id = $1 FOR UPDATE`, id); err != nil {
		return none, err
	}
	s, err := waiting(ctx, tx, id)
	if err != nil {
		return none, err
	}
	if s.Version != in.Version {
		return none, record.Changed
	}
	if err := record.Texts(map[string]*string{"comment": &in.Comment}); err != nil {
		return none, err
	}
	currency, err := organisation.Currency(ctx, tx, s.Currency)
	if err != nil {
		return none, err
	}
	whole, err := money.Parse(s.Amount, currency)
	if err != nil {
		return none, err
	}
	all, err := Accounts(ctx, tx)
	if err != nil {
		return none, err
	}
	side, first := "credit", Line{Office: s.Office.Id, Account: s.Account.Id, Debit: whole}
	if s.Direction == coreapi.MoneyOut {
		side, first = "debit", Line{Office: s.Office.Id, Account: s.Account.Id, Credit: whole}
	}
	e := Entry{Source: "suspense.solved", SourceID: id, Office: s.Office.Id, Comment: in.Comment, Lines: []Line{first}}
	sum := decimal.Zero
	for n, p := range in.Parts {
		at := "parts." + strconv.Itoa(n) + "."
		i := slices.IndexFunc(all, func(a coreapi.LedgerAccount) bool { return a.Id == p.AccountId })
		if i < 0 || !takes(all[i], side) {
			return none, httpapi.Wrong(at+"account_id", "account_not_manual", "this account does not take this side by hand")
		}
		amount, err := money.Parse(p.Amount, currency)
		if err != nil || !amount.IsPositive() {
			return none, httpapi.Wrong(at+"amount", "amount_wrong", "write an amount above zero with the decimals of the currency")
		}
		l := Line{Office: s.Office.Id, Account: p.AccountId, Credit: amount}
		if side == "debit" {
			l = Line{Office: s.Office.Id, Account: p.AccountId, Debit: amount}
		}
		e.Lines, sum = append(e.Lines, l), sum.Add(amount.Decimal())
	}
	if !sum.Equal(whole.Decimal()) {
		return none, httpapi.Wrong("parts", "parts_not_whole", "the parts together must be the whole amount")
	}
	if err := moves(ctx, tx, c, s.Currency, sum); err != nil {
		return none, err
	}
	b, err := Post(ctx, tx, c, e)
	if err != nil {
		return none, err
	}
	_, err = record.Save(ctx, tx, c, audit.Line{Record: "ledger.suspense", ID: id, Office: s.Office.Id}, in.Version, byConstraint,
		func() (*coreapi.SuspenseItem, error) { return readSuspense(ctx, tx, id) }, func() error {
			return updated(tx.Exec(ctx, `UPDATE ledger.suspense SET solution = $3, solved_on = $4, solved_entry_id = $5, change_id = $6, version = version + 1 WHERE id = $1 AND version = $2 AND solved_on IS NULL`,
				id, in.Version, in.Comment, c.BusinessDate, b.ID, c.ID))
		})
	return coreapi.LedgerBooked{Id: b.ID, Number: b.Number}, err
}
