package payments

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// pot is the money between us and a partner in one currency: what we loaded
// there, what the partner loaded here, or what is not settled yet.
type pot struct {
	partner  uuid.UUID
	kind     coreapi.PartnerPotKind
	currency string
	balance  decimal.Decimal
	reserved decimal.Decimal // for payments on their way
	level    coreapi.PartnerLevel
}

// potOf is the money that payments out use.
func potOf(w partners.Way) pot { return potFor(w, w.Settings.Money.Out) }

func potFor(w partners.Way, by coreapi.PartnerSettlement) pot {
	p := pot{partner: w.Partner.Id, kind: coreapi.PotOpen, currency: w.Settings.Money.Currency}
	switch by {
	case coreapi.SettleWithPartner:
		p.kind = coreapi.PotWithPartner
	case coreapi.SettleWithUs:
		p.kind = coreapi.PotWithUs
	}
	return p
}

func (p *pot) read(ctx context.Context, q database.Querier, rest string) error {
	err := q.QueryRow(ctx, `SELECT balance::numeric, reserved::numeric, level FROM payments.pot WHERE partner_id = $1 AND kind = $2 AND currency = $3`+rest, p.partner, p.kind, p.currency).Scan(&p.balance, &p.reserved, &p.level)
	if errors.Is(err, pgx.ErrNoRows) {
		p.level, err = coreapi.LevelGood, nil
	}
	return err
}

// hold reads it and makes all others wait who want to use it.
func (p *pot) hold(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `INSERT INTO payments.pot (partner_id, kind, currency) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, p.partner, p.kind, p.currency); err != nil {
		return err
	}
	return p.read(ctx, tx, ` FOR UPDATE`)
}

func (p pot) free() decimal.Decimal {
	if p.kind == coreapi.PotOpen {
		return p.balance.Add(p.reserved)
	}
	return p.balance.Sub(p.reserved)
}

// room says whether one more payment has its money.
func (p pot) room(ctx context.Context, q database.Querier, o option) error {
	if err := p.read(ctx, q, ``); err != nil {
		return err
	}
	m, name := o.way.Settings.Money, o.way.Partner.Name
	switch p.kind {
	case coreapi.PotWithPartner:
		least, err := money.ParseDecimal(value(m.StopAt))
		if err != nil {
			return err
		}
		if p.free().Sub(o.cost.clears()).LessThan(least) {
			return problem("partner_money_low", "not enough money lies with "+name+" for this payment")
		}
	case coreapi.PotOpen:
		most, err := money.ParseDecimal(m.LargestOpen)
		if err != nil {
			return err
		}
		if most.IsPositive() && p.free().Add(o.cost.clears()).GreaterThan(most) {
			return problem("partner_open_full", "too much is not settled with "+name+" yet")
		}
	}
	return nil
}

// levelOf is how far the loaded money has gone down.
func levelOf(m coreapi.PartnerMoney, free decimal.Decimal) (coreapi.PartnerLevel, error) {
	for _, l := range []struct {
		level coreapi.PartnerLevel
		at    *string
	}{{coreapi.LevelStop, m.StopAt}, {coreapi.LevelLoad, m.LoadAt}, {coreapi.LevelWarn, m.WarnAt}} {
		if l.at == nil {
			continue
		}
		at, err := money.ParseDecimal(*l.at)
		if err != nil {
			return "", err
		}
		if free.LessThanOrEqual(at) {
			return l.level, nil
		}
	}
	return coreapi.LevelGood, nil
}

var levels = []coreapi.PartnerLevel{coreapi.LevelGood, coreapi.LevelWarn, coreapi.LevelLoad, coreapi.LevelStop}

var levelTexts = map[coreapi.PartnerLevel]string{coreapi.LevelWarn: "low", coreapi.LevelLoad: "load money now", coreapi.LevelStop: "no more payments"}

// change moves the sums and tells staff when a level is reached.
func (m *Module) change(ctx context.Context, tx pgx.Tx, keys *personal.Keys, w partners.Way, balance, reserved decimal.Decimal) error {
	return m.changePot(ctx, tx, keys, w, potOf(w), balance, reserved)
}

// changeIn is the same for money that comes in, and for what goes back of it.
func (m *Module) changeIn(ctx context.Context, tx pgx.Tx, keys *personal.Keys, w partners.Way, balance, reserved decimal.Decimal) error {
	return m.changePot(ctx, tx, keys, w, potFor(w, w.Settings.Money.In), balance, reserved)
}

func (m *Module) changePot(ctx context.Context, tx pgx.Tx, keys *personal.Keys, w partners.Way, p pot, balance, reserved decimal.Decimal) error {
	if err := p.hold(ctx, tx); err != nil {
		return err
	}
	p.balance, p.reserved = p.balance.Add(balance), p.reserved.Add(reserved)
	before := p.level
	if p.kind == coreapi.PotWithPartner {
		var err error
		if p.level, err = levelOf(w.Settings.Money, p.free()); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE payments.pot SET balance = $4, reserved = $5, level = $6 WHERE partner_id = $1 AND kind = $2 AND currency = $3`, p.partner, p.kind, p.currency, p.balance, p.reserved, p.level); err != nil {
		return err
	}
	if slices.Index(levels, p.level) <= slices.Index(levels, before) {
		return nil
	}
	c, err := organisation.Currency(ctx, tx, p.currency)
	if err != nil {
		return err
	}
	return m.TellStaff(ctx, tx, keys, "payments.load.make", nil, alertMoney, map[string]string{"partner": w.Partner.Name, "amount": p.currency + " " + p.free().StringFixed(int32(c.Decimals())), "level": levelTexts[p.level]})
}

