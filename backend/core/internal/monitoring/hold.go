package monitoring

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/remittances"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

const (
	// waitsFor: without an answer until then a held payment is refused.
	waitsFor = 4 * time.Hour
	// standingDays: a payment order is tried again in the next nights.
	standingDays = 3
)

// The teller hears that the payment waits, and never why.
var (
	errWaits   = httpapi.Problem{Status: 409, Code: "payment_waits", Message: "head office looks at this payment first; no money has left, and you get a message when it can be done"}
	errRefused = httpapi.Problem{Status: 409, Code: "payment_refused", Message: "head office refused this payment today"}
	errAnswer  = problem("payment_decided", "somebody answered already, or the time is over")
)

// risky is a payment that a rule stopped.
type risky struct {
	rule              coreapi.MonitoringRuleKind
	kind              coreapi.HeldPaymentKind
	about, client, to uuid.UUID
	office            uuid.UUID
	currency          string
	amount            decimal.Decimal
	standing          bool
}

// Hold travels as an error, and is written down once the payment is undone.
type Hold struct {
	httpapi.Problem
	what risky
}

func (h Hold) Unwrap() error { return h.Problem }

// Before asks the rules about a payment that is about to be booked. Each
// question reads only rows of this client. It is one more check of accounts.
func (m *Module) Before(ctx context.Context, tx pgx.Tx, c change.Record, p accounts.Payment) (accounts.After, error) {
	if !p.Amount.IsNegative() || p.Kind != coreapi.MoveWithdrawal && (p.Kind != coreapi.MoveTransfer || p.To == p.Client) {
		return nil, nil
	}
	all, err := rules(ctx, tx)
	if err != nil {
		return nil, err
	}
	fresh, fast, slept := all[coreapi.RuleHoldNew], all[coreapi.RuleHoldFast], all[coreapi.RuleHoldSlept]
	if !fresh.active && !fast.active && !slept.active {
		return nil, nil
	}
	if currency, err := base(ctx, tx); err != nil || currency.Code() != p.Currency {
		return nil, err
	}
	b, err := accounts.Earlier(ctx, tx, p.Client, p.Account, p.Currency, c.BusinessDate, max(fast.days, 1), time.Now().AddDate(0, 0, -slept.days))
	if err != nil {
		return nil, err
	}
	// What left today counts too, so that ten small payments are one large one.
	amount := p.Amount.Neg()
	today := b.Today.Add(amount)
	x := risky{kind: coreapi.HeldPaymentKind(p.Kind), about: p.Account, client: p.Client, to: p.To, office: p.Office, currency: p.Currency, amount: amount, standing: p.Channel == coreapi.ChannelStanding}
	switch {
	case slept.active && b.WokenOn != nil && !today.LessThan(slept.amount):
		x.rule = slept.kind
	case fresh.active && !today.LessThan(fresh.amount) && (b.First == nil || c.BusinessDate.Add(-fresh.days).Before(*b.First)):
		x.rule = fresh.kind
	case fast.active && !b.In.LessThan(fast.amount) && !today.LessThan(fast.amount) && !b.Out.Add(amount).Mul(decimal.NewFromInt(100)).LessThan(b.In.Mul(decimal.NewFromInt(int64(value(fast.percent))))):
		x.rule = fast.kind
	default:
		return nil, nil
	}
	return x.pass(ctx, tx, c)
}

// Paid asks the rule about money sent by name that was just paid, in the same
// transaction. An error undoes the payment, so no money leaves.
func (m *Module) Paid(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID) error {
	all, err := rules(ctx, tx)
	r := all[coreapi.RuleHoldSent]
	if err != nil || !r.active {
		return err
	}
	currency, err := base(ctx, tx)
	if err != nil {
		return err
	}
	list, err := remittances.SentOf(ctx, tx, []uuid.UUID{id})
	if err != nil || len(list) == 0 {
		return err
	}
	s := list[0]
	if s.Currency != currency.Code() || s.Amount.LessThan(r.amount) || !c.BusinessDate.Add(-r.days).Before(s.Day) {
		return nil
	}
	x := risky{rule: r.kind, kind: coreapi.HeldRemittance, about: id, client: s.Client, office: c.Served(), currency: s.Currency, amount: s.Amount}
	after, err := x.pass(ctx, tx, c)
	if err != nil {
		return err
	}
	return after(ctx, tx, id)
}

