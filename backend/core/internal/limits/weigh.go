package limits

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// want is what somebody would like to take out.
type want struct {
	client, account uuid.UUID // no client for a trial
	home, office    uuid.UUID // where the client belongs, and where it is paid out
	company         bool
	level           int
	currency        string
	cash            bool
	channel         coreapi.PayChannel
	amount          decimal.Decimal
	taken           decimal.Decimal // of a trial: today already, in the same way
}

// line is one limit that counts for it.
type line struct {
	by        coreapi.LimitBy
	span      coreapi.LimitSpan
	id        *uuid.UUID
	name      string
	temporary bool
	set, used decimal.Decimal
}

func (l line) left() decimal.Decimal {
	if l.span == coreapi.SpanEach {
		return l.set
	}
	return decimal.Max(l.set.Sub(l.used), decimal.Zero)
}

// passed says whether an exception lets a client pass this limit.
func (l line) passed() bool {
	return l.by != coreapi.ByNational && l.by != coreapi.BySpecial && l.span != coreapi.SpanOfficeDay
}

// weighed is everything that limits one payment.
type weighed struct {
	money    moneys
	today    day.Date
	lines    []line
	special  *special
	national *national
	once     *once
	// Cash of the client, without this payment.
	cashDay, cashMonth decimal.Decimal
}

func least(lines []line, counts func(line) bool) (most *decimal.Decimal, by *line) {
	for n := range lines {
		if l := &lines[n]; counts(*l) {
			// Of two that leave the same, the lower one is named.
			if left := l.left(); most == nil || left.LessThan(*most) || left.Equal(*most) && l.set.LessThan(by.set) {
				most, by = &left, l
			}
		}
	}
	return most, by
}

// most is the largest amount that can go out now, nothing when there is no
// limit. Used says that this needs the exception.
func (w weighed) most() (most *decimal.Decimal, by *line, usesOnce bool) {
	most, by = least(w.lines, func(line) bool { return true })
	if w.once == nil || most == nil {
		return most, by, false
	}
	// With the exception, only what it cannot pass counts.
	more, other := least(w.lines, func(l line) bool { return !l.passed() })
	if more == nil || w.once.amount.LessThan(*more) {
		more, other = &w.once.amount, by
	}
	if more.GreaterThan(*most) {
		return more, other, true
	}
	return most, by, false
}

func sum(list []accounts.Taken, counts func(accounts.Taken) bool) (all decimal.Decimal) {
	for _, t := range list {
		if counts(t) {
			all = all.Add(t.Amount)
		}
	}
	return all
}

var spanWords = map[coreapi.LimitSpan]string{coreapi.SpanEach: "one withdrawal", coreapi.SpanClientDay: "one client in a day", coreapi.SpanClientMonth: "one client in a month", coreapi.SpanOfficeDay: "whole branch in a day"}

func monthOf(d day.Date) day.Date {
	_, _, n := d.Parts()
	return d.Add(1 - n)
}

const (
	clientLock = 7310060
	officeLock = 7310061
)

// lock keeps every other payment of a client, or of a branch, waiting until
// this one is over. So two at the same moment cannot pass a limit together.
func lock(ctx context.Context, q database.Querier, kind int, id uuid.UUID) error {
	_, err := q.Exec(ctx, `SELECT pg_advisory_xact_lock($1::integer, hashtext($2::text))`, kind, id.String())
	return err
}