// Money shows what lies with a partner and what was loaded.
func Money(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.PartnerMoneyNow, err error) {
	out.Pots, out.Loads = []coreapi.PartnerPot{}, []coreapi.PartnerLoad{}
	w, err := partners.Newest(ctx, q, id)
	if err != nil && !isProblem(err) || errors.Is(err, record.NotFound) {
		return out, err
	}
	rows, err := q.Query(ctx, `SELECT partner_id, kind, currency, balance::numeric, reserved::numeric, level FROM payments.pot WHERE partner_id = $1 ORDER BY kind, currency`, id)
	if err != nil {
		return out, err
	}
	pots, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (p pot, err error) {
		return p, r.Scan(&p.partner, &p.kind, &p.currency, &p.balance, &p.reserved, &p.level)
	})
	if err != nil {
		return out, err
	}
	if w.Number > 0 {
		now := potOf(w)
		if !slices.ContainsFunc(pots, func(p pot) bool { return p.kind == now.kind && p.currency == now.currency }) {
			if now.level = coreapi.LevelGood; now.kind == coreapi.PotWithPartner {
				now.level = coreapi.LevelStop
			}
			pots = append([]pot{now}, pots...)
		}
	}
	places := map[string]int32{}
	all, err := organisation.Currencies(ctx, q)
	if err != nil {
		return out, err
	}
	for _, c := range all {
		places[c.Code] = int32(c.Decimals)
	}
	for _, p := range pots {
		text := func(d decimal.Decimal) string { return d.StringFixed(places[p.currency]) }
		out.Pots = append(out.Pots, coreapi.PartnerPot{Kind: p.kind, Currency: p.currency, Balance: text(p.balance), Reserved: text(p.reserved), Free: text(p.free()), Level: p.level})
	}
	rows, err = q.Query(ctx, `SELECT id, currency, amount::numeric, reference, note, user_id FROM payments.load WHERE partner_id = $1 ORDER BY id DESC LIMIT 50`, id)
	if err != nil {
		return out, err
	}
	var users []uuid.UUID
	out.Loads, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (l coreapi.PartnerLoad, err error) {
		var user uuid.UUID
		var currency string
		var amount decimal.Decimal
		err = r.Scan(&l.Id, &currency, &amount, &l.Reference, &l.Note, &user)
		l.At, l.Amount = made(l.Id), currency+" "+amount.StringFixed(places[currency])
		users = append(users, user)
		return l, err
	})
	if err != nil {
		return out, err
	}
	names, err := access.Names(ctx, q, users)
	for n := range out.Loads {
		out.Loads[n].By = names[users[n]]
	}
	return out, err
}

// Load writes down that money went from our bank account to the partner.
func (m *Module) Load(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, id uuid.UUID, in coreapi.PartnerLoadInput) error {
	in.Note = orNone(value(in.Note))
	if err := record.Texts(map[string]*string{"reference": &in.Reference, "note": in.Note}); err != nil {
		return err
	}
	w, err := partners.Of(ctx, tx, id, 0)
	if err != nil {
		return err
	}
	if potOf(w).kind != coreapi.PotWithPartner {
		return problem("partner_no_load", "no money is loaded to this partner")
	}
	currency, d, err := currencyOf(ctx, tx, w.Settings.Money.Currency, in.Amount)
	if err != nil {
		return err
	}
	amount, err := money.FromDecimal(d, currency)
	if err != nil {
		return err
	}
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return err
	}
	c.AskedOf(top)
	load, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if err := ledger.Moves(ctx, tx, c, currency.Code(), d); err != nil {
		return err
	}
	b, err := ledger.Post(ctx, tx, c, ledger.Entry{Source: LoadRecord, SourceID: load, Office: top, Reference: in.Reference, Comment: value(in.Note), Lines: []ledger.Line{
		{Office: top, Account: w.Account(coreapi.AccountWithPartner), Debit: amount}, {Office: top, Account: w.Account(coreapi.AccountBank), Credit: amount}}})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO payments.load (id, partner_id, currency, amount, reference, note, entry_id, user_id, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		load, id, currency.Code(), d, in.Reference, in.Note, b.ID, c.Actor.ID, c.ID)
	if database.Constraint(err) == "load_reference" {
		return httpapi.Problem{Status: http.StatusConflict, Code: "load_twice", Message: "this transfer was written down already"}
	}
	if err != nil {
		return err
	}
	if err := m.change(ctx, tx, keys, w, d, decimal.Zero); err != nil {
		return err
	}
	told := map[string]any{"name": w.Partner.Name, "amount": currency.Code() + " " + amount.String(), "reference": in.Reference}
	if in.Note != nil {
		told["note"] = *in.Note
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: LoadRecord, ID: id, Office: top, New: told})
}

// Check compares what is reserved with the payments on their way.
func Check(ctx context.Context, q database.Querier) (list []ledger.Difference, err error) {
	rows, err := q.Query(ctx, `
		SELECT p.partner_id, p.currency, sum(p.reserved)::numeric, coalesce((SELECT sum(x.arrives + x.partner_fee) FROM payments.payment x
			WHERE x.partner_id = p.partner_id AND x.currency = p.currency AND NOT x.settled AND x.state IN ('approved', 'sending', 'unknown')), 0)::numeric
		FROM payments.pot p GROUP BY 1, 2`)
	if err != nil {
		return nil, err
	}
	var id uuid.UUID
	var currency string
	var reserved, onWay decimal.Decimal
	_, err = pgx.ForEachRow(rows, []any{&id, &currency, &reserved, &onWay}, func() error {
		if !reserved.Equal(onWay) {
			list = append(list, ledger.Difference{What: "payments on their way to a partner", About: id.String() + " " + currency, Left: reserved.String(), Right: onWay.String()})
		}
		return nil
	})
	return list, err
}
