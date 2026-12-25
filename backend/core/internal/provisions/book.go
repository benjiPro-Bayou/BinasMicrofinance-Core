package provisions

import (
	"bytes"
	"cmp"
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/money"
)

// hinders says why a month cannot be booked now.
func hinders(ctx context.Context, q database.Querier, m month, way coreapi.ProvisionWay) ([]coreapi.ProvisionMonthFullProblems, error) {
	out := []coreapi.ProvisionMonthFullProblems{}
	if m.state == coreapi.ProvisionBooked {
		return out, nil
	}
	if m.state == coreapi.ProvisionWorking {
		return append(out, coreapi.ProvisionIsWorking), nil
	}
	var without, later bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT FROM provisions.sum WHERE month_id = $1 AND way = $2 AND grp = ''), EXISTS (SELECT FROM provisions.month WHERE state = 'booked' AND ends_on > $3)`, m.id, way, m.ends).Scan(&without, &later); err != nil {
		return nil, err
	}
	if without {
		out = append(out, coreapi.ProvisionWithout)
	}
	if later {
		out = append(out, coreapi.ProvisionLaterBooked)
	}
	return out, nil
}

// Book brings the books of every office to what is put aside for its loans,
// dated on the last day of the month. Only the difference to what is there is
// booked. When the setting says so, all of it is taken back on the next day.
func Book(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, version int) error {
	// Two months cannot be booked at the same time: each starts from the other.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7310070)`); err != nil {
		return err
	}
	m, err := held(ctx, tx, id, version)
	if err != nil {
		return err
	}
	s, err := Setting(ctx, tx)
	if err != nil {
		return err
	}
	list, err := hinders(ctx, tx, m, s.Way)
	if err != nil {
		return err
	}
	for _, p := range list {
		return map[coreapi.ProvisionMonthFullProblems]error{coreapi.ProvisionWithout: errWithout, coreapi.ProvisionLaterBooked: errLater}[p]
	}
	now, err := wanted(ctx, tx, m, s.Way)
	if err != nil {
		return err
	}
	was, err := before(ctx, tx, m)
	if err != nil {
		return err
	}
	diff := stand{}
	for p, a := range now {
		diff[p] = a
	}
	for p, a := range was {
		diff[p] = diff[p].Sub(a)
	}
	currencies := map[string]money.Currency{}
	aside, change := map[string]decimal.Decimal{}, map[string]decimal.Decimal{}
	for p, a := range diff {
		if _, known := currencies[p.currency]; !known {
			if currencies[p.currency], err = organisation.Currency(ctx, tx, p.currency); err != nil {
				return err
			}
		}
		change[p.currency] = change[p.currency].Add(a)
		aside[p.currency] = aside[p.currency].Add(now[p])
	}
	most := decimal.Zero
	for code := range currencies {
		moved := decimal.Zero
		for p, a := range diff {
			if p.currency == code {
				moved = moved.Add(a.Abs())
			}
		}
		if err := ledger.Moves(ctx, tx, c, code, moved); err != nil {
			return err
		}
		most = decimal.Max(most, c.Amount())
	}
	c.Moves(most)

	entries, err := post(ctx, tx, c, "provisions.month", m.ends, m.name(), diff, currencies)
	if err != nil {
		return err
	}
	back := map[uuid.UUID]ledger.Booked{}
	if s.TakeBack {
		opposite := stand{}
		for p, a := range now {
			opposite[p] = a.Neg()
		}
		if back, err = post(ctx, tx, c, "provisions.back", m.ends.Add(1), m.name()+", taken back", opposite, currencies); err != nil {
			return err
		}
	}
	if err := keep(ctx, tx, m, now, entries, back); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE provisions.month SET state = 'booked', way = $2, taken_back = $3, booked_on = $4, version = version + 1, change_id = $5 WHERE id = $1`, m.id, s.Way, s.TakeBack, c.BusinessDate, c.ID); err != nil {
		return err
	}
	told := map[string]any{"name": m.name(), "state": "Booked", "what is booked": wayNames[s.Way], "offices with an entry": len(entries), "put aside": texts(aside, currencies), "change": texts(change, currencies)}
	if s.TakeBack {
		told["taken back on"] = m.ends.Add(1)
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: Record, ID: m.id, Old: map[string]any{"name": m.name(), "state": "Worked out, not booked yet"}, New: told})
}

func texts(sums map[string]decimal.Decimal, currencies map[string]money.Currency) []string {
	out := []string{}
	for code, a := range sums {
		out = append(out, code+" "+a.StringFixed(int32(currencies[code].Decimals())))
	}
	slices.Sort(out)
	return out
}

// post books one entry for each office. Above zero more is put aside.
func post(ctx context.Context, tx pgx.Tx, c change.Record, source string, on day.Date, comment string, sums stand, currencies map[string]money.Currency) (map[uuid.UUID]ledger.Booked, error) {
	places := make([]place, 0, len(sums))
	for p, a := range sums {
		if !a.IsZero() {
			places = append(places, p)
		}
	}
	slices.SortFunc(places, func(a, b place) int {
		return cmp.Or(bytes.Compare(a.office[:], b.office[:]), cmp.Compare(a.currency, b.currency), bytes.Compare(a.account[:], b.account[:]), bytes.Compare(a.expense[:], b.expense[:]))
	})
	var list []ledger.Entry
	for _, p := range places {
		amount, err := money.FromDecimal(sums[p].Abs(), currencies[p.currency])
		if err != nil {
			return nil, err
		}
		if n := len(list); n == 0 || list[n-1].Office != p.office {
			list = append(list, ledger.Entry{Source: source, SourceID: p.office, Office: p.office, Date: on, Comment: comment})
		}
		debit, credit := p.expense, p.account
		if sums[p].IsNegative() {
			debit, credit = credit, debit
		}
		e := &list[len(list)-1]
		e.Lines = append(e.Lines, ledger.Line{Office: p.office, Account: debit, Debit: amount}, ledger.Line{Office: p.office, Account: credit, Credit: amount})
	}
	return ledger.PostMany(ctx, tx, c, list)
}

// keep writes down what lies in the books now, for the next month.
func keep(ctx context.Context, tx pgx.Tx, m month, now stand, entries, back map[uuid.UUID]ledger.Booked) error {
	b := &pgx.Batch{}
	for p, a := range now {
		b.Queue(`INSERT INTO provisions.booked (month_id, office_id, currency, account_id, expense_id, amount) VALUES ($1, $2, $3, $4, $5, $6)`, m.id, p.office, p.currency, p.account, p.expense, a)
	}
	for office, e := range entries {
		var again *uuid.UUID
		if x, there := back[office]; there {
			again = &x.ID
		}
		b.Queue(`INSERT INTO provisions.entry (month_id, office_id, entry_id, number, back_id) VALUES ($1, $2, $3, $4, $5)`, m.id, office, e.ID, e.Number, again)
	}
	return tx.SendBatch(ctx, b).Close()
}

// YearNeeds is a step of the end of a year: the provisions of its last day are
// booked, when there were loans.
func YearNeeds(ctx context.Context, q database.Querier, ends day.Date) (coreapi.LedgerYearStep, error) {
	s := coreapi.LedgerYearStep{Step: coreapi.YearProvisions, Names: []string{}}
	list, err := months(ctx, q, `WHERE m.ends_on = $1 AND m.state <> 'booked'`, ends)
	for _, m := range list {
		s.Count, s.Names = 1, append(s.Names, m.name())
	}
	s.Done = s.Count == 0
	return s, err
}
