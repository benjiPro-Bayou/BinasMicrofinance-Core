package loans

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

// laterMost is how many months a loan can wait for its next payment.
const laterMost = 60

// wish is what somebody wants for a running loan.
type wish struct {
	count        int
	first        day.Date
	rate         *string
	every, grace *int
	everything   bool
}

// renewed turns a wish into the event that changes the loan today. What the
// product said about the way of paying stays; what was only for the beginning
// of the loan, as months without interest, does not come again.
func (l *loan) renewed(ctx context.Context, q database.Querier, today day.Date, w wish) (e calculation.Event, err error) {
	if l.toCome.IsPositive() {
		return e, problem("parts_wait", "a part of this loan still comes; say first that it is not needed")
	}
	if l.stopped != nil {
		w.everything = true // all of it is due, so all of it gets new days
	}
	x, old := l.plan(), l.plan()
	if !today.Before(w.first) || today.AddMonths(laterMost).Before(w.first) {
		return e, httpapi.Wrong("first_on", "date_wrong", "the next payment is after today and before "+today.AddMonths(laterMost).String())
	}
	if w.every != nil {
		x.Every = *w.every
	}
	if perYear := map[calculation.Unit]int{calculation.Days: 365, calculation.Weeks: 52, calculation.Months: 12}[x.Unit]; w.count*x.Every > 100*perYear {
		return e, httpapi.Wrong("count", "sample_impossible", "no loan can be made with these values")
	}
	if x.Rate = rateOn(old, today); w.rate != nil {
		if x.Rate, err = decimal.NewFromString(*w.rate); err != nil {
			return e, err // the agreement has checked it
		}
		if x.Rate.GreaterThan(hundred.Mul(decimal.NewFromInt(10))) {
			return e, httpapi.Wrong("rate", "field_wrong", "this is percent for a year")
		}
		x.Rates = nil
	}
	x.Rates = slices.DeleteFunc(slices.Clone(x.Rates), func(r calculation.RateChange) bool { return !today.Before(r.From) })
	calendar, err := organisation.ReadCalendar(ctx, q, l.office, today)
	if err != nil {
		return e, err
	}
	if x.Dates, err = (calculation.Dating{Paid: today, Count: w.count, Every: x.Every, Unit: x.Unit, First: w.first, Move: calendar.Due}).Dates(); err != nil {
		return e, httpapi.Wrong("first_on", "date_wrong", "no payments can begin on this day")
	}
	x.Count, x.Paid, x.Principal, x.Later, x.Own = w.count, today, decimal.Zero, nil, nil
	x.GracePrincipal, x.GraceInterest, x.InterestFree = 0, 0, 0
	x.Balloon, x.Down, x.Fixed = decimal.Zero, decimal.Zero, decimal.Zero
	switch {
	case w.grace != nil:
		if *w.grace >= w.count {
			return e, httpapi.Wrong("grace", "field_wrong", "the last payment always pays principal")
		}
		x.GracePrincipal = *w.grace
	case old.Count > 1 && old.GracePrincipal == old.Count-1:
		x.GracePrincipal = w.count - 1 // all principal comes with the last payment
	}
	return calculation.Event{Date: today, Kind: calculation.Change, New: &calculation.NewTerms{Loan: x, Everything: w.everything}}, nil
}

// changed works out a loan with and without new terms.
func (l *loan) changed(ctx context.Context, q database.Querier, today day.Date, w wish) (p pay, err error) {
	if p.event, err = l.renewed(ctx, q, today, w); err != nil {
		return p, err
	}
	if err = l.after(&p, today); err != nil {
		var why httpapi.Problem
		if !errors.As(err, &why) {
			err = httpapi.Wrong("count", "sample_impossible", "no loan can be made with these values")
		}
	}
	return p, err
}

