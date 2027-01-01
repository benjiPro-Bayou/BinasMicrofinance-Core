package payments

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
)

// patience is how long we wait for the partner program, which itself waits for
// the partner.
func patience(w partners.Way, tries int) time.Duration {
	return time.Duration(tries*w.Settings.Connection.WaitSeconds)*time.Second + 15*time.Second
}

// again is when a partner is asked again about a payment without an answer.
var again = []time.Duration{10 * time.Second, 30 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}

func wait(asked int) time.Duration { return again[min(asked, len(again)-1)] }

const (
	atOnce       = 64 // messages on their way from one server
	toOnePartner = 16 // so that a slow partner does not hold up the others
)

// Sender sends what was approved and asks about what has no answer.
type Sender struct {
	m       *Module
	i       *program.Institution
	mu      sync.Mutex
	busy    map[uuid.UUID]int // by partner
	all     int
	running sync.WaitGroup
	// Failed hears of work that did not go on.
	Failed func(error)
}

func (m *Module) NewSender(i *program.Institution, failed func(error)) *Sender {
	return &Sender{m: m, i: i, busy: map[uuid.UUID]int{}, Failed: failed}
}

// Look begins the work that is due and says whether there was some.
func (s *Sender) Look(ctx context.Context) (bool, error) {
	// Money waits while we cannot prove to ourselves that the keys are safe.
	if err := s.i.Vault.MoneyAllowed(); err != nil {
		return false, err
	}
	some := false
	for {
		full := []uuid.UUID{}
		s.mu.Lock()
		all := s.all
		for id, n := range s.busy {
			if n >= toOnePartner {
				full = append(full, id)
			}
		}
		s.mu.Unlock()
		if all >= atOnce {
			return some, nil
		}
		keys, err := s.i.Keys(ctx)
		if err != nil {
			return some, err
		}
		var t *task
		if err := pgx.BeginFunc(ctx, s.i.Pool, func(tx pgx.Tx) (err error) {
			t, err = s.m.take(ctx, tx, keys, full)
			return err
		}); err != nil || t == nil {
			return some, err
		}
		if some = true; t.done {
			continue
		}
		s.count(t.Partner, 1)
		s.running.Go(func() {
			defer s.count(t.Partner, -1)
			// What is on its way is finished, also while the program stops.
			if err := s.m.send(context.WithoutCancel(ctx), s.i, keys, *t); err != nil {
				s.Failed(err)
			}
		})
	}
}

// Wait returns when nothing is on its way any more.
func (s *Sender) Wait() { s.running.Wait() }

func (s *Sender) count(partner uuid.UUID, n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.all += n
	if s.busy[partner] += n; s.busy[partner] == 0 {
		delete(s.busy, partner)
	}
}

// task is one message to a partner.
type task struct {
	row
	way      partners.Way
	service  coreapi.PartnerService
	question bool      // about a payment, and no payment
	message  uuid.UUID // the number of the message
	done     bool      // nothing has to be sent
}

func begin(ctx context.Context, tx pgx.Tx) (change.Record, error) {
	date, err := organisation.HoldBusinessDate(ctx, tx)
	if err != nil {
		return change.Record{}, err
	}
	return change.OnServer(ctx, tx, "payments.payment.send", date, change.ServerWork)
}

