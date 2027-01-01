// Package accounts keeps the savings and deposits of clients: who owns them,
// who signs, what comes in and goes out, what stops them, and the interest.
// The ledger keeps the balances.
package accounts

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

func Actions() []action.Definition {
	see := []action.Name{"accounts.account.view", "clients.client.view"}
	pays := append(slices.Clone(see), "organisation.payment_type.view")
	return []action.Definition{
		{Name: "accounts.account.view", Kind: action.View, Text: "Find and see savings and deposit accounts", Needs: []action.Name{"organisation.office.view", "clients.client.view"}},
		{Name: States, Kind: action.Guest, Text: "A client turns the statement of each month on or off"},
		{Name: "accounts.account.open", Kind: action.Change, Text: "Open an account for a client", Needs: see},
		{Name: "accounts.deposit.make", Kind: action.Money, Text: "Pay money into an account", Needs: pays},
		{Name: "accounts.withdrawal.make", Kind: action.Money, Text: "Take money out of an account", Needs: pays},
		{Name: "accounts.transfer.make", Kind: action.Money, Text: "Move money between accounts", Needs: see},
		{Name: "accounts.movement.undo", Kind: action.Money, Text: "Take back a wrong payment", Needs: see},
		{Name: "accounts.charge.change", Kind: action.Money, Text: "Ask charges from an account, take them or let the client off", Needs: see},
		{Name: "accounts.block.change", Kind: action.Change, Text: "Block an account or hold money, and end it", Needs: see},
		{Name: "accounts.order.change", Kind: action.Change, Text: "Block an account or hold money for a court or an authority, and end it", Needs: see},
		{Name: "accounts.people.save", Kind: action.Change, Text: "Say who owns an account and who signs", Needs: see},
		{Name: "accounts.overdraft.save", Kind: action.Change, Text: "Let an account go below zero", Needs: see},
		{Name: "accounts.staff.assign", Kind: action.Change, Text: "Say who looks after an account", Needs: append(slices.Clone(see), "organisation.employee.view")},
		{Name: "accounts.term.save", Kind: action.Change, Text: "Say what happens when a deposit ends", Needs: see},
		{Name: "accounts.notice.change", Kind: action.Change, Text: "Write down the notice of a client who wants money later", Needs: see},
		{Name: "accounts.payment_order.change", Kind: action.Change, Text: "Prepare a payment and collect its signatures", Needs: see},
		{Name: "accounts.instruction.change", Kind: action.Change, Text: "Begin and end standing instructions", Needs: see},
		{Name: "accounts.status.change", Kind: action.Money, Text: "Close an account, wake it up or give back unclaimed money", Needs: see},
		{Name: "accounts.handover.view", Kind: action.View, Text: "See the money that nobody came for", Needs: see},
		{Name: "accounts.handover.make", Kind: action.Money, Text: "Send unclaimed money to the authority", Needs: append(slices.Clone(pays), "accounts.handover.view")},
		{Name: "accounts.handover_rule.save", Kind: action.Change, Text: "Set when unclaimed money goes to the authority", Needs: []action.Name{"accounts.handover.view"}},
	}
}

// OutsidePayment is the source of entries for payments to other banks. What
// went out can be back only when the partner says so.
const OutsidePayment = "payments.payment"

// Record is the name of an account in the audit trail.
const Record = "accounts.account"

// Payment is one payment of a client, before it is booked.
type Payment struct {
	Account, Client, Office uuid.UUID
	Kind                    coreapi.MovementKind
	Currency                string
	Amount                  decimal.Decimal // above zero comes in
	// Way is how money comes or goes, nothing for a transfer. Cash says that
	// it is paid with notes and coins.
	Way  uuid.UUID
	Cash bool
	// Channel is where the client asks for it, Home the branch of the client,
	// and To the client who gets a transfer.
	Channel  coreapi.PayChannel
	Home, To uuid.UUID
	Product  uuid.UUID
}

// After is done once the payment is booked, in the same transaction.
type After func(ctx context.Context, tx pgx.Tx, entry uuid.UUID) error

// goesOut says that the money leaves the client.
func (p Payment) goesOut(k coreapi.MovementKind) bool {
	return p.Amount.IsNegative() && k == p.Kind && (k == coreapi.MoveWithdrawal || k == coreapi.MoveTransfer && p.To != p.Client)
}

