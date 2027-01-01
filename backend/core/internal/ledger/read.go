package ledger

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// BySystem stands in "by" for what no person did. For a person it holds the
// key, which the caller puts into words.
const BySystem = "The system"

// entries reads whole entries, the newest business date first.
func entries(ctx context.Context, q database.Querier, where string, args ...any) ([]coreapi.LedgerEntry, error) {
	rows, err := q.Query(ctx, `
		SELECT e.id, e.number, e.kind, e.source, e.business_date, uuid_extract_timestamp(e.id), e.office_id, e.rule_id, e.reference, e.comment, e.payment,
			c.actor_kind, c.actor_id, r.reversed_by, (SELECT number FROM ledger.entry x WHERE x.id = r.reversed_by), b.entry_id, (SELECT number FROM ledger.entry x WHERE x.id = b.entry_id)
		FROM ledger.entry e JOIN platform.change c ON c.id = e.change_id
			LEFT JOIN ledger.reversal r ON r.entry_id = e.id LEFT JOIN ledger.reversal b ON b.reversed_by = e.id
		WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	var ids, offices, ruled []uuid.UUID
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (e coreapi.LedgerEntry, err error) {
		var rule, undoneBy, undoes *uuid.UUID
		var undoneNumber, undoesNumber *int64
		var payment []byte
		var actor uuid.UUID
		err = row.Scan(&e.Id, &e.Number, &e.Kind, &e.Source, &e.Date, &e.BookedAt, &e.Office.Id, &rule, &e.Reference, &e.Comment, &payment, &e.By, &actor,
			&undoneBy, &undoneNumber, &undoes, &undoesNumber)
		if err != nil {
			return e, err
		}
		if e.By == "user" {
			e.By = actor.String()
		} else {
			e.By = BySystem
		}
		if rule != nil {
			e.Rule = &coreapi.Named{Id: *rule}
			ruled = append(ruled, *rule)
		}
		if undoneBy != nil {
			e.ReversedBy = &coreapi.LedgerBooked{Id: *undoneBy, Number: *undoneNumber}
		}
		if undoes != nil {
			e.Reverses = &coreapi.LedgerBooked{Id: *undoes, Number: *undoesNumber}
		}
		if payment != nil {
			if err := json.Unmarshal(payment, &e.Payment); err != nil {
				return e, err
			}
		}
		e.MayReverse = undoneBy == nil && (e.Kind == coreapi.LedgerEntryKindManual || e.Kind == coreapi.LedgerEntryKindOpening)
		e.Lines = []coreapi.LedgerLine{}
		ids, offices = append(ids, e.Id), append(offices, e.Office.Id)
		return e, nil
	})
	if err != nil {
		return nil, err
	}
	lines, err := readLines(ctx, q, `l.entry_id = ANY($1) ORDER BY l.entry_id, l.number`, ids)
	if err != nil {
		return nil, err
	}
	names, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	rules, err := Names(ctx, q, ruled)
	if err != nil {
		return nil, err
	}
	for n := range list {
		e := &list[n]
		e.Office.Name = names[e.Office.Id]
		if e.Rule != nil {
			e.Rule.Name = rules[e.Rule.Id]
		}
		for _, l := range lines {
			if l.EntryId == e.Id {
				e.Lines = append(e.Lines, l)
			}
		}
	}
	return list, nil
}

func readLines(ctx context.Context, q database.Querier, where string, args ...any) ([]coreapi.LedgerLine, error) {
	rows, err := q.Query(ctx, `
		SELECT l.entry_id, e.number, l.number, l.business_date, l.office_id, a.id, a.code, a.name, a.kind, l.currency, l.debit > 0,
			greatest(l.debit, l.credit)::text, e.source, e.kind, e.comment
		FROM ledger.line l JOIN ledger.entry e ON e.id = l.entry_id JOIN ledger.account a ON a.id = l.account_id WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	var offices []uuid.UUID
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (l coreapi.LedgerLine, err error) {
		var debit bool
		err = r.Scan(&l.EntryId, &l.EntryNumber, &l.Number, &l.Date, &l.Office.Id, &l.Account.Id, &l.Account.Code, &l.Account.Name, &l.Account.Kind, &l.Currency, &debit,
			&l.Amount, &l.Source, &l.Kind, &l.Comment)
		l.Side = coreapi.LedgerLineSideCredit
		if debit {
			l.Side = coreapi.LedgerLineSideDebit
		}
		offices = append(offices, l.Office.Id)
		return l, err
	})
	if err != nil {
		return nil, err
	}
	names, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	write := writer(ctx, q)
	for n := range list {
		list[n].Office.Name = names[list[n].Office.Id]
		if err := write(list[n].Currency, &list[n].Amount); err != nil {
			return nil, err
		}
	}
	if list == nil {
		list = []coreapi.LedgerLine{}
	}
	return list, err
}