// take writes down that the next message goes out, before it does.
func (m *Module) take(ctx context.Context, tx pgx.Tx, keys *personal.Keys, full []uuid.UUID) (*task, error) {
	if _, err := organisation.HoldBusinessDate(ctx, tx); err != nil {
		return nil, err
	}
	list, err := rows(ctx, tx, `WHERE p.state IN ('approved', 'sending', 'unknown') AND p.next_at <= now() AND p.partner_id <> ALL($1) ORDER BY p.next_at LIMIT 1 FOR UPDATE OF p SKIP LOCKED`, full)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	t := &task{row: list[0]}
	if t.way, err = partners.Of(ctx, tx, t.Partner, t.Settings); err != nil {
		return nil, err
	}
	if t.State == coreapi.PayUnknown {
		s := partners.Service(t.way.Settings, coreapi.ServiceStatus)
		if s == nil { // the settings cannot change for this payment, so staff decide
			t.done = true
			_, err := tx.Exec(ctx, `UPDATE payments.payment SET next_at = NULL WHERE id = $1`, t.ID)
			return t, err
		}
		if t.message, err = uuid.NewV7(); err != nil {
			return nil, err
		}
		t.service, t.question = *s, true
		t.Asked++
		_, err = tx.Exec(ctx, `UPDATE payments.payment SET asked = $2, next_at = $3 WHERE id = $1`, t.ID, t.Asked, time.Now().Add(patience(t.way, t.way.Settings.Connection.CheckTries)+wait(t.Asked)))
		return t, err
	}
	s := partners.Service(t.way.Settings, t.Service)
	if s == nil {
		return nil, errors.New("payments: the settings of a payment have no service for it")
	}
	t.service = *s
	if t.State == coreapi.PayApproved {
		today, err := organisation.BusinessDate(ctx, tx)
		if err != nil {
			return nil, err
		}
		if t.way.Open(t.Service, today) != nil { // stopped since the client asked
			t.done = true
			c, err := begin(ctx, tx)
			if err != nil {
				return nil, err
			}
			return t, m.notSent(ctx, tx, keys, c, t.row, t.way, "stopped")
		}
		id, err := uuid.NewV7()
		if err != nil {
			return nil, err
		}
		t.Message = &id
		if err := note(ctx, tx, t.ID, t.Partner, coreapi.StepSent, ""); err != nil {
			return nil, err
		}
	}
	// The same number after a stop of this program: the partner program sends
	// it once and says what came of it.
	t.message = *t.Message
	_, err = tx.Exec(ctx, `UPDATE payments.payment SET state = 'sending', message_id = $2, next_at = $3, version = version + CASE WHEN state = 'sending' THEN 0 ELSE 1 END WHERE id = $1`, t.ID, t.message, time.Now().Add(patience(t.way, 1)+5*time.Second))
	return t, err
}

// send asks the partner and writes down what came back.
func (m *Module) send(ctx context.Context, i *program.Institution, keys *personal.Keys, t task) error {
	number := personal.New("")
	if len(t.number) > 0 { // the sender of money that goes back may have given none
		var err error
		if number, err = keys.Open(ctx, numberPlace, t.ID.String(), t.number); err != nil {
			return err
		}
	}
	bank, err := t.bank(ctx, i.Pool)
	if err != nil {
		return err
	}
	from, err := accounts.Parties(ctx, i.Pool, []uuid.UUID{t.Account})
	if err != nil {
		return err
	}
	if t.Visitor != nil {
		from[t.Account] = coreapi.CounterParty{Name: *t.Visitor}
	}
	currency, err := organisation.Currency(ctx, i.Pool, t.Currency)
	if err != nil {
		return err
	}
	text := func(d decimal.Decimal) string { return d.StringFixed(int32(currency.Decimals())) }
	v := values(t.Reference, t.Currency, text(t.Arrives), number.Reveal(), bank, t.Service)
	for name, text := range map[coreapi.PartnerOurField]string{coreapi.OursFromNumber: from[t.Account].Number, coreapi.OursFromName: from[t.Account].Name, coreapi.OursToName: t.Name, coreapi.OursNote: value(t.Note), coreapi.OursFee: text(t.PartnerFee),
		coreapi.OursPartnerReference: value(t.PartnerReference)} {
		v[string(name)] = text
	}
	if t.Service == coreapi.ServiceBill {
		delete(v, string(coreapi.OursToNumber))
		v[string(coreapi.OursBillNumber)], v[string(coreapi.OursBillReference)] = number.Reveal(), value(t.BillReference)
		if !t.question {
			sent, err := openFilled(ctx, i.Pool, keys, t.ID)
			if err != nil {
				return err
			}
			t.service = with(t.service, sent)
		}
	}
	if t.Arrival != nil {
		first, err := referenceOf(ctx, i.Pool, *t.Arrival)
		if err != nil {
			return err
		}
		v[string(coreapi.OursFirstReference)], v[string(coreapi.OursPartnerReference)] = first, first
	}
	if t.question {
		v[string(coreapi.OursFirstReference)] = t.Reference
	}
	r, err := m.talk(ctx, i, t.way, false, t.message, t.service, !t.question, t.Reference, text(t.Arrives), v)
	if errors.Is(err, inside.ErrAway) {
		// Perhaps it went out and perhaps not. The same number asks again.
		_, err = i.Pool.Exec(ctx, `UPDATE payments.payment SET next_at = now() + interval '5 seconds' WHERE id = $1 AND state = 'sending' AND message_id = $2`, t.ID, t.message)
		return err
	}
	if err != nil {
		return err
	}
	// The answer must not get lost because the database was busy for a moment.
	for n := range 3 {
		if err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error { return m.answered(ctx, tx, keys, t, r) }); err == nil {
			break
		}
		time.Sleep(time.Duration(n+1) * 200 * time.Millisecond)
	}
	return err
}

