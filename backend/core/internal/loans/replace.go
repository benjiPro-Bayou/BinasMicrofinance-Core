package loans

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/reach"
)

// A new loan can pay older ones back: with another product or rate, with more
// money, or several in one. The application names them. The checks leave them
// out, and the payout closes them from the account that gets the new money.

// replaced reads the older loans of an application, in the order in which it
// names them.
func replaced(ctx context.Context, q database.Querier, ids []uuid.UUID) ([]*loan, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	list, err := readLoans(ctx, q, `WHERE a.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(list, func(a, b *loan) int { return slices.Index(ids, a.id) - slices.Index(ids, b.id) })
	return list, whole(ctx, q, list)
}

// fits checks the older loans of a form.
func (a *application) fits(olds []*loan) error {
	for n, id := range a.replaces {
		field := fmt.Sprintf("replaces.%d", n)
		at := slices.IndexFunc(olds, func(l *loan) bool { return l.id == id })
		switch {
		case slices.Index(a.replaces, id) != n:
			return httpapi.Wrong(field, "row_twice", "this loan is there twice")
		case at < 0 || !slices.ContainsFunc(a.parts, func(p part) bool { return p.client == olds[at].client }):
			return httpapi.Wrong(field, "not_own_loan", "this is not a loan of a borrower of this application")
		case olds[at].status != coreapi.LoanRuns:
			return httpapi.Wrong(field, "loan_over", "this loan is not running any more")
		case olds[at].currency.Code() != a.currency:
			return httpapi.Wrong(field, "other_currency", "this loan is in another currency")
		case olds[at].toCome.IsPositive():
			return httpapi.Wrong(field, "parts_wait", "a part of this loan still comes; say first that it is not needed")
		}
	}
	return nil
}

// leaves reads the older loans that still run, and the applications whose
// guarantees and securities are free when they are paid back.
func (f *facts) leaves(ctx context.Context, q database.Querier, a *application) (err error) {
	if f.olds, err = replaced(ctx, q, a.replaces); err != nil || len(f.olds) == 0 {
		return err
	}
	rows, err := q.Query(ctx, `
		SELECT DISTINCT a.application_id FROM loans.account a WHERE a.id = ANY($1) AND a.application_id IS NOT NULL
			AND NOT EXISTS (SELECT FROM loans.account o WHERE o.application_id = a.application_id AND o.status = 'active' AND o.id <> ALL($1))
			AND NOT EXISTS (SELECT FROM loans.application p WHERE p.id = a.application_id AND p.stage IN ('offer', 'ready'))`, a.replaces)
	if err != nil {
		return err
	}
	f.gone, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	return err
}

// without are the arguments that leave the older loans out of loans.promised.
func (f *facts) without() (olds, gone []uuid.UUID) {
	olds, gone = []uuid.UUID{}, append([]uuid.UUID{}, f.gone...)
	for _, l := range f.olds {
		olds = append(olds, l.id)
	}
	return olds, gone
}

const notReplaced = ` AND (loan_id IS NULL OR loan_id <> ALL($%d)) AND NOT (guarantee AND application_id = ANY($%d))`

// replaces says what the older loans need today.
func (l *looker) replaces() error {
	needs := map[uuid.UUID]decimal.Decimal{}
	for _, o := range l.f.olds {
		if o.status != coreapi.LoanRuns {
			continue // it was paid back since
		}
		says := "Pays back the loan " + o.number + ": "
		end, err := o.ending(l.f.today)
		var why httpapi.Problem
		if errors.As(err, &why) {
			l.say(coreapi.CheckReplaces, coreapi.CheckStops, o.client, why.Code, says+why.Message)
			continue
		}
		if err != nil {
			return err
		}
		needs[o.client] = needs[o.client].Add(end.Total)
		s, err := o.state(l.f.today)
		if err != nil {
			return err
		}
		says += l.money(end.Total) + " today"
		if days := s.GroupDays(); days > 0 {
			l.say(coreapi.CheckReplaces, coreapi.CheckLook, o.client, "", says+". It is "+strconv.Itoa(days)+" days late, and the new loan keeps these days until it is paid well")
			continue
		}
		l.say(coreapi.CheckReplaces, coreapi.CheckFine, o.client, "", says)
	}
	for _, p := range l.a.parts {
		if need := needs[p.client]; need.GreaterThan(p.amount()) {
			l.say(coreapi.CheckReplaces, coreapi.CheckLook, p.client, "", "The older loans need "+l.money(need)+", more than the new loan. The rest must be in the savings account")
		}
	}
	return nil
}

// losses: who left the institution with a loss gets a new loan only from the
// committee.
func (l *looker) losses() error {
	var ids []uuid.UUID
	for _, p := range l.a.parts {
		ids = append(ids, p.client)
	}
	rows, err := l.q.Query(l.ctx, `SELECT client_id, string_agg(number, ', ' ORDER BY number) FROM loans.account WHERE client_id = ANY($1) AND status = 'written_off' AND claim > 0 GROUP BY client_id ORDER BY client_id`, ids)
	if err != nil {
		return err
	}
	var client uuid.UUID
	var numbers string
	_, err = pgx.ForEachRow(rows, []any{&client, &numbers}, func() error {
		l.say(coreapi.CheckLosses, coreapi.CheckHigher, client, "", "The client still owes for a loan that was written off: "+numbers+". The credit committee decides")
		return nil
	})
	return err
}

// shownOlds gives the older loans as pages have them.
func (f *facts) shownOlds(ctx context.Context, q database.Querier) (*[]coreapi.LoanReplaced, error) {
	if len(f.olds) == 0 {
		return nil, nil
	}
	return oldLoans(ctx, q, f.olds, f.today)
}

func oldLoans(ctx context.Context, q database.Querier, olds []*loan, today day.Date) (*[]coreapi.LoanReplaced, error) {
	var ids []uuid.UUID
	for _, l := range olds {
		ids = append(ids, l.client)
	}
	who, err := clients.Shorts(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	out := []coreapi.LoanReplaced{}
	for _, l := range olds {
		x := coreapi.LoanReplaced{Id: l.id, Number: l.number, Client: coreapi.Named{Id: l.client, Name: who[l.client].Name}, Status: l.status, Amount: l.text(decimal.Zero)}
		if l.status == coreapi.LoanRuns {
			end, err := l.ending(today)
			var why httpapi.Problem
			if errors.As(err, &why) {
				x.Problem = &why.Message
			} else if err != nil {
				return nil, err
			} else {
				x.Amount = l.text(end.Total)
			}
			s, err := l.state(today)
			if err != nil {
				return nil, err
			}
			if days := s.GroupDays(); days > 0 {
				x.LateDays = &days
			}
		}
		out = append(out, x)
	}
	return &out, nil
}

// holdOlds holds the older loans of one borrower until the payout is done,
// and gives the late days that go along.
func (a *application) holdOlds(ctx context.Context, tx pgx.Tx, client uuid.UUID, today day.Date) (olds []*loan, late int, err error) {
	if len(a.replaces) == 0 {
		return nil, 0, nil
	}
	list, err := readLoans(ctx, tx, `WHERE a.id = ANY($1) AND a.client_id = $2 AND a.status = 'active' ORDER BY a.id FOR UPDATE`, a.replaces, client)
	if err != nil {
		return nil, 0, err
	}
	if err := whole(ctx, tx, list); err != nil {
		return nil, 0, err
	}
	for _, l := range list {
		s, err := l.state(today)
		if err != nil {
			return nil, 0, err
		}
		late = max(late, s.GroupDays())
	}
	return list, late, nil
}

// paysBack ends the older loans with the money of the new one.
func (m *Module) paysBack(ctx context.Context, tx pgx.Tx, c change.Record, now *loan, olds []*loan) error {
	for _, l := range olds {
		end, err := l.ending(c.BusinessDate)
		if err != nil {
			return err
		}
		p, err := l.tries(coreapi.LoanCloses, c.BusinessDate, c.BusinessDate, end.Total, "")
		if err != nil {
			return err
		}
		l.replacedBy = &now.id
		if err := m.takes(ctx, tx, c, l, p, *now.money, coreapi.LoanClosing, "Paid back with the loan "+now.number, nil, true); err != nil {
			return err
		}
		if err := l.tell(ctx, tx, "loans.replaced", map[string]string{"new": lastDigits(now.number)}); err != nil {
			return err
		}
		more := map[string]any{"amount": l.words(end.Total)}
		if !c.Trial() {
			more["new loan"] = now.number
		}
		if err := l.told(reach.Without(ctx), tx, c, "Paid back with a new loan", more); err != nil {
			return err
		}
	}
	return nil
}