// Module holds what other modules decide about payments.
type Module struct {
	// Checks can refuse a payment of a client, such as the limits do.
	Checks []func(ctx context.Context, tx pgx.Tx, c change.Record, p Payment) (After, error)
	// Refused hears of a payment at night that a check refused. The answer
	// says that it is not tried again.
	Refused func(ctx context.Context, tx pgx.Tx, why error) (bool, error)
	// Needs gives the numbers of the loans of a client that still run. Accounts
	// that wait for loans keep their money until then.
	Needs func(ctx context.Context, q database.Querier, client uuid.UUID) ([]string, error)
	// Cash gives the ledger account of the drawer that takes or gives cash, and
	// writes the branch of the drawer into the payment.
	// Without it no cash is paid here.
	Cash func(ctx context.Context, tx pgx.Tx, c change.Record, p *Payment) (uuid.UUID, error)
	// Counter is the office of the counter where the client stands. Payments
	// belong there, with a receipt. Without it they belong to the office of the
	// account.
	Counter uuid.UUID
	// Channel is where the client asks, when it is not at a counter.
	Channel coreapi.PayChannel
	// Undone hears of an entry that another one took back.
	Undone []func(ctx context.Context, tx pgx.Tx, c change.Record, entry, by uuid.UUID) error
}