// answered brings a payment to what the partner said.
func (m *Module) answered(ctx context.Context, tx pgx.Tx, keys *personal.Keys, t task, r inside.PartnerResult) error {
	// Always the date first, so that two never wait for each other.
	if _, err := organisation.HoldBusinessDate(ctx, tx); err != nil {
		return err
	}
	p, err := held(ctx, tx, t.ID)
	if err != nil {
		return err
	}
	if t.question && p.State != coreapi.PayUnknown || !t.question && (p.State != coreapi.PaySending || p.Message == nil || *p.Message != t.message) {
		return nil // somebody decided it meanwhile
	}
	if reference := r.Found["partner_reference"]; reference != "" && p.PartnerReference == nil {
		p.PartnerReference = ptr(cut(reference, 100))
	}
	if err := m.went(ctx, tx, keys, t.way, t.service, r); err != nil {
		return err
	}
	if t.question && r.Result != inside.ResultPaid && r.Result != inside.ResultFailed {
		return note(ctx, tx, p.ID, p.Partner, coreapi.StepAsked, r.Problem)
	}
	c, err := begin(ctx, tx)
	if err != nil {
		return err
	}
	switch {
	case r.Result == inside.ResultPaid:
		if err := m.paid(ctx, tx, keys, c, p, t.way, ""); err != nil {
			return err
		}
		return m.keepToken(ctx, tx, keys, p, t.way, r.Found["token"])
	case r.Result == inside.ResultFailed:
		return m.failed(ctx, tx, keys, c, p, t.way, r.Why, false, "")
	case r.Result == inside.ResultNotSent:
		return m.notSent(ctx, tx, keys, c, p, t.way, r.Problem)
	}
	return m.unknown(ctx, tx, keys, c, p, t.way, r)
}

// went counts how the partner does, and tells staff what they must know.
func (m *Module) went(ctx context.Context, tx pgx.Tx, keys *personal.Keys, w partners.Way, s coreapi.PartnerService, r inside.PartnerResult) error {
	if r.Problem == "code_not_known" {
		if err := m.TellStaff(ctx, tx, keys, "partners.settings.save", nil, alertCode, map[string]string{"partner": w.Partner.Name, "code": cut(r.Code, 60)}); err != nil {
			return err
		}
	}
	after := w.Settings.Limits.StopAfter
	stopped, err := partners.Went(ctx, tx, w.Partner.Id, s.Service, r.Result == inside.ResultPaid || r.Result == inside.ResultFailed, after, func() (change.Record, error) { return begin(ctx, tx) })
	if err != nil || !stopped {
		return err
	}
	return m.TellStaff(ctx, tx, keys, partners.OpenService, nil, alertStopped, map[string]string{"partner": w.Partner.Name, "service": serviceTexts[s.Service], "count": strconv.Itoa(after)})
}

var serviceTexts = map[coreapi.PartnerServiceName]string{coreapi.ServiceNameCheck: "Name check", coreapi.ServiceSend: "Send money", coreapi.ServiceReceive: "Receive money", coreapi.ServiceStatus: "Status of a payment", coreapi.ServiceReverse: "Return a payment",
	coreapi.ServiceAskPayment: "Ask for a payment", coreapi.ServiceBalance: "Balance", coreapi.ServiceStatement: "Statement", coreapi.ServiceBill: "Bills", coreapi.ServiceQr: "QR payments",
	coreapi.ServiceAliasFind: "Find an alias", coreapi.ServiceAliasAdd: "Add an alias", coreapi.ServiceAliasChange: "Change an alias", coreapi.ServiceAliasRemove: "Remove an alias", coreapi.ServiceAliasMove: "Move an alias"}