// ReadEntry gives one entry of an office that the reader may see.
func ReadEntry(ctx context.Context, q database.Querier, id uuid.UUID) (coreapi.LedgerEntry, error) {
	list, err := entries(ctx, q, `e.id = $1`, id)
	if err != nil {
		return coreapi.LedgerEntry{}, err
	}
	if len(list) == 0 {
		return coreapi.LedgerEntry{}, record.NotFound
	}
	return list[0], reach.Check(ctx, list[0].Office.Id)
}

// offices gives the offices to look in: those of the right, and only what
// lies below the chosen one. Nothing means all.
func offices(ctx context.Context, q database.Querier, below *uuid.UUID) ([]uuid.UUID, error) {
	if below == nil {
		return reach.List(ctx), nil
	}
	if err := reach.Check(ctx, *below); err != nil {
		return nil, err
	}
	list, err := organisation.OfficesBelow(ctx, q, *below)
	return reach.Both(list, reach.List(ctx)), err
}

func List(ctx context.Context, q database.Querier, p coreapi.ListLedgerEntriesParams) (coreapi.LedgerEntryList, error) {
	out := coreapi.LedgerEntryList{Items: []coreapi.LedgerEntry{}}
	where, err := offices(ctx, q, p.Below)
	if err != nil {
		return out, err
	}
	at, after, err := readPlace(p.Cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	// With an account, its own index leads; else the one of the days.
	from, args := `ledger.entry e`, []any{p.From, p.Until, at, after, limit + 1, where, p.Number, p.Kind}
	if p.Account != nil {
		from = `(SELECT DISTINCT l.business_date, l.entry_id FROM ledger.line l WHERE l.account_id = $9 AND ($1::date IS NULL OR l.business_date >= $1)
			AND ($2::date IS NULL OR l.business_date <= $2) AND ($3::date IS NULL OR (l.business_date, l.entry_id) < ($3, $4::uuid))
			ORDER BY 1 DESC, 2 DESC) x JOIN ledger.entry e ON e.id = x.entry_id`
		args = append(args, *p.Account)
	}
	rows, err := q.Query(ctx, `
		SELECT e.id FROM `+from+` WHERE ($1::date IS NULL OR e.business_date >= $1) AND ($2::date IS NULL OR e.business_date <= $2)
			AND ($3::date IS NULL OR (e.business_date, e.id) < ($3, $4::uuid)) AND ($6::uuid[] IS NULL OR e.office_id = ANY($6))
			AND ($7::bigint IS NULL OR e.number = $7) AND ($8::text IS NULL OR e.kind = $8)
		ORDER BY e.business_date DESC, e.id DESC LIMIT $5`, args...)
	if err != nil {
		return out, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil || len(ids) == 0 {
		return out, err
	}
	more := len(ids) > limit
	if more {
		ids = ids[:limit]
	}
	if out.Items, err = entries(ctx, q, `e.id = ANY($1) ORDER BY e.business_date DESC, e.id DESC`, ids); err != nil {
		return out, err
	}
	if more {
		last := out.Items[len(out.Items)-1]
		out.Next = listing.Cursor{Sort: last.Date.String(), ID: last.Id}.Text()
	}
	return out, nil
}

func readPlace(cursor *string) (*day.Date, *uuid.UUID, error) {
	sort, id, err := listing.ReadCursor(cursor)
	if err != nil || id == nil {
		return nil, nil, err
	}
	at, err := day.Parse(sort)
	if err != nil {
		return nil, nil, listing.ErrCursor
	}
	return &at, id, nil
}

// Lines is the ledger of one account.
func Lines(ctx context.Context, q database.Querier, account uuid.UUID, p coreapi.ListLedgerLinesParams) (coreapi.LedgerLineList, error) {
	var out coreapi.LedgerLineList
	where, err := offices(ctx, q, p.Below)
	if err != nil {
		return out, err
	}
	sort, id, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	var at *day.Date
	number := 0
	if id != nil {
		date, line, _ := strings.Cut(sort, " ")
		d, err := day.Parse(date)
		if number, _ = strconv.Atoi(line); err != nil || number < 1 {
			return out, listing.ErrCursor
		}
		at = &d
	}
	limit := listing.Limit(p.Limit)
	out.Items, err = readLines(ctx, q, `l.account_id = $1 AND ($2::date IS NULL OR l.business_date >= $2) AND ($3::date IS NULL OR l.business_date <= $3)
		AND ($4::uuid[] IS NULL OR l.office_id = ANY($4)) AND ($5::text IS NULL OR l.currency = $5)
		AND ($6::date IS NULL OR (l.business_date, l.entry_id, l.number) < ($6, $7::uuid, $8::smallint))
		ORDER BY l.business_date DESC, l.entry_id DESC, l.number DESC LIMIT $9`, account, p.From, p.Until, where, p.Currency, at, id, number, limit+1)
	if err == nil && len(out.Items) > limit {
		out.Items = out.Items[:limit]
		last := out.Items[limit-1]
		out.Next = listing.Cursor{Sort: last.Date.String() + " " + strconv.Itoa(last.Number), ID: last.EntryId}.Text()
	}
	return out, err
}

// ReadAccount gives an account with what lies on it now, in the offices that
// the reader may see.
func ReadAccount(ctx context.Context, q database.Querier, id uuid.UUID) (coreapi.LedgerAccountFull, error) {
	out := coreapi.LedgerAccountFull{Balances: []coreapi.LedgerBalance{}}
	a, err := account(ctx, q, id)
	if err != nil {
		return out, err
	}
	if a == nil {
		return out, httpapi.Problem(record.NotFound)
	}
	out.Account = *a
	rows, err := q.Query(ctx, `
		SELECT t.currency, sum(t.debit)::text, sum(t.credit)::text,
			((sum(t.debit) - sum(t.credit)) * CASE WHEN $2 THEN 1 ELSE -1 END)::text
		FROM (SELECT currency, office_id, debit, credit FROM ledger.account_total WHERE account_id = $1
			UNION ALL SELECT currency, office_id, debit, credit FROM ledger.uncounted WHERE account_id = $1) t
		WHERE $3::uuid[] IS NULL OR t.office_id = ANY($3) GROUP BY t.currency ORDER BY t.currency`,
		id, a.Kind == coreapi.Asset || a.Kind == coreapi.Expense, reach.List(ctx))
	if err != nil {
		return out, err
	}
	if out.Balances, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (b coreapi.LedgerBalance, err error) {
		return b, r.Scan(&b.Currency, &b.Debit, &b.Credit, &b.Balance)
	}); err != nil {
		return out, err
	}
	if out.Balances == nil {
		out.Balances = []coreapi.LedgerBalance{}
	}
	write := writer(ctx, q)
	for i := range out.Balances {
		b := &out.Balances[i]
		if err := write(b.Currency, &b.Debit, &b.Credit, &b.Balance); err != nil {
			return out, err
		}
	}
	return out, q.QueryRow(ctx, `SELECT EXISTS (SELECT FROM ledger.line WHERE account_id = $1)`, id).Scan(&out.Used)
}

// writer writes amounts with as many decimals as their currency has.
func writer(ctx context.Context, q database.Querier) func(code string, amounts ...*string) error {
	known := map[string]money.Currency{}
	return func(code string, amounts ...*string) error {
		c, ok := known[code]
		if !ok {
			var err error
			if c, err = organisation.Currency(ctx, q, code); err != nil {
				return err
			}
			known[code] = c
		}
		for _, a := range amounts {
			amount, err := money.Parse(*a, c)
			if err != nil {
				return err
			}
			*a = amount.String()
		}
		return nil
	}
}

// SumsOf adds up entries for each currency.
func SumsOf(ctx context.Context, q database.Querier, entries []uuid.UUID) (count int, debit, credit map[string]decimal.Decimal, err error) {
	debit, credit = map[string]decimal.Decimal{}, map[string]decimal.Decimal{}
	if err = q.QueryRow(ctx, `SELECT count(*) FROM ledger.entry WHERE id = ANY($1)`, entries).Scan(&count); err != nil {
		return count, nil, nil, err
	}
	rows, err := q.Query(ctx, `SELECT currency, sum(debit)::text, sum(credit)::text FROM ledger.line WHERE entry_id = ANY($1) GROUP BY currency`, entries)
	if err != nil {
		return count, nil, nil, err
	}
	var currency, d, k string
	_, err = pgx.ForEachRow(rows, []any{&currency, &d, &k}, func() (err error) {
		if debit[currency], err = decimal.NewFromString(d); err == nil {
			credit[currency], err = decimal.NewFromString(k)
		}
		return err
	})
	return count, debit, credit, err
}