// weigh collects all limits for a payment, with what was taken out already.
// With hold, other payments wait.
func (m *Module) weigh(ctx context.Context, q database.Querier, w want, hold bool) (out weighed, err error) {
	if out.money, err = moneyIn(ctx, q, w.currency); err != nil {
		return out, err
	}
	if out.today, err = organisation.BusinessDate(ctx, q); err != nil {
		return out, err
	}
	home, err := around(ctx, q, w.home)
	if err != nil {
		return out, err
	}
	paid := home
	if w.office != w.home {
		if paid, err = around(ctx, q, w.office); err != nil {
			return out, err
		}
	}
	counting, err := m.counting(ctx, q, w, home, paid)
	if err != nil {
		return out, err
	}
	if w.cash {
		if out.national, err = nationalOn(ctx, q, w.currency, out.today); err != nil {
			return out, err
		}
	}
	var taken []accounts.Taken
	if w.client != uuid.Nil {
		if hold {
			if err := lock(ctx, q, clientLock, w.client); err != nil {
				return out, err
			}
		}
		if out.once, err = onceOf(ctx, q, w.client, w.currency, out.today); err != nil {
			return out, err
		}
		if w.cash {
			if out.special, err = specialOf(ctx, q, w, out.today); err != nil {
				return out, err
			}
		}
		if taken, err = accounts.TakenBy(ctx, q, w.client, w.currency, monthOf(out.today)); err != nil {
			return out, err
		}
	} else if w.taken.IsPositive() {
		taken = []accounts.Taken{{Day: out.today, Channel: w.channel, Cash: w.cash, Office: w.office, Home: w.home, Amount: w.taken}}
	}
	out.cashMonth = sum(taken, func(t accounts.Taken) bool { return t.Cash })
	out.cashDay = sum(taken, func(t accounts.Taken) bool { return t.Cash && t.Day == out.today })

	add := func(l line, amount *decimal.Decimal, span coreapi.LimitSpan, used decimal.Decimal) {
		if amount != nil {
			l.span, l.set, l.used, l.name = span, *amount, used, l.name+", "+spanWords[span]
			out.lines = append(out.lines, l)
		}
	}
	// A permit takes the place of the usual limits, but not of those that
	// somebody set for a time or for the cash of a whole branch.
	if s := out.special; s != nil {
		l := line{by: coreapi.BySpecial, id: &s.id, name: "Special limit until " + s.lastOn.Words()}
		add(l, &s.day, coreapi.SpanClientDay, out.cashDay)
		add(l, &s.month, coreapi.SpanClientMonth, out.cashMonth)
	} else if n := out.national; n != nil {
		l := line{by: coreapi.ByNational, id: &n.id, name: "National Bank"}
		dayMost, monthMost := n.most(w.company)
		add(l, &dayMost, coreapi.SpanClientDay, out.cashDay)
		add(l, &monthMost, coreapi.SpanClientMonth, out.cashMonth)
	}
	// Cash that went out with the permit does not count against transfers.
	permit := false
	if !w.cash && w.client != uuid.Nil {
		asCash := w
		asCash.cash = true
		s, err := specialOf(ctx, q, asCash, out.today)
		if err != nil {
			return out, err
		}
		permit = s != nil
	}
	if out.special == nil {
		if name, most, err := levelDay(ctx, q, w); err != nil {
			return out, err
		} else if most != nil {
			add(line{by: coreapi.ByClientLevel, name: "Client level " + name}, most, coreapi.SpanClientDay, sum(taken, func(t accounts.Taken) bool { return t.Day == out.today && !(permit && t.Cash) }))
		}
	}
	if hold {
		var busy []uuid.UUID
		for _, o := range counting {
			if o.officeDay != nil {
				busy = append(busy, o.whole(w))
			}
		}
		// Always in the same order, so that two payments never wait for each other.
		slices.SortFunc(busy, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
		for _, id := range slices.Compact(busy) {
			if err := lock(ctx, q, officeLock, id); err != nil {
				return out, err
			}
		}
	}
	for _, o := range counting {
		counts := func(t accounts.Taken) bool {
			return t.Day == out.today && (t.Cash || o.transfers) && (o.channels == nil || slices.Contains(o.channels, string(t.Channel))) && (o.kind == coreapi.LimitClientsOf || t.Office == w.office)
		}
		l := line{by: coreapi.LimitBy(o.kind), id: &o.id, temporary: o.temporary, name: "Clients of " + o.nearest}
		if o.kind == coreapi.LimitCashAt {
			l.name = "Cash at " + o.nearest
		}
		if out.special == nil || o.temporary {
			add(l, o.each, coreapi.SpanEach, decimal.Zero)
			add(l, o.clientDay, coreapi.SpanClientDay, sum(taken, func(t accounts.Taken) bool { return counts(t) && !(permit && t.Cash) }))
		}
		if o.officeDay == nil {
			continue
		}
		read := accounts.TakenFrom
		if o.kind == coreapi.LimitCashAt {
			read = accounts.TakenAt
		}
		all, err := read(ctx, q, o.whole(w), w.currency, out.today)
		if err != nil {
			return out, err
		}
		add(l, o.officeDay, coreapi.SpanOfficeDay, sum(all, counts))
	}
	return out, nil
}

// levelDay is the most that the level of a client lets out in a day.
func levelDay(ctx context.Context, q database.Querier, w want) (name string, most *decimal.Decimal, err error) {
	if w.level == 0 {
		return "", nil, nil
	}
	rules, err := clients.Rules(ctx, q)
	if err != nil || w.level > len(rules.Levels) || rules.Levels[w.level-1].MostADay == nil {
		return "", nil, err
	}
	currency, err := base(ctx, q)
	if err != nil || currency != w.currency {
		return "", nil, err
	}
	d, err := decimal.NewFromString(*rules.Levels[w.level-1].MostADay)
	return rules.Levels[w.level-1].Name, &d, err
}

// Stop is why a payment was refused. It travels as an error and is written
// down once the payment is undone.
type Stop struct {
	httpapi.Problem
	want     want
	by       coreapi.LimitBy
	id       *uuid.UUID
	name     string
	possible *decimal.Decimal
}

func (s Stop) Unwrap() error { return s.Problem }

// check is asked before every payment of a client.
func (m *Module) check(ctx context.Context, tx pgx.Tx, c change.Record, p accounts.Payment) (accounts.After, error) {
	if !p.Amount.IsNegative() || !slices.Contains([]coreapi.MovementKind{coreapi.MoveWithdrawal, coreapi.MoveTransfer, coreapi.MoveShares}, p.Kind) {
		return nil, nil // money that comes in is never stopped
	}
	who, err := clients.Holders(ctx, tx, []uuid.UUID{p.Client})
	if err != nil {
		return nil, err
	}
	h := who[p.Client]
	w := want{client: p.Client, account: p.Account, home: p.Home, office: p.Office, company: h.Kind != coreapi.ClientPersonKind, level: h.Level, currency: p.Currency, cash: p.Cash, channel: p.Channel, amount: p.Amount.Neg()}
	blocks, err := blocksOf(ctx, tx, w.home, p.Client, h, p.Product)
	if err != nil {
		return nil, err
	}
	for _, b := range blocks {
		if b.level != coreapi.BlockServices {
			until, err := when(ctx, tx, b.ends)
			if err != nil {
				return nil, err
			}
			return nil, Stop{Problem: problem("client_blocked", "this client cannot take out money until "+until+"; repayments and money that comes in stay open"), want: w, by: coreapi.ByBlock, id: &b.id, name: "Block of " + b.nearest, possible: &decimal.Zero}
		}
	}
	if p.Kind == coreapi.MoveShares || p.Kind == coreapi.MoveTransfer && p.To == p.Client {
		return nil, nil // it stays with the client
	}
	all, err := m.weigh(ctx, tx, w, true)
	if err != nil {
		return nil, err
	}
	most, by, usesOnce := all.most()
	if most != nil && w.amount.GreaterThan(*most) {
		s := Stop{want: w, possible: most, by: by.by, id: by.id, name: by.name}
		s.Problem = problem("above_limit", fmt.Sprintf("%s is above a limit. %s: up to %s is possible now", all.money.full(w.amount), s.name, all.money.full(*most)))
		return nil, s
	}
	return func(ctx context.Context, tx pgx.Tx, entry uuid.UUID) error {
		// The exception is used up only when the payment needed it.
		if usual, _ := least(all.lines, func(line) bool { return true }); usesOnce && w.amount.GreaterThan(*usual) {
			if _, err := tx.Exec(ctx, `UPDATE limits.exception SET used_at = clock_timestamp(), entry_id = $2 WHERE id = $1 AND used_at IS NULL`, all.once.id, entry); err != nil {
				return err
			}
		}
		if all.national == nil || all.special == nil {
			return nil
		}
		dayMost, monthMost := all.national.most(w.company)
		today, month := all.cashDay.Add(w.amount), all.cashMonth.Add(w.amount)
		if today.LessThanOrEqual(dayMost) && month.LessThanOrEqual(monthMost) {
			return nil
		}
		_, err := tx.Exec(ctx, `INSERT INTO limits.above (entry_id, client_id, special_id, national_id, day_total, month_total) VALUES ($1, $2, $3, $4, $5, $6)`, entry, w.client, all.special.id, all.national.id, today, month)
		return err
	}, nil
}

// clockOf writes moments in the time of the institution.
func clockOf(ctx context.Context, q database.Querier) (func(time.Time) string, error) {
	_, _, zone, err := organisation.Languages(ctx, q)
	if err != nil {
		return nil, err
	}
	place, err := time.LoadLocation(zone)
	return func(at time.Time) string { return at.In(place).Format("2 Jan 2006, 15:04") }, err
}

func when(ctx context.Context, q database.Querier, at time.Time) (string, error) {
	write, err := clockOf(ctx, q)
	if err != nil {
		return "", err
	}
	return write(at), nil
}

// today gives the business date, and a key that is older than everything
// written since midnight.
func today(ctx context.Context, q database.Querier) (date day.Date, first uuid.UUID, err error) {
	if date, err = organisation.BusinessDate(ctx, q); err != nil {
		return date, first, err
	}
	_, _, zone, err := organisation.Languages(ctx, q)
	if err != nil {
		return date, first, err
	}
	place, err := time.LoadLocation(zone)
	if err != nil {
		return date, first, err
	}
	y, m, d := time.Now().In(place).Date()
	return date, keyAt(time.Date(y, m, d, 0, 0, 0, 0, place)), nil
}

// keyAt is the smallest key of a moment. Keys hold the time they were made.
func keyAt(at time.Time) (id uuid.UUID) {
	ms := max(at.UnixMilli(), 0)
	for n := range 6 {
		id[n] = byte(ms >> (40 - 8*n))
	}
	return id
}

// Keep writes down a payment that was stopped, once it is undone. Other
// errors it leaves alone and says no.
func Keep(ctx context.Context, q database.Querier, why error, user *uuid.UUID) (bool, error) {
	var s Stop
	if !errors.As(why, &s) {
		return false, nil
	}
	w := s.want
	_, err := q.Exec(ctx, `INSERT INTO limits.stopped (client_id, account_id, home_id, office_id, channel, cash, currency, amount, possible, by_what, by_id, name, user_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		w.client, w.account, w.home, w.office, w.channel, w.cash, w.currency, w.amount, s.possible, s.by, s.id, s.name, user)
	return true, err
}

// Opens refuses a new account or loan for a client who is blocked.
func (m *Module) Opens(ctx context.Context, q database.Querier, client uuid.UUID, product uuid.UUID) error {
	who, err := clients.Holders(ctx, q, []uuid.UUID{client})
	if err != nil {
		return err
	}
	h, there := who[client]
	if !there {
		return nil // the form says it better
	}
	blocks, err := blocksOf(ctx, q, h.Office, client, h, product)
	if err != nil || len(blocks) == 0 {
		return err
	}
	until, err := when(ctx, q, blocks[0].ends)
	if err != nil {
		return err
	}
	return problem("no_new_services", "this client gets no new accounts and loans until "+until)
}

// Of tells what a client can take out now, and what limits it.
func (m *Module) Of(ctx context.Context, q database.Querier, id uuid.UUID, p coreapi.GetClientLimitsParams) (out coreapi.LimitAnswer, err error) {
	who, err := clients.Holders(ctx, q, []uuid.UUID{id})
	if err != nil {
		return out, err
	}
	h, there := who[id]
	if !there {
		return out, record.NotFound
	}
	if err := reach.Check(ctx, h.Office); err != nil {
		return out, err
	}
	w := want{client: id, home: h.Office, office: h.Office, company: h.Kind != coreapi.ClientPersonKind, level: h.Level, cash: p.Cash, channel: coreapi.ChannelTeller}
	if w.currency, err = base(ctx, q); err != nil {
		return out, err
	}
	product := uuid.Nil
	if p.Account != nil {
		found, err := accounts.Briefs(ctx, q, []uuid.UUID{*p.Account})
		if err != nil {
			return out, err
		}
		if b, there := found[*p.Account]; there && b.Client == id {
			w.account, w.currency, product = b.ID, b.Currency, b.ProductID
		} else {
			return out, httpapi.Wrong("account", "not_found", "choose an account of this client")
		}
	}
	if p.Office != nil {
		w.office = *p.Office
	}
	if p.Amount != nil {
		if w.amount, err = decimal.NewFromString(*p.Amount); err != nil {
			return out, err
		}
	}
	all, err := m.weigh(ctx, q, w, false)
	if err != nil {
		return out, err
	}
	blocks, err := blocksOf(ctx, q, w.home, id, h, product)
	if err != nil {
		return out, err
	}
	out = all.answer(w)
	for _, b := range blocks {
		text, err := m.reads(ctx, q, b, "")
		if err != nil {
			return out, err
		}
		x := coreapi.LimitBlocked{Id: b.id, Level: b.level, Until: b.ends, Text: text, Reason: b.reason, Money: b.level == coreapi.BlockServices, Access: b.level != coreapi.BlockAccess}
		out.Blocks = append(out.Blocks, x)
		if !x.Money {
			zero := all.money.text(decimal.Zero)
			out.Possible, out.Fits, out.Most, out.By = false, false, &zero, &b.nearest
		}
	}
	if all.special != nil {
		shown, err := m.showSpecials(ctx, q, []special{*all.special})
		if err != nil {
			return out, err
		}
		out.Special = &shown[0]
	}
	return out, nil
}

func (w weighed) answer(x want) coreapi.LimitAnswer {
	out := coreapi.LimitAnswer{Currency: x.currency, Possible: true, Fits: true, Lines: []coreapi.LimitLine{}, Blocks: []coreapi.LimitBlocked{}}
	for _, l := range w.lines {
		s := coreapi.LimitLine{By: l.by, Span: l.span, Id: l.id, Name: l.name, Set: w.money.text(l.set), Used: w.money.text(l.used), Left: w.money.text(l.left())}
		if l.temporary {
			s.Temporary = &l.temporary
		}
		out.Lines = append(out.Lines, s)
	}
	if most, by, _ := w.most(); most != nil {
		out.Most, out.By, out.Possible, out.Fits = w.money.maybe(most), &by.name, most.IsPositive(), x.amount.LessThanOrEqual(*most)
	}
	if w.once != nil {
		out.Exception = w.money.maybe(&w.once.amount)
	}
	return out
}

// Try answers without a client, for the form that tries an amount.
func (m *Module) Try(ctx context.Context, q database.Querier, in coreapi.LimitTrial) (out coreapi.LimitAnswer, err error) {
	w := want{home: in.HomeId, office: in.HomeId, company: in.Kind == coreapi.TrialCompany, level: value(in.ClientLevel), currency: in.Currency, cash: in.Cash, channel: in.Channel}
	if in.OfficeId != nil {
		w.office = *in.OfficeId
	}
	if w.amount, err = decimal.NewFromString(in.Amount); err != nil {
		return out, err
	}
	if w.taken, err = decimal.NewFromString(in.Taken); err != nil {
		return out, err
	}
	all, err := m.weigh(ctx, q, w, false)
	if err != nil {
		return out, err
	}
	return all.answer(w), nil
}