// Change gives a running loan new days, another rate or more time. The loan
// keeps its late days until it is paid well again.
func (m *Module) Change(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.LoanTermsInput) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	l, err := running(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	p, err := l.changed(ctx, tx, c.BusinessDate, wish{in.Count, in.FirstOn, in.Rate, in.Every, in.Grace, in.Everything})
	if err != nil {
		return 0, err
	}
	if err := files.Attach(ctx, tx, c, "files", AccountRecord, l.id, in.Files); err != nil {
		return 0, err
	}
	if err := worth(ctx, tx, c, l.currency, p.is.Left); err != nil {
		return 0, err
	}
	move, err := uuid.NewV7()
	if err != nil {
		return 0, err
	}
	if err := l.adds(ctx, tx, c, move, p.event); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE loans.event SET reason = $3, files = $4 WHERE loan_id = $1 AND movement_id = $2`, l.id, move, in.Reason, in.Files); err != nil {
		return 0, err
	}
	l.monthly = eachMonth(p.is, p.event.New.Loan)
	if err := m.settles(ctx, tx, c, l, move, p.is, paidIn(p.was), movement{kind: coreapi.LoanNewTerms, amount: p.is.Left, note: in.Reason}, l.posts(ctx, tx, c, "loan.terms", in.Reason)); err != nil {
		return 0, err
	}
	o := p.is.Outlook()
	if err := l.tell(ctx, tx, "loans.changed", map[string]string{"amount": l.words(o.NextPay), "date": o.Next.String(), "until": o.Last.String()}); err != nil {
		return 0, err
	}
	return l.version, l.told(ctx, tx, c, "New terms", map[string]any{"payments": in.Count, "next payment": in.FirstOn, "last payment": o.Last, "interest rate": p.event.New.Loan.Rate, "each month": l.words(l.monthly), "what was late goes into the new plan": p.event.New.Everything, "reason": in.Reason, "files": in.Files})
}

// eachMonth spreads what is still to be paid over the time of the new plan.
func eachMonth(s calculation.State, x calculation.Loan) decimal.Decimal {
	sum := decimal.Zero
	for _, d := range s.Future {
		sum = sum.Add(d.Open().Total())
	}
	perYear := map[calculation.Unit]int64{calculation.Days: 365, calculation.Weeks: 52, calculation.Months: 12}[x.Unit]
	return sum.Mul(decimal.NewFromInt(perYear)).DivRound(decimal.NewFromInt(int64(x.Count*x.Every)*12), x.Decimals)
}

// posts books what changed in a loan without any money of an account.
func (l *loan) posts(ctx context.Context, tx pgx.Tx, c change.Record, source, comment string, more ...ledger.Line) func(books) (uuid.UUID, error) {
	return func(diff books) (uuid.UUID, error) {
		lines, err := l.lines(diff)
		if lines = append(lines, more...); err != nil || len(lines) == 0 {
			return uuid.Nil, err
		}
		b, err := ledger.Post(ctx, tx, c, ledger.Entry{Source: source, SourceID: l.id, Office: l.office, Comment: comment, Lines: lines})
		return b.ID, err
	}
}

// Terms shows what new terms would make of a loan.
func Terms(ctx context.Context, q database.Querier, id uuid.UUID, p coreapi.PreviewLoanTermsParams) (out coreapi.LoanTermsPreview, err error) {
	l, err := one(ctx, q, id)
	if err != nil {
		return out, err
	}
	if err := whole(ctx, q, []*loan{l}); err != nil {
		return out, err
	}
	if l.status != coreapi.LoanRuns {
		return out, errOver
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	was, err := l.state(today)
	if err != nil {
		return out, err
	}
	out = coreapi.LoanTermsPreview{Now: l.figures(was), Plan: []coreapi.LoanSchedulePayment{}}
	x, err := l.changed(ctx, q, today, wish{p.Count, p.FirstOn, p.Rate, p.Every, p.Grace, p.Everything != nil && *p.Everything})
	var why httpapi.Problem
	if errors.As(err, &why) {
		out.Problem = &why.Message
		return out, nil
	}
	if err != nil {
		return out, err
	}
	moved := decimal.Zero
	for _, d := range x.is.Dues {
		moved = moved.Add(d.Moved.Total())
	}
	for _, d := range was.Dues {
		moved = moved.Sub(d.Moved.Total())
	}
	out.Then, out.Moved = ptr(l.figures(x.is)), ptr(l.text(moved))
	for _, d := range x.is.Future {
		out.Plan = append(out.Plan, coreapi.LoanSchedulePayment{Number: d.Number, Due: d.On, Amounts: l.amounts(d.Amounts), Open: l.text(d.Open().Total())})
	}
	return out, nil
}

func (l *loan) figures(s calculation.State) coreapi.LoanPlanFigures {
	o, open := s.Outlook(), s.Owed().Total()
	for _, d := range s.Future {
		open = open.Add(d.Open().Total())
	}
	out := coreapi.LoanPlanFigures{Payments: o.Count, Interest: l.text(o.Interest), Open: l.text(open)}
	if o.Count > 0 {
		out.NextOn, out.NextAmount, out.LastOn = &o.Next, ptr(l.text(o.NextPay)), &o.Last
	}
	return out
}

// tell leaves a message for the client. It is sent soon after the change.
func (l *loan) tell(ctx context.Context, tx pgx.Tx, kind string, fields map[string]string) error {
	fields["loan"] = lastDigits(l.number)
	_, err := tx.Exec(ctx, `INSERT INTO loans.tell (client_id, kind, fields) VALUES ($1, $2, $3)`, l.client, kind, fields)
	return err
}

func lastDigits(number string) string { return number[max(len(number)-4, 0):] }

// Tell hands over the next messages for clients. Each is sent once.
func Tell(ctx context.Context, tx pgx.Tx, limit int, send func(client uuid.UUID, kind string, fields map[string]string) error) (int, error) {
	rows, err := tx.Query(ctx, `DELETE FROM loans.tell WHERE id IN (SELECT id FROM loans.tell ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED) RETURNING client_id, kind, fields`, limit)
	if err != nil {
		return 0, err
	}
	type message struct {
		client uuid.UUID
		kind   string
		fields map[string]string
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (m message, err error) { return m, r.Scan(&m.client, &m.kind, &m.fields) })
	if err != nil {
		return 0, err
	}
	for _, m := range list {
		if err := send(m.client, m.kind, m.fields); err != nil {
			return 0, err
		}
	}
	return len(list), nil
}