// pass lets a payment through that somebody let go, once.
func (x risky) pass(ctx context.Context, tx pgx.Tx, c change.Record) (accounts.After, error) {
	var id uuid.UUID
	var state coreapi.HeldPaymentState
	err := tx.QueryRow(ctx, `SELECT id, state FROM monitoring.held WHERE about_id = $1 AND kind = $2 AND amount = $3 AND to_id IS NOT DISTINCT FROM $4
			AND (state = 'let_go' AND good_until >= $5 OR state = 'refused' AND refused_on = $5) ORDER BY state = 'let_go' DESC, id DESC LIMIT 1 FOR UPDATE`,
		x.about, x.kind, x.amount, orNull(x.to), c.BusinessDate).Scan(&id, &state)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, Hold{errWaits, x}
	case err != nil:
		return nil, err
	case state == coreapi.HeldRefused:
		return nil, errRefused
	}
	return func(ctx context.Context, tx pgx.Tx, entry uuid.UUID) error {
		_, err := tx.Exec(ctx, `UPDATE monitoring.held SET state = 'used', entry_id = $2, version = version + 1 WHERE id = $1`, id, entry)
		return err
	}, nil
}

func orNull(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// KeepHold writes down a payment that waits. Other errors it leaves alone and
// says no.
func KeepHold(ctx context.Context, q database.Querier, why error, user *uuid.UUID) (bool, error) {
	var h Hold
	if !errors.As(why, &h) {
		return false, nil
	}
	x := h.what
	if _, err := q.Exec(ctx, `UPDATE monitoring.held SET state = 'over', version = version + 1 WHERE about_id = $1 AND state = 'waiting' AND held_at < $2`, x.about, time.Now().Add(-waitsFor)); err != nil {
		return true, err
	}
	_, err := q.Exec(ctx, `INSERT INTO monitoring.held (rule, kind, about_id, client_id, to_id, office_id, currency, amount, standing, user_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) ON CONFLICT DO NOTHING`,
		x.rule, x.kind, x.about, x.client, orNull(x.to), x.office, x.currency, x.amount, x.standing, user)
	return true, err
}

type heldRow struct {
	coreapi.HeldPayment
	about, client, office uuid.UUID
	to, user, change      *uuid.UUID
	amount                decimal.Decimal
	standing              bool
}

const stateNow = `CASE WHEN x.state = 'waiting' AND x.held_at < clock_timestamp() - interval '4 hours' THEN 'over' ELSE x.state END`

func heldRows(ctx context.Context, q database.Querier, rest string, args ...any) ([]heldRow, error) {
	rows, err := q.Query(ctx, `SELECT x.id, x.rule, x.kind, x.about_id, x.client_id, x.to_id, x.office_id, x.currency, x.amount, x.standing, x.user_id, x.held_at, `+stateNow+`, x.reason, x.version, x.change_id FROM monitoring.held x `+rest, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (h heldRow, err error) {
		return h, r.Scan(&h.Id, &h.Rule, &h.Kind, &h.about, &h.client, &h.to, &h.office, &h.Currency, &h.amount, &h.standing, &h.user, &h.HeldAt, &h.State, &h.Reason, &h.Version, &h.change)
	})
	if err != nil {
		return nil, err
	}
	var who, offices, users, books []uuid.UUID
	for _, h := range list {
		who, offices, books = append(who, h.client), append(offices, h.office), append(books, h.about)
		if h.to != nil {
			who = append(who, *h.to)
		}
		if h.user != nil {
			users = append(users, *h.user)
		}
	}
	names, places, people, err := namesOf(ctx, q, who, offices, users)
	if err != nil {
		return nil, err
	}
	numbers, err := accounts.Briefs(ctx, q, books)
	if err != nil {
		return nil, err
	}
	write, err := amounts(ctx, q)
	for n := range list {
		h := &list[n]
		h.Client, h.Office, h.Until = named(names, h.client), named(places, h.office), h.HeldAt.Add(waitsFor)
		h.Amount = write(h.Currency, h.amount)
		if h.to != nil {
			to := named(names, *h.to)
			h.To = &to
		}
		if h.user != nil {
			by := people[*h.user]
			h.AskedBy = &by
		}
		if a, there := numbers[h.about]; there {
			h.Account = &a.Number
		}
	}
	return list, err
}

// amounts writes amounts with the decimals of their currency.
func amounts(ctx context.Context, q database.Querier) (func(string, decimal.Decimal) string, error) {
	list, err := organisation.Currencies(ctx, q)
	decimals := map[string]int32{}
	for _, c := range list {
		decimals[c.Code] = int32(c.Decimals)
	}
	return func(code string, d decimal.Decimal) string { return d.StringFixed(decimals[code]) }, err
}

// Held gives payments that wait, the oldest first, or those that were
// answered, the newest first.
func (m *Module) Held(ctx context.Context, q database.Querier, p coreapi.ListHeldPaymentsParams) (out coreapi.HeldPaymentList, err error) {
	out.Items = []coreapi.HeldPayment{}
	w := choose(ctx)
	order, next := ` ORDER BY x.id`, `x.id > ?`
	if value(p.List) == coreapi.HeldDecided {
		order, next = ` ORDER BY x.id DESC`, `x.id < ?`
		w.sql += ` AND ` + stateNow + ` <> 'waiting'`
	} else {
		w.sql += ` AND x.state = 'waiting' AND ` + stateNow + ` = 'waiting'`
	}
	if err := w.about(ctx, q, "", p.Client, p.Office, p.Search); err != nil {
		return out, err
	}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	if after != nil {
		w.and(next, *after)
	}
	limit := listing.Limit(p.Limit)
	list, err := heldRows(ctx, q, w.sql+order+fmt.Sprintf(` LIMIT %d`, limit+1), w.args...)
	if err != nil {
		return out, err
	}
	list, out.Next = page(list, limit, func(h heldRow) uuid.UUID { return h.Id })
	var changes []uuid.UUID
	for _, h := range list {
		if h.change != nil {
			changes = append(changes, *h.change)
		}
	}
	made, err := m.Made(ctx, q, changes)
	for _, h := range list {
		if h.change != nil {
			by := made[*h.change].AskedBy
			h.DecidedBy = &by
		}
		out.Items = append(out.Items, h.HeldPayment)
	}
	return out, err
}

// DecideHeld lets a payment go or refuses it. Letting it go books nothing: the
// teller does the payment again, with the client and the cash there.
func (m *Module) DecideHeld(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.HeldDecision) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	list, err := heldRows(ctx, tx, `WHERE x.id = $1 FOR UPDATE`, id)
	switch {
	case err != nil:
		return 0, err
	case len(list) == 0 || reach.Check(ctx, list[0].office) != nil:
		return 0, record.NotFound
	case list[0].State != coreapi.HeldIsWaiting:
		return 0, errAnswer
	case list[0].Version != in.Version:
		return 0, record.Changed
	}
	h := list[0]
	state, kind := coreapi.HeldRefused, notDone
	var good, refused *day.Date
	if in.LetGo {
		state, kind = coreapi.HeldLetGo, letGo
		until := c.BusinessDate
		if h.standing {
			until = until.Add(standingDays)
		}
		good = &until
	} else {
		refused = &c.BusinessDate
	}
	version, err := record.Save(ctx, tx, c, audit.Line{Record: HeldRecord, ID: id, Office: h.office}, h.Version, nil, func() (*map[string]any, error) {
		now, err := heldRows(ctx, tx, `WHERE x.id = $1`, id)
		if err != nil || len(now) == 0 {
			return nil, err
		}
		values := map[string]any{"name": now[0].Client.Name, "client": h.client, "amount": h.Currency + " " + h.Amount, "what": h.Kind, "rule": ruleNames[h.Rule], "state": now[0].State}
		if now[0].Reason != nil {
			values["reason"] = *now[0].Reason
		}
		return &values, nil
	}, func() error {
		return record.Write(ctx, tx, in.Version, "", `UPDATE monitoring.held SET state = $2, reason = $3, good_until = $4, refused_on = $5, change_id = $6, version = version + 1 WHERE id = $1 AND version = $7`,
			id, state, in.Reason, good, refused, c.ID)
	})
	if err != nil || c.Trial() || h.user == nil {
		return version, err
	}
	return version, m.Staff(ctx, tx, k, []uuid.UUID{*h.user}, kind, map[string]string{"amount": h.Currency + " " + h.Amount})
}

// tellHeld says to those who can answer that a payment waits.
func (m *Module) tellHeld(ctx context.Context, tx pgx.Tx, k *personal.Keys) error {
	rows, err := tx.Query(ctx, `WITH new AS (UPDATE monitoring.held SET told = true WHERE NOT told AND state = 'waiting' RETURNING office_id) SELECT DISTINCT office_id FROM new`)
	if err != nil {
		return err
	}
	offices, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil || len(offices) == 0 {
		return err
	}
	return m.tellThose(ctx, tx, k, decidesHeld, offices, waiting)
}