// pot is the money that the payment uses.
func (p row) pot(w partners.Way) pot {
	if p.Arrival != nil {
		return potFor(w, w.Settings.Money.In)
	}
	return potOf(w)
}

func (p row) clearing() coreapi.PartnerAccountName {
	if p.Arrival != nil {
		return coreapi.AccountClearingIn
	}
	return coreapi.AccountClearingOut
}

func (p row) cost(ctx context.Context, tx pgx.Tx) (c cost, err error) {
	c = cost{amount: p.Amount, arrives: p.Arrives, fee: p.Fee, tax: p.Tax, partner: p.PartnerFee}
	c.currency, err = organisation.Currency(ctx, tx, p.Currency)
	return c, err
}

// save writes the new state of a payment with its step and its audit line.
func (p row) save(ctx context.Context, tx pgx.Tx, c change.Record, step coreapi.PartnerPaymentStepWhat, about string, settled bool, next *time.Time) error {
	if _, err := tx.Exec(ctx, `UPDATE payments.payment SET state = $2, partner_reference = $3, why = $4, settled = $5, next_at = $6, ended_at = CASE WHEN $2 IN ('paid', 'failed') THEN now() END, version = version + 1 WHERE id = $1`, p.ID, p.State, p.PartnerReference, p.Why, settled, next); err != nil {
		return err
	}
	if err := note(ctx, tx, p.ID, p.Partner, step, about); err != nil {
		return err
	}
	told := map[string]any{"name": p.Reference, "state": stateTexts[p.State]}
	if p.Why != nil {
		told["why"] = *p.Why
	}
	if about != "" && step == coreapi.StepDecided {
		told["reason"] = about
	}
	return tell(ctx, tx, c, audit.Line{Record: Record, ID: p.ID, Office: p.Office, New: told}, p.Version+1)
}

var stateTexts = map[coreapi.PartnerPaymentState]string{coreapi.PayApproved: "approved", coreapi.PaySending: "on its way", coreapi.PayUnknown: "no clear answer", coreapi.PayPaid: "paid", coreapi.PayFailed: "failed"}

// news tells the client.
func (m *Module) news(ctx context.Context, tx pgx.Tx, keys *personal.Keys, p row, kind string) error {
	x, err := p.cost(ctx, tx)
	if err != nil {
		return err
	}
	bank, err := p.bank(ctx, tx)
	if err != nil {
		return err
	}
	if p.Visitor != nil && kind == tellBack {
		kind = tellFetch
	}
	err = m.tells(ctx, tx, keys, p, kind, func(string) map[string]string {
		return map[string]string{"amount": p.Currency + " " + x.text(p.Amount), "bank": bank.Name, "reference": p.Reference}
	})
	return err
}

func decided(by string, step coreapi.PartnerPaymentStepWhat) coreapi.PartnerPaymentStepWhat {
	if by != "" {
		return coreapi.StepDecided
	}
	return step
}

// paid ends a payment that arrived. What the partner takes for it leaves the
// loaded money now, or is settled later.
func (m *Module) paid(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, p row, w partners.Way, reason string) error {
	x, err := p.cost(ctx, tx)
	if err != nil {
		return err
	}
	settled, taken := false, x.clears()
	side := map[coreapi.PartnerPotKind]coreapi.PartnerAccountName{coreapi.PotWithPartner: coreapi.AccountWithPartner, coreapi.PotWithUs: coreapi.AccountPartnerDeposit}[p.pot(w).kind]
	if side != "" {
		settled = true
		top, err := organisation.TopOffice(ctx, tx)
		if err != nil {
			return err
		}
		from, err := line(top, w.Account(p.clearing()), x.currency, x.clears().Neg())
		if err != nil {
			return err
		}
		to, err := line(top, w.Account(side), x.currency, x.clears())
		if err != nil {
			return err
		}
		if _, err := ledger.Post(ctx, tx, c, ledger.Entry{Source: "payments.paid", SourceID: p.ID, Office: top, Reference: p.Reference, Lines: append(from, to...)}); err != nil {
			return err
		}
		if side == coreapi.AccountWithPartner {
			taken = taken.Neg()
		}
	}
	if err := m.changePot(ctx, tx, keys, w, p.pot(w), taken, x.clears().Neg()); err != nil {
		return err
	}
	p.State, p.Why = coreapi.PayPaid, nil
	if err := p.save(ctx, tx, c, decided(reason, coreapi.StepPaid), reason, settled, nil); err != nil {
		return err
	}
	return m.news(ctx, tx, keys, p, tellPaid)
}

