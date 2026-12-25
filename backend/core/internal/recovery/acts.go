package recovery

import (
	"context"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/complaints"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

const (
	// writtenBack is how many days later a call can still be written down.
	writtenBack = 7
	// furthest is how far away a promise or a decision to wait can be.
	furthest = 90
	// answerIn is how many days a letter gives.
	answerIn = 7
)

// held reads a late loan that somebody works on. When the night has not seen
// it yet, it begins now.
func held(ctx context.Context, tx pgx.Tx, c change.Record, loan uuid.UUID, version int) (*late, loans.Owing, error) {
	all, err := loans.Owed(ctx, tx, []uuid.UUID{loan})
	if err != nil {
		return nil, loans.Owing{}, err
	}
	o, there := all[loan]
	if !there {
		return nil, o, errNotLate
	}
	if err := reach.Check(ctx, o.Office); err != nil {
		return nil, o, err
	}
	list, err := read(ctx, tx, `WHERE loan_id = $1 AND over_on IS NULL FOR UPDATE`, loan)
	if err != nil {
		return nil, o, err
	}
	if len(list) == 0 {
		if version != 0 {
			return nil, o, record.Changed
		}
		l, err := begin(o, c.BusinessDate)
		return l, o, err
	}
	if list[0].version != version {
		return nil, o, record.Changed
	}
	return list[0], o, nil
}

// waits gives the promise that nobody knows the end of yet.
func (l *late) waits(ctx context.Context, q database.Querier) (*promise, error) {
	list, err := promises(ctx, q, `WHERE late_id = $1 AND state = 'waiting'`, l.id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// keeps works out the next step after somebody did something, and writes it.
func (l *late) keeps(ctx context.Context, tx pgx.Tx, c change.Record, r coreapi.LateLoanRule, o loans.Owing, until *day.Date) error {
	began := l.version == 0
	l.plans(r, o, c.BusinessDate, until)
	if err := writes(ctx, tx, c, l); err != nil || !began {
		return err
	}
	_, err := l.notes(ctx, tx, c, event{what: coreapi.LateBegan})
	return err
}

// Contact writes down that somebody spoke with the client, or tried to, and
// what the client promised.
func Contact(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.ContactInput) (int, error) {
	if !in.How.Valid() || !in.Who.Valid() || in.Reason != nil && !in.Reason.Valid() {
		return 0, httpapi.Wrong("how", "not_in_list", "this is not one of the choices")
	}
	spoke := in.Who == coreapi.SpokeClient || in.Who == coreapi.SpokeGuarantor
	if in.Said = filled(in.Said); in.Said == nil && in.Who != coreapi.SpokeNobody {
		return 0, httpapi.Wrong("said", "field_missing", "write what was said")
	}
	if err := record.Texts(map[string]*string{"said": in.Said}); err != nil {
		return 0, err
	}
	today := c.BusinessDate
	if today.Before(in.On) || in.On.Before(today.Add(-writtenBack)) {
		return 0, httpapi.Wrong("on", "day_outside", "this day must be from "+today.Add(-writtenBack).String()+" to "+today.String())
	}
	l, o, err := held(ctx, tx, c, id, in.Version)
	if err != nil {
		return 0, err
	}
	rule, err := Rule(ctx, tx)
	if err != nil {
		return 0, err
	}
	var amount decimal.Decimal
	if promised := in.Amount != nil || in.PayOn != nil; promised {
		switch {
		case !spoke:
			return 0, httpapi.Wrong("amount", "promise_of_other", "only the client or a guarantor can promise to pay")
		case in.Amount == nil:
			return 0, httpapi.Wrong("amount", "field_missing", "write how much the client pays")
		case in.PayOn == nil:
			return 0, httpapi.Wrong("pay_on", "field_missing", "write on which day the client pays")
		case in.PayOn.Before(today) || today.Add(furthest).Before(*in.PayOn):
			return 0, httpapi.Wrong("pay_on", "day_outside", "this day must be from "+today.String()+" to "+today.Add(furthest).String())
		}
		a, err := money.Parse(*in.Amount, o.Currency)
		if err != nil || !a.IsPositive() {
			return 0, httpapi.Wrong("amount", "amount_wrong", "write an amount above zero with the decimals of the currency")
		}
		amount = a.Decimal()
	}
	if spoke {
		l.does(today, coreapi.StepMessage, coreapi.StepCall)
		if in.How != coreapi.ContactCall {
			l.does(today, coreapi.StepVisit)
		}
	}
	old, err := l.waits(ctx, tx)
	if err != nil {
		return 0, err
	}
	until := in.PayOn
	if until == nil && old != nil {
		until = &old.PayOn
	}
	if err := l.keeps(ctx, tx, c, rule, o, dayAfter(until)); err != nil {
		return 0, err
	}
	outside := in.How != coreapi.ContactBranch && (in.At < rule.From || rule.Until < in.At)
	said, err := l.notes(ctx, tx, c, event{what: coreapi.LateContact, user: &c.Actor.ID, on: in.On, how: &in.How, time: &in.At, outside: outside, who: &in.Who, reason: in.Reason, words: in.Said})
	if err != nil {
		return 0, err
	}
	more := map[string]any{"how": in.How, "who": in.Who, "day": in.On.String() + " " + in.At}
	if in.Said != nil {
		more["said"] = *in.Said
	}
	if in.Reason != nil {
		more["reason"] = *in.Reason
	}
	if outside {
		more["outside of the hours"] = true
	}
	if amount.IsPositive() {
		more["promised"] = o.Words(amount) + " on " + in.PayOn.String()
		if old != nil {
			if _, err := tx.Exec(ctx, `UPDATE recovery.promise SET state = 'replaced', ended_on = $2 WHERE id = $1`, old.Id, today); err != nil {
				return 0, err
			}
		}
		key, err := uuid.NewV7()
		if err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO recovery.promise (id, late_id, loan_id, client_id, office_id, event_id, currency, amount, made_on, pay_on, remind) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			key, l.id, l.loan, l.client, l.office, said, l.currency, amount, today, in.PayOn, in.Remind != nil && *in.Remind); err != nil {
			return 0, err
		}
	}
	return l.version, l.told(ctx, tx, c, o, "Contact", more)
}

func filled(t *string) *string {
	if t == nil || *t == "" {
		return nil
	}
	return t
}

// dayAfter is when somebody goes on after a promise.
func dayAfter(d *day.Date) *day.Date {
	if d == nil {
		return nil
	}
	next := d.Add(1)
	return &next
}

func values(o loans.Owing, today day.Date) map[string]string {
	return map[string]string{"loan": o.Number[max(len(o.Number)-4, 0):], "amount": o.Words(o.Due), "days": strconv.Itoa(o.Days), "until": today.Add(answerIn).String()}
}

// goesTo checks who gets a letter.
func goesTo(ctx context.Context, q database.Querier, o loans.Owing, letter coreapi.LateLetterKind, to uuid.UUID) error {
	if !letter.Valid() {
		return httpapi.Wrong("letter", "not_in_list", "this is not one of the choices")
	}
	if letter != coreapi.LetterGuarantor {
		if to != o.Client {
			return httpapi.Wrong("to", "letter_to_client", "this letter goes to the client")
		}
		return nil
	}
	list, err := loans.Guarantors(ctx, q, o)
	if err == nil && !slices.ContainsFunc(list, func(n coreapi.Named) bool { return n.Id == to }) {
		err = httpapi.Wrong("to", "not_guarantor", "this client does not stand for the loan")
	}
	return err
}

// writesTo gives the text of a letter in the language of the receiver.
func (m *Module) writesTo(ctx context.Context, q database.Querier, k *personal.Keys, o loans.Owing, letter coreapi.LateLetterKind, to uuid.UUID, language *string, today day.Date) (t coreapi.MessageText, languages []string, phone personal.Text, err error) {
	if err := goesTo(ctx, q, o, letter, to); err != nil {
		return t, nil, phone, err
	}
	phone, _, own, err := clients.Contact(ctx, q, k, to)
	if err != nil {
		return t, nil, phone, err
	}
	if language != nil && *language != "" {
		own = *language
	}
	t, languages, err = m.Messages.Text(ctx, q, letterKind(letter), own, values(o, today))
	return t, languages, phone, err
}

// Letter sends a letter to the client or a guarantor, or keeps what is
// printed.
func (m *Module) Letter(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.LateLetterInput) (int, error) {
	if !in.Way.Valid() {
		return 0, httpapi.Wrong("way", "not_in_list", "this is not one of the choices")
	}
	l, o, err := held(ctx, tx, c, id, in.Version)
	if err != nil {
		return 0, err
	}
	if open, err := complaints.About(ctx, tx, []uuid.UUID{l.client}, coreapi.ComplaintLoan); err != nil {
		return 0, err
	} else if open[l.client] {
		return 0, errComplaint
	}
	if in.Way == coreapi.LetterBySms {
		in.Language = nil // the message goes out in the language of the receiver
	}
	t, _, phone, err := m.writesTo(ctx, tx, k, o, in.Letter, in.To, in.Language, c.BusinessDate)
	if err != nil {
		return 0, err
	}
	if in.Way == coreapi.LetterBySms && phone.Reveal() == "" {
		return 0, httpapi.Wrong("way", "no_phone", "the receiver has no phone; send the letter on paper")
	}
	rule, err := Rule(ctx, tx)
	if err != nil {
		return 0, err
	}
	l.acted = true
	if l.does(c.BusinessDate, coreapi.StepLetter); in.Letter == coreapi.LetterLast {
		l.does(c.BusinessDate, coreapi.StepNotice)
	}
	old, err := l.waits(ctx, tx)
	if err != nil {
		return 0, err
	}
	if err := l.keeps(ctx, tx, c, rule, o, old.after()); err != nil {
		return 0, err
	}
	if _, err := l.notes(ctx, tx, c, event{what: coreapi.LateLetterSent, user: &c.Actor.ID, letter: &in.Letter, way: &in.Way, to: &in.To, title: &t.Title, words: &t.Body}); err != nil {
		return 0, err
	}
	names, err := clients.Names(ctx, tx, []uuid.UUID{in.To})
	if err != nil {
		return 0, err
	}
	if err := l.told(ctx, tx, c, o, "Letter", map[string]any{"letter": in.Letter, "way": in.Way, "to": names[in.To], "text": t.Body}); err != nil || c.Trial() || in.Way == coreapi.LetterOnPaper {
		return l.version, err
	}
	_, err = m.Tell(ctx, tx, k, in.To, letterKind(in.Letter), func(string) map[string]string { return values(o, c.BusinessDate) })
	return l.version, err
}

// LetterText says what a letter would say today.
func (m *Module) LetterText(ctx context.Context, q database.Querier, k *personal.Keys, id uuid.UUID, p coreapi.GetLateLetterTextParams, today day.Date) (out coreapi.LateLetterText, err error) {
	all, err := loans.Owed(ctx, q, []uuid.UUID{id})
	if err != nil {
		return out, err
	}
	o, there := all[id]
	if !there {
		return out, record.NotFound
	}
	if err := reach.Check(ctx, o.Office); err != nil {
		return out, record.NotFound
	}
	t, languages, _, err := m.writesTo(ctx, q, k, o, p.Letter, p.To, p.Language, today)
	return coreapi.LateLetterText{Language: t.Language, Title: t.Title, Body: t.Body, Languages: languages}, err
}

// Decide ends every step that has come. What was decided is done on the pages
// of the loan.
func Decide(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.LateDecisionInput) (int, error) {
	if !in.Decision.Valid() {
		return 0, httpapi.Wrong("decision", "not_in_list", "this is not one of the choices")
	}
	if err := record.Texts(map[string]*string{"why": &in.Why}); err != nil {
		return 0, err
	}
	today := c.BusinessDate
	switch waits := in.Decision == coreapi.DecideWait; {
	case !waits:
		in.Until = nil
	case in.Until == nil:
		return 0, httpapi.Wrong("until", "field_missing", "write until when we wait")
	case !today.Before(*in.Until) || today.Add(furthest).Before(*in.Until):
		return 0, httpapi.Wrong("until", "day_outside", "this day must be from "+today.Add(1).String()+" to "+today.Add(furthest).String())
	}
	l, o, err := held(ctx, tx, c, id, in.Version)
	if err != nil {
		return 0, err
	}
	if err := files.Attach(ctx, tx, c, "files", Record, id, in.Files); err != nil {
		return 0, err
	}
	rule, err := Rule(ctx, tx)
	if err != nil {
		return 0, err
	}
	l.acted = true
	l.broken, l.brokenOn, l.wait = 0, nil, in.Until
	more := false
	for _, s := range rule.Steps {
		if s.Days <= o.Days {
			l.done = max(l.done, s.Days)
		} else {
			more = true
		}
	}
	if !more && l.wait == nil {
		again := today.Add(lookAgain)
		l.wait = &again
	}
	old, err := l.waits(ctx, tx)
	if err != nil {
		return 0, err
	}
	if err := l.keeps(ctx, tx, c, rule, o, old.after()); err != nil {
		return 0, err
	}
	if _, err := l.notes(ctx, tx, c, event{what: coreapi.LateDecided, user: &c.Actor.ID, decision: &in.Decision, until: in.Until, words: &in.Why, files: in.Files}); err != nil {
		return 0, err
	}
	values := map[string]any{"decision": in.Decision, "why": in.Why, "files": in.Files}
	if in.Until != nil {
		values["until"] = in.Until.String()
	}
	return l.version, l.told(ctx, tx, c, o, "Decision", values)
}