// place is where a payment belongs.
func (m *Module) place(h *held) uuid.UUID {
	if m.Counter != uuid.Nil {
		return m.Counter
	}
	return h.office
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var (
	errOver      = problem("account_over", "this account is closed or withdrawn")
	errPending   = problem("account_pending", "this account waits for the first deposit")
	errDormant   = problem("account_dormant", "nobody used this account for a long time; wake it up first, with the client and the ID")
	errUnclaimed = problem("account_unclaimed", "the money of this account was moved to unclaimed money; give it back first")
	errBlocked   = problem("account_blocked", "this account is blocked")
)

// details is what only some accounts have.
type details struct {
	Child *coreapi.AccountChild `json:"child,omitempty"`
	Goal  *coreapi.AccountGoal  `json:"goal,omitempty"`
}

type account struct {
	id        uuid.UUID
	kind      coreapi.AccountKind
	number    string
	client    uuid.UUID
	office    uuid.UUID
	staff     *uuid.UUID
	product   uuid.UUID
	currency  string
	control   uuid.UUID
	status    coreapi.AccountStatus
	signing   coreapi.SigningRule
	allAbove  *decimal.Decimal
	overdraft decimal.Decimal
	unclaimed decimal.Decimal
	details   details
	openedOn  day.Date
	activeOn  *day.Date
	closedOn  *day.Date
	usedOn    day.Date
	warnedOn  *day.Date // that nobody uses it
	reason    *string
	// A deposit keeps the version of its product that was agreed.
	termsVersion *int
	broughtOn    *day.Date // from another system
	version      int
}

const columns = `a.id, a.kind, a.number, a.client_id, a.office_id, a.staff_id, a.product_id, a.currency, a.control_id, a.status, a.signing, a.all_above, a.overdraft, a.unclaimed, a.details,
	a.opened_on, a.active_on, a.closed_on, a.used_on, a.warned_on, a.reason, a.terms_version, a.brought_on, a.version`

func read(ctx context.Context, q database.Querier, rest string, args ...any) ([]account, error) {
	rows, err := q.Query(ctx, `SELECT `+columns+` FROM accounts.account a `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (a account, err error) {
		var text []byte
		if err = r.Scan(&a.id, &a.kind, &a.number, &a.client, &a.office, &a.staff, &a.product, &a.currency, &a.control, &a.status, &a.signing, &a.allAbove, &a.overdraft, &a.unclaimed, &text,
			&a.openedOn, &a.activeOn, &a.closedOn, &a.usedOn, &a.warnedOn, &a.reason, &a.termsVersion, &a.broughtOn, &a.version); err != nil {
			return a, err
		}
		return a, json.Unmarshal(text, &a.details)
	})
}

func (a account) over() bool {
	return a.status == coreapi.AccountClosed || a.status == coreapi.AccountWithdrawn
}

// grown says that the guardian cannot act any more: the child is old enough
// and must bring papers.
func (a account) grown(t products.AccountTerms, today day.Date) bool {
	return a.details.Child != nil && t.Type.GuardianUntil > 0 && a.details.Child.BornOn.YearsTo(today) >= t.Type.GuardianUntil
}

// person is somebody who belongs to an account beside its client.
type person struct {
	client uuid.UUID
	role   coreapi.AccountRole
	from   day.Date
}

func peopleOf(ctx context.Context, q database.Querier, id uuid.UUID) ([]person, error) {
	rows, err := q.Query(ctx, `SELECT client_id, role, from_on FROM accounts.person WHERE account_id = $1 AND until_on IS NULL ORDER BY role, from_on, id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (p person, err error) { return p, r.Scan(&p.client, &p.role, &p.from) })
}

type stop struct {
	id        uuid.UUID
	account   uuid.UUID
	source    coreapi.StopSource
	what      coreapi.StopWhat
	amount    *decimal.Decimal
	reason    string
	about     *uuid.UUID
	from      day.Date
	until     *day.Date
	ended     *day.Date
	endReason *string
}

func stops(ctx context.Context, q database.Querier, rest string, args ...any) ([]stop, error) {
	rows, err := q.Query(ctx, `SELECT id, account_id, source, what, amount, reason, about_id, from_on, until_on, ended_on, end_reason FROM accounts.stop `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (s stop, err error) {
		return s, r.Scan(&s.id, &s.account, &s.source, &s.what, &s.amount, &s.reason, &s.about, &s.from, &s.until, &s.ended, &s.endReason)
	})
}

// held is an account that nobody else can change until the transaction ends,
// with its money and with what stops it.
type held struct {
	account
	ledger.Held
	stops []stop
	terms products.AccountTerms
	term  *term                                    // only of deposits with a term
	moved map[coreapi.MovementKind]decimal.Decimal // in this piece of work
	uses  []noticeUse                              // when it closes
}

// blocks says whether money can go out, or come in.
func (h *held) blocks(out bool) bool { return stopped(h.stops, out) }

func stopped(list []stop, out bool) bool {
	return slices.ContainsFunc(list, func(s stop) bool {
		return s.what == coreapi.StopAll || out && s.what == coreapi.StopDebit || !out && s.what == coreapi.StopCredit
	})
}

func amounts(list []stop) (sum decimal.Decimal) {
	for _, s := range list {
		if s.amount != nil {
			sum = sum.Add(*s.amount)
		}
	}
	return sum
}

// floor is how low the client can take the balance.
func (a account) floor(t products.AccountTerms) decimal.Decimal {
	if a.overdraft.IsPositive() {
		return a.overdraft.Neg()
	}
	return t.BalanceLeast
}

func available(balance, floor decimal.Decimal, list []stop) decimal.Decimal {
	return balance.Sub(amounts(list)).Sub(floor)
}

func (h *held) available() decimal.Decimal {
	return available(h.Balance, h.floor(h.terms), h.stops)
}

// limits says to the ledger what counts when the balance is this. An order
// can hold more than there is; the rest is held as soon as it comes in.
func (h *held) limits(balance decimal.Decimal) (hold, least decimal.Decimal) {
	hold = decimal.Max(decimal.Min(amounts(h.stops), balance), decimal.Zero)
	return hold, decimal.Min(h.floor(h.terms), balance.Sub(hold))
}

// settle writes the limits for a balance, when they are others than before.
func (h *held) settle(ctx context.Context, tx pgx.Tx, balance decimal.Decimal) error {
	hold, least := h.limits(balance)
	if hold.Equal(h.Held.Held) && least.Equal(h.Least) {
		return nil
	}
	h.Held.Held, h.Least = hold, least
	return ledger.SetLimits(ctx, tx, h.id, hold, least)
}

// terms remembers the products of one piece of work.
type terms map[termsKey]products.AccountTerms

type termsKey struct {
	product uuid.UUID
	version int // zero: the one of the day
}

func (m terms) of(ctx context.Context, q database.Querier, a account, on day.Date) (products.AccountTerms, error) {
	k := termsKey{a.product, value(a.termsVersion)}
	if t, known := m[k]; known {
		return t, nil
	}
	t, err := a.termsOn(ctx, q, on)
	m[k] = t
	return t, err
}

func (a account) termsOn(ctx context.Context, q database.Querier, on day.Date) (t products.AccountTerms, err error) {
	if a.termsVersion != nil {
		return products.TermsAt(ctx, q, a.product, *a.termsVersion, on)
	}
	t, _, err = products.TermsOf(ctx, q, a.product, on)
	return t, err
}

// hold reads accounts for a change. The order of the keys is the same
// everywhere, first here and then in the ledger.
func hold(ctx context.Context, tx pgx.Tx, on day.Date, known terms, ids ...uuid.UUID) (map[uuid.UUID]*held, error) {
	these, keys := database.Among("a.id", ids)
	list, err := read(ctx, tx, `WHERE `+these+` ORDER BY a.id FOR UPDATE`, keys...)
	if err != nil {
		return nil, err
	}
	if len(list) != len(ids) {
		return nil, record.NotFound
	}
	money, err := ledger.HoldCustomers(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	open, err := stops(ctx, tx, `WHERE account_id = ANY($1) AND ended_on IS NULL ORDER BY id`, ids)
	if err != nil {
		return nil, err
	}
	agreed, err := termsNow(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]*held{}
	for _, a := range list {
		h := &held{account: a, Held: money[a.id], term: agreed[a.id], moved: map[coreapi.MovementKind]decimal.Decimal{}}
		if h.terms, err = known.of(ctx, tx, a, on); err != nil {
			return nil, err
		}
		h.term.agree(&h.terms)
		out[a.id] = h
	}
	for _, s := range open {
		out[s.account].stops = append(out[s.account].stops, s)
	}
	return out, nil
}

// one holds the account of a form. A version that was read before must be the
// one of now.
func one(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, version *int) (*held, error) {
	found, err := hold(ctx, tx, c.BusinessDate, terms{}, id)
	if err != nil {
		return nil, err
	}
	h := found[id]
	if err := reach.Check(ctx, h.office); err != nil {
		return nil, err
	}
	if version != nil && *version != h.version {
		return nil, record.Changed
	}
	return h, nil
}

func ptr[T any](v T) *T { return &v }

func value[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}

// money writes an amount for people.
func (h *held) money(d decimal.Decimal) string {
	return h.currency + " " + d.StringFixed(int32(h.terms.Currency.Decimals()))
}

// amount reads an amount of a form.
func (h *held) amount(field, text string) (decimal.Decimal, error) {
	return amountOf(h.terms, field, text)
}

func amountOf(t products.AccountTerms, field, text string) (decimal.Decimal, error) {
	d, err := decimal.NewFromString(text)
	if err != nil {
		return d, err // the agreement has checked it
	}
	if !d.Equal(d.Round(int32(t.Currency.Decimals()))) {
		return d, httpapi.Wrong(field, "too_many_decimals", "this currency has fewer digits after the point")
	}
	return d, nil
}

// kept is what the audit trail and the checker see of an account.
func (a account) kept(ctx context.Context, q database.Querier, t products.AccountTerms, trial bool) (map[string]any, error) {
	people, err := peopleOf(ctx, q, a.id)
	if err != nil {
		return nil, err
	}
	ids := []uuid.UUID{a.client}
	for _, p := range people {
		ids = append(ids, p.client)
	}
	who, err := clients.Shorts(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	name := func(id uuid.UUID) string { return who[id].Name + " (" + who[id].Number + ")" }
	places := int32(t.Currency.Decimals())
	out := map[string]any{"name": name(a.client), "kind": a.kind, "product": t.Name, "office": a.office, "status": a.status, "signing": a.signing, "opened on": a.openedOn}
	if !trial {
		out["number"] = a.number
	}
	var owners, signers []string
	for _, p := range people {
		if p.role == coreapi.RoleOwner {
			owners = append(owners, name(p.client))
		} else {
			signers = append(signers, name(p.client))
		}
	}
	put := func(name string, v any, there bool) {
		if there {
			out[name] = v
		}
	}
	put("owners", owners, owners != nil)
	put("signers", signers, signers != nil)
	put("looked after by", a.staff, a.staff != nil)
	if a.allAbove != nil {
		out["all sign above"] = a.currency + " " + a.allAbove.StringFixed(places)
	}
	put("overdraft", a.currency+" "+a.overdraft.StringFixed(places), a.overdraft.IsPositive())
	put("unclaimed", a.currency+" "+a.unclaimed.StringFixed(places), a.unclaimed.IsPositive())
	put("active on", a.activeOn, a.activeOn != nil)
	put("closed on", a.closedOn, a.closedOn != nil)
	put("reason", a.reason, a.reason != nil)
	agreed, err := termsNow(ctx, q, []uuid.UUID{a.id})
	if err != nil {
		return nil, err
	}
	if x := agreed[a.id]; x != nil {
		out["deposit"] = fmt.Sprintf("%s %s for %d %s, %s %% a year", a.currency, x.amount.StringFixed(places), x.length, x.unit, x.rate)
		if x.every > 0 {
			out["deposit"] = fmt.Sprintf("%s, paid every %d %s", out["deposit"], x.every, x.everyUnit)
		}
		put("ends on", x.until, x.until != nil)
		if out["at the end"] = endTexts[x.onEnd]; x.status != coreapi.TermPending && x.status != coreapi.TermOpen {
			out["term"] = x.status
		}
		others := map[string]*uuid.UUID{"money goes to": x.to, "interest goes to": x.interestTo}
		known, err := numbersOf(ctx, q, slices.DeleteFunc([]uuid.UUID{value(x.to), value(x.interestTo)}, func(id uuid.UUID) bool { return id == uuid.Nil }))
		if err != nil {
			return nil, err
		}
		for name, id := range others {
			if id != nil {
				out[name] = known[*id].Number
			}
		}
		put("note", x.note, x.note != nil)
	}
	if c := a.details.Child; c != nil {
		out["child"] = c.Name + ", born " + c.BornOn.String()
	}
	if g := a.details.Goal; g != nil {
		out["goal"] = g.Name + ", " + a.currency + " " + g.Amount
		if g.Until != nil {
			out["goal"] = out["goal"].(string) + ", until " + g.Until.String()
		}
	}
	return out, nil
}

var endTexts = map[coreapi.TermEnd]string{coreapi.EndPayOut: "paid out", coreapi.EndRenewAmount: "renewed, the interest is paid out", coreapi.EndRenewAll: "renewed with the interest"}

// save writes an account with its audit line. What else changes, such as the
// people, is written by also, between the old and the new values.
func (h *held) save(ctx context.Context, tx pgx.Tx, r change.Record, also func() error) (int, error) {
	a := &h.account
	text, err := json.Marshal(a.details)
	if err != nil {
		return 0, err
	}
	was := a.version
	return record.Save(ctx, tx, r, audit.Line{Record: Record, ID: a.id, Office: a.office}, was, map[string]error{"account_pkey": record.Changed}, func() (*map[string]any, error) {
		list, err := read(ctx, tx, `WHERE a.id = $1`, a.id)
		if err != nil || len(list) == 0 {
			return nil, err
		}
		values, err := list[0].kept(ctx, tx, h.terms, r.Trial())
		return &values, err
	}, func() error {
		if err := record.Write(ctx, tx, was, `
			INSERT INTO accounts.account (id, client_id, office_id, staff_id, status, signing, all_above, overdraft, unclaimed, details, active_on, closed_on, used_on, reason, change_id, kind, number, product_id, currency, control_id, opened_on, terms_version, version)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23::integer + 1)`, `
			UPDATE accounts.account SET client_id = $2, office_id = $3, staff_id = $4, status = $5, signing = $6, all_above = $7, overdraft = $8, unclaimed = $9, details = $10, active_on = $11, closed_on = $12, used_on = $13,
				reason = $14, change_id = $15, version = version + 1
			WHERE id = $1 AND kind = $16 AND number = $17 AND product_id = $18 AND currency = $19 AND control_id = $20 AND opened_on = $21 AND terms_version IS NOT DISTINCT FROM $22::integer AND version = $23`,
			a.id, a.client, a.office, a.staff, a.status, a.signing, a.allAbove, a.overdraft, a.unclaimed, string(text), a.activeOn, a.closedOn, a.usedOn, a.reason, r.ID,
			a.kind, a.number, a.product, a.currency, a.control, a.openedOn, a.termsVersion); err != nil {
			return err
		}
		a.version = was + 1
		if also == nil {
			return nil
		}
		return also()
	})
}