// failed gives the money back. The partner said that it did not pay, or it
// surely never heard of the payment; then the fee always comes back too.
func (m *Module) failed(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, p row, w partners.Way, why string, never bool, reason string) error {
	x, err := p.cost(ctx, tx)
	if err != nil {
		return err
	}
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return err
	}
	if p.Visitor != nil { // the cash comes back with the fee, always
		if err := p.waits(ctx, tx, c, w, x, top); err != nil {
			return err
		}
	} else if w.Settings.Fees.IfFailed == coreapi.FeeKeep && !never && p.Arrival == nil {
		// The fee is for the work, so only what was to arrive comes back.
		sides, err := line(top, w.Account(coreapi.AccountClearingOut), x.currency, x.clears().Neg())
		if err != nil {
			return err
		}
		ours, err := line(p.Home, w.Account(coreapi.AccountFeeIncome), x.currency, x.partner)
		if err != nil {
			return err
		}
		if _, err := m.Accounts.Book(ctx, tx, c, accounts.Other{Account: p.Account, Kind: coreapi.MoveTransfer, Amount: p.Arrives, Source: "payments.back", SourceID: p.ID, Lines: append(sides, ours...), Owed: true,
			What: "payment to " + p.to() + " came back", Note: value(p.Note), Reference: p.Reference, Channel: p.Channel, Office: p.Office}); err != nil {
			return err
		}
	} else {
		if p.Moved != nil {
			if _, err := ledger.Undo(ctx, tx, c, *p.Moved, "the second partner did not pay either"); err != nil {
				return err
			}
		}
		if _, err := m.Accounts.GiveBack(ctx, tx, c, p.Entry, "The payment to "+p.to()+" did not arrive", p.Date); err != nil {
			return err
		}
	}
	if err := m.letGo(ctx, tx, keys, option{w, x, p.Arrival != nil}, p.Amount, p.Date); err != nil {
		return err
	}
	if err := billBack(ctx, tx, p, p.Amount); err != nil {
		return err
	}
	if p.Arrival != nil { // it can be tried again
		if _, err := tx.Exec(ctx, `UPDATE payments.arrival SET returned = returned - $2 WHERE id = $1`, *p.Arrival, p.Amount); err != nil {
			return err
		}
	}
	p.State, p.Why = coreapi.PayFailed, orNone(cut(why, 300))
	if err := p.save(ctx, tx, c, decided(reason, coreapi.StepFailed), reason, true, nil); err != nil {
		return err
	}
	if p.Visitor == nil && p.Arrival == nil {
		if err := m.CameBack(ctx, tx, c, p.ID); err != nil {
			return err
		}
	}
	return m.news(ctx, tx, keys, p, tellBack)
}

// unknown keeps the money on hold and asks again later.
func (m *Module) unknown(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, p row, w partners.Way, r inside.PartnerResult) error {
	p.State = coreapi.PayUnknown
	var next *time.Time
	if partners.Service(w.Settings, coreapi.ServiceStatus) != nil {
		next = ptr(time.Now().Add(wait(0)))
	} else if err := m.TellStaff(ctx, tx, keys, "payments.payment.decide", nil, alertDecide, map[string]string{"partner": w.Partner.Name, "reference": p.Reference}); err != nil {
		return err
	}
	if err := p.save(ctx, tx, c, coreapi.StepNoAnswer, r.Problem, false, next); err != nil {
		return err
	}
	return m.news(ctx, tx, keys, p, tellWaits)
}

