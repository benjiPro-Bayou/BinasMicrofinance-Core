package ledger

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
)

// PostMany books many entries of the system at once, because one after the
// other takes far longer. Each belongs to another record, and by this record
// the answer names it.
func PostMany(ctx context.Context, tx pgx.Tx, c change.Record, list []Entry) (map[uuid.UUID]Booked, error) {
	out := make(map[uuid.UUID]Booked, len(list))
	if len(list) == 0 {
		return out, nil
	}
	n := len(list)
	sources, about, dates, offices, references, comments := make([]string, n), make([]uuid.UUID, n), make([]day.Date, n), make([]uuid.UUID, n), make([]string, n), make([]string, n)
	all := map[uuid.UUID][]Line{}
	for i, e := range list {
		if e.SourceID == uuid.Nil || all[e.SourceID] != nil {
			return nil, errors.New("ledger: of many entries, each needs a record of its own")
		}
		if e.Date.IsZero() {
			e.Date = c.BusinessDate
		}
		lines, err := betweenOffices(ctx, tx, e.Lines)
		if err != nil {
			return nil, err
		}
		all[e.SourceID] = lines
		sources[i], about[i], dates[i], offices[i], references[i], comments[i] = e.Source, e.SourceID, e.Date, e.Office, e.Reference, e.Comment
	}
	rows, err := tx.Query(ctx, `
		INSERT INTO ledger.entry (change_id, kind, source, source_id, business_date, office_id, reference, comment)
		SELECT $1, 'system', x.source, x.about, x.date, x.office, nullif(x.reference, ''), nullif(x.comment, '')
		FROM unnest($2::text[], $3::uuid[], $4::date[], $5::uuid[], $6::text[], $7::text[]) WITH ORDINALITY x(source, about, date, office, reference, comment, n) ORDER BY x.n
		RETURNING source_id, id, number, business_date`, c.ID, sources, about, dates, offices, references, comments)
	if err != nil {
		return nil, inWords(err)
	}
	var entries, places, accounts, customers = []uuid.UUID{}, []uuid.UUID{}, []uuid.UUID{}, []*uuid.UUID{}
	numbers, days, currencies, debits, credits := []int{}, []day.Date{}, []string{}, []string{}, []string{}
	var record uuid.UUID
	var b Booked
	var date day.Date
	if _, err := pgx.ForEachRow(rows, []any{&record, &b.ID, &b.Number, &date}, func() error {
		out[record] = b
		for i, l := range all[record] {
			if l.Debit.IsNegative() || l.Credit.IsNegative() || l.Debit.IsZero() == l.Credit.IsZero() {
				return fmt.Errorf("ledger: line %d of %s needs one amount above zero", i+1, record)
			}
			entries, numbers, days, places, accounts = append(entries, b.ID), append(numbers, i+1), append(days, date), append(places, l.Office), append(accounts, l.Account)
			currencies, debits, credits = append(currencies, l.amount().Currency().Code()), append(debits, l.Debit.Decimal().String()), append(credits, l.Credit.Decimal().String())
			customers = append(customers, orNull(l.Customer))
		}
		return nil
	}); err != nil {
		return nil, inWords(err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO ledger.line (entry_id, number, business_date, office_id, account_id, customer_id, currency, debit, credit)
		SELECT l.entry, l.number, l.date, l.office, l.account, l.customer, l.currency, l.debit::numeric, l.credit::numeric
		FROM unnest($1::uuid[], $2::smallint[], $3::date[], $4::uuid[], $5::uuid[], $6::uuid[], $7::text[], $8::text[], $9::text[]) AS l (entry, number, date, office, account, customer, currency, debit, credit)`,
		entries, numbers, days, places, accounts, customers, currencies, debits, credits)
	return out, inWords(err)
}