// notSent goes to the second partner, because the first surely did not get it.
// Without one the client has the money back with the fee.
func (m *Module) notSent(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, p row, w partners.Way, why string) error {
	if err := note(ctx, tx, p.ID, p.Partner, coreapi.StepNotSent, why); err != nil {
		return err
	}
	old, err := p.cost(ctx, tx)
	if err != nil {
		return err
	}
	back := func() error { return m.failed(ctx, tx, keys, c, p, w, "The payment could not be sent", true, "") }
	// Only the biller itself takes the money for its bill.
	if p.First != nil || p.Arrival != nil || p.Service == coreapi.ServiceBill {
		return back()
	}
	bank, err := partners.Bank(ctx, tx, p.Bank)
	if err != nil {
		return err
	}
	a := ask{client: p.Client, service: p.Service, bank: bank, channel: p.Channel, currency: old.currency, amount: p.Amount, today: c.BusinessDate}
	if err := a.setClock(ctx, tx); err != nil {
		return err
	}
	o, err := a.choose(ctx, tx, func(w partners.Way) error { p := potOf(w); return p.hold(ctx, tx) }, p.Partner)
	if err != nil {
		if isProblem(err) && !errors.Is(err, record.NotFound) {
			return back()
		}
		return err
	}
	// The client said yes to one sum and one fee. Only the part of the
	// partner changes, and that is our gain or loss.
	now := old
	now.partner = o.cost.partner
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return err
	}
	var sides []ledger.Line
	for _, x := range []struct {
		office  uuid.UUID
		account uuid.UUID
		credit  decimal.Decimal
	}{{top, w.Account(coreapi.AccountClearingOut), old.clears().Neg()}, {top, o.way.Account(coreapi.AccountClearingOut), now.clears()}, {p.Home, o.way.Account(coreapi.AccountFeeIncome), old.partner.Sub(now.partner)}} {
		l, err := line(x.office, x.account, old.currency, x.credit)
		if err != nil {
			return err
		}
		sides = append(sides, l...)
	}
	moved, err := ledger.Post(ctx, tx, c, ledger.Entry{Source: "payments.moved", SourceID: p.ID, Office: top, Reference: p.Reference, Lines: sides})
	if err != nil {
		return err
	}
	if err := m.letGo(ctx, tx, keys, option{way: w, cost: old}, p.Amount, p.Date); err != nil {
		return err
	}
	if err := m.reserve(ctx, tx, keys, option{way: o.way, cost: now}, p.Amount, p.Date); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE payments.payment SET state = 'approved', first_partner_id = partner_id, partner_id = $2, settings_number = $3, partner_fee = $4, moved_entry = $5, message_id = NULL, next_at = now(), version = version + 1 WHERE id = $1`,
		p.ID, o.way.Partner.Id, o.way.Number, now.partner, moved.ID); err != nil {
		return err
	}
	if err := note(ctx, tx, p.ID, o.way.Partner.Id, coreapi.StepOtherPartner, ""); err != nil {
		return err
	}
	return tell(ctx, tx, c, audit.Line{Record: Record, ID: p.ID, Office: p.Office, New: map[string]any{"name": p.Reference, "first partner did not get it": w.Partner.Name, "partner": o.way.Partner.Name}}, p.Version+1)
}

// Decide ends a payment without an answer by hand.
func (m *Module) Decide(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, id uuid.UUID, in coreapi.PartnerPaymentDecision) (int, error) {
	in.PartnerReference = orNone(value(in.PartnerReference))
	if err := record.Texts(map[string]*string{"reason": &in.Reason, "partner_reference": in.PartnerReference}); err != nil {
		return 0, err
	}
	p, err := held(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if err := p.near(ctx); err != nil {
		return 0, err
	}
	switch {
	case p.State != coreapi.PayUnknown:
		return 0, problem("payment_not_open", "only a payment without an answer is decided by hand")
	case p.Version != in.Version:
		return 0, record.Changed
	}
	c.AskedOf(p.Office)
	c.Moves(p.Amount)
	w, err := partners.Of(ctx, tx, p.Partner, p.Settings)
	if err != nil {
		return 0, err
	}
	if in.PartnerReference != nil {
		p.PartnerReference = in.PartnerReference
	}
	if in.Result == coreapi.DecidePaid {
		err = m.paid(ctx, tx, keys, c, p, w, in.Reason)
	} else {
		err = m.failed(ctx, tx, keys, c, p, w, "", false, in.Reason)
	}
	return p.Version + 1, err
}
