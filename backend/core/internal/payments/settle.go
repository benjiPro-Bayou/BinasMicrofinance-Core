package payments

import (
	"context"
	"net/http"
	"time"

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
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// left is what is open with a partner and has the same settings, so it lies on
// the same accounts.
type left struct {
	settings               int
	out                    bool // on the clearing account for money that goes out
	pieces                 int
	sum                    decimal.Decimal
	bills                  decimal.Decimal // of that, without what the partner takes
	what                   coreapi.PartnerSettledWhat
	payments, came, backed []uuid.UUID
}

// open gives what ended up to a moment and is not settled.
func open(ctx context.Context, q database.Querier, partner uuid.UUID, currency string, until time.Time, hold string) (list []left, err error) {
	rows, err := q.Query(ctx, `
		WITH p AS MATERIALIZED (SELECT id, settings_number, service, arrives, arrives + partner_fee AS amount FROM payments.payment WHERE partner_id = $1 AND currency = $2 AND NOT settled AND state = 'paid' AND ended_at <= $3`+hold+`),
			a AS MATERIALIZED (SELECT id, settings_number, amount FROM payments.arrival WHERE partner_id = $1 AND currency = $2 AND NOT settled AND uuid_extract_timestamp(id) <= $3`+hold+`),
			g AS MATERIALIZED (SELECT id, payment_id, amount FROM payments.given_back WHERE partner_id = $1 AND NOT settled AND uuid_extract_timestamp(id) <= $3`+hold+`)
		SELECT CASE service WHEN 'reverse' THEN 'sent_back' ELSE 'paid' END, settings_number, count(*), sum(amount)::numeric, array_agg(id), coalesce(sum(arrives) FILTER (WHERE service = 'bill'), 0)::numeric FROM p GROUP BY 1, 2
		UNION ALL SELECT 'came', settings_number, count(*), sum(amount)::numeric, array_agg(id), 0::numeric FROM a GROUP BY 2
		UNION ALL SELECT 'given_back', x.settings_number, count(*), sum(g.amount)::numeric, array_agg(g.id), coalesce(sum(g.amount) FILTER (WHERE x.service = 'bill'), 0)::numeric FROM g JOIN payments.payment x ON x.id = g.payment_id WHERE x.currency = $2 GROUP BY 2`, partner, currency, until)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (l left, err error) {
		var ids []uuid.UUID
		err = r.Scan(&l.what, &l.settings, &l.pieces, &l.sum, &ids, &l.bills)
		switch l.what {
		case coreapi.SettledCame:
			l.came = ids
		case coreapi.SettledGivenBack:
			l.out, l.backed = true, ids
		case coreapi.SettledSentBack:
			l.payments = ids
		default:
			l.out, l.payments = true, ids
		}
		return l, err
	})
}

// owed is how much of it we pay to the partner.
func (l left) owed() decimal.Decimal {
	if l.what == coreapi.SettledCame || l.what == coreapi.SettledGivenBack {
		return l.sum.Neg()
	}
	return l.sum
}

// commission is what the biller leaves to us for its bills, by the settings with
// which they were paid. What came back costs the biller nothing.
func (l left) commission(w partners.Way, currency money.Currency) (d decimal.Decimal, kept bool, err error) {
	percent, err := money.ParseDecimal(w.Settings.Fees.CommissionPercent)
	d = l.bills.Mul(percent).Shift(-2).Round(int32(currency.Decimals()))
	if l.what == coreapi.SettledGivenBack {
		d = d.Neg()
	}
	return d, w.Settings.Fees.CommissionKept, err
}

func sumOf(list []left) (net decimal.Decimal, pieces int, of map[coreapi.PartnerSettledWhat]coreapi.PartnerSettledLine, sums map[coreapi.PartnerSettledWhat]decimal.Decimal) {
	of, sums = map[coreapi.PartnerSettledWhat]coreapi.PartnerSettledLine{}, map[coreapi.PartnerSettledWhat]decimal.Decimal{}
	for _, l := range list {
		net, pieces = net.Add(l.owed()), pieces+l.pieces
		x := of[l.what]
		x.What, x.Pieces, sums[l.what] = l.what, x.Pieces+l.pieces, sums[l.what].Add(l.sum)
		of[l.what] = x
	}
	return net, pieces, of, sums
}

var settledOrder = []coreapi.PartnerSettledWhat{coreapi.SettledPaid, coreapi.SettledGivenBack, coreapi.SettledCame, coreapi.SettledSentBack}

// Unsettled gives what a settlement would have in it now.
func Unsettled(ctx context.Context, q database.Querier, id uuid.UUID, until *time.Time) (out coreapi.PartnerUnsettled, err error) {
	w, err := partners.Newest(ctx, q, id)
	if err != nil {
		return out, err
	}
	out.Lines, out.Currency = []coreapi.PartnerSettledLine{}, w.Settings.Money.Currency
	out.Fetches = leaves(w.Settings, coreapi.FileOfReport)
	currency, err := organisation.Currency(ctx, q, out.Currency)
	if err != nil {
		return out, err
	}
	// The time of the database, as it is compared with its times.
	if err := q.QueryRow(ctx, `SELECT date_trunc('milliseconds', least(now(), $1::timestamptz))`, until).Scan(&out.Until); err != nil {
		return out, err
	}
	list, err := open(ctx, q, id, out.Currency, out.Until, ``)
	if err != nil {
		return out, err
	}
	net, _, of, sums := sumOf(list)
	var commission, apart decimal.Decimal
	for _, l := range list {
		of, err := partners.Of(ctx, q, id, l.settings)
		if err != nil {
			return out, err
		}
		d, kept, err := l.commission(of, currency)
		if err != nil {
			return out, err
		}
		if kept {
			commission = commission.Add(d)
		} else {
			apart = apart.Add(d)
		}
	}
	net = net.Sub(commission)
	text := func(d decimal.Decimal) string { return d.StringFixed(int32(currency.Decimals())) }
	for _, what := range settledOrder {
		if l, there := of[what]; there {
			l.Amount = text(sums[what])
			out.Lines = append(out.Lines, l)
		}
	}
	out.Commission, out.CommissionApart = text(commission), text(apart)
	out.Net, out.WePay = text(net.Abs()), net.IsPositive()
	out.Differences, err = countDifferences(ctx, q, id)
	return out, err
}

// Settle writes down the transfer at the bank with which everything that was
// open is settled. Money that differs from the sum goes to its own account
// until somebody knows why.
func (m *Module) Settle(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, id uuid.UUID, in coreapi.PartnerSettlementInput) error {
	in.Note = orNone(value(in.Note))
	if err := record.Texts(map[string]*string{"reference": &in.Reference, "note": in.Note}); err != nil {
		return err
	}
	w, err := partners.Of(ctx, tx, id, 0)
	if err != nil {
		return err
	}
	currency, err := organisation.Currency(ctx, tx, w.Settings.Money.Currency)
	if err != nil {
		return err
	}
	read := func(field, text string) (decimal.Decimal, error) {
		a, err := money.Parse(text, currency)
		if err != nil || a.IsNegative() {
			return decimal.Zero, httpapi.Wrong(field, "field_wrong", "this is no amount in "+currency.Code())
		}
		return a.Decimal(), nil
	}
	net, err := read("net", in.Net)
	if err != nil {
		return err
	}
	moved, err := read("moved", in.Moved)
	if err != nil {
		return err
	}
	var later bool
	if err := tx.QueryRow(ctx, `SELECT $1 > now()`, in.Until).Scan(&later); err != nil {
		return err
	}
	if later {
		return httpapi.Wrong("until", "field_wrong", "this moment has not come yet")
	}
	// Payments hold this row after their own, so it comes last here too.
	list, err := open(ctx, tx, id, currency.Code(), in.Until, ` FOR UPDATE`)
	if err != nil {
		return err
	}
	gross, pieces, _, sums := sumOf(list)
	if pieces == 0 {
		return problem("nothing_open", "nothing is open with "+w.Partner.Name)
	}
	if in.WePay {
		net, moved = net.Abs(), moved.Abs()
	} else {
		net, moved = net.Neg(), moved.Neg()
	}
	ways := map[int]partners.Way{}
	var commission decimal.Decimal // that we keep now
	income := map[int]decimal.Decimal{}
	for _, l := range list {
		of, there := ways[l.settings]
		if !there {
			if of, err = partners.Of(ctx, tx, id, l.settings); err != nil {
				return err
			}
			ways[l.settings] = of
		}
		d, kept, err := l.commission(of, currency)
		if err != nil {
			return err
		}
		if kept {
			income[l.settings] = income[l.settings].Add(d)
			commission = commission.Add(d)
		}
	}
	if !gross.Sub(commission).Equal(net) {
		return problem("settlement_changed", "what is open changed since you looked. Look again and send it once more")
	}
	if net.IsZero() && !moved.IsZero() {
		return httpapi.Wrong("moved", "field_wrong", "nothing has to move at the bank")
	}
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return err
	}
	c.AskedOf(top)
	settlement, err := uuid.NewV7()
	if err != nil {
		return err
	}
	// Each clearing account gets empty by what lies there. An older version of
	// the settings may have had another one.
	credits := map[uuid.UUID]decimal.Decimal{}
	var order []uuid.UUID
	put := func(account uuid.UUID, credit decimal.Decimal) error {
		if credit.IsZero() {
			return nil
		}
		if account == uuid.Nil {
			return problem("partner_not_ready", "an account is missing in the settings of "+w.Partner.Name)
		}
		if _, there := credits[account]; !there {
			order = append(order, account)
		}
		credits[account] = credits[account].Add(credit)
		return nil
	}
	for _, l := range list {
		of := ways[l.settings]
		name := coreapi.AccountClearingIn
		if l.out {
			name = coreapi.AccountClearingOut
		}
		if err := put(of.Account(name), l.owed().Neg()); err != nil {
			return err
		}
		for _, x := range []struct {
			table string
			ids   []uuid.UUID
		}{{"payment", l.payments}, {"arrival", l.came}, {"given_back", l.backed}} {
			if len(x.ids) == 0 {
				continue
			}
			if _, err := tx.Exec(ctx, `UPDATE payments.`+x.table+` SET settled = true, settlement_id = $2 WHERE id = ANY($1)`, x.ids, settlement); err != nil {
				return err
			}
		}
	}
	for number, d := range income {
		if err := put(ways[number].Account(coreapi.AccountCommissionIncome), d); err != nil {
			return err
		}
	}
	if err := put(w.Account(coreapi.AccountBank), moved); err != nil {
		return err
	}
	if err := put(w.Account(coreapi.AccountDifferences), net.Sub(moved)); err != nil {
		return err
	}
	var lines []ledger.Line
	var turnover decimal.Decimal
	for _, account := range order {
		side, err := line(top, account, currency, credits[account])
		if err != nil {
			return err
		}
		if credits[account].IsPositive() {
			turnover = turnover.Add(credits[account])
		}
		lines = append(lines, side...)
	}
	if len(lines) == 0 { // the same amount went out and came back on one account
		return problem("nothing_open", "nothing has to be booked for this")
	}
	if err := ledger.Moves(ctx, tx, c, currency.Code(), turnover); err != nil {
		return err
	}
	b, err := ledger.Post(ctx, tx, c, ledger.Entry{Source: SettlementRecord, SourceID: settlement, Office: top, Reference: in.Reference, Comment: value(in.Note), Lines: lines})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO payments.settlement (id, partner_id, currency, until, paid, given_back, came, sent_back, pieces, net, moved, reference, note, entry_id, user_id, business_date, change_id, commission)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)`, settlement, id, currency.Code(), in.Until, sums[coreapi.SettledPaid], sums[coreapi.SettledGivenBack], sums[coreapi.SettledCame], sums[coreapi.SettledSentBack],
		pieces, net, moved, in.Reference, in.Note, b.ID, c.Actor.ID, c.BusinessDate, c.ID, commission)
	if database.Constraint(err) == "settlement_reference" {
		return httpapi.Problem{Status: http.StatusConflict, Code: "settlement_twice", Field: "reference", Message: "this transfer settled something already"}
	}
	if err != nil {
		return err
	}
	pot := pot{partner: id, kind: coreapi.PotOpen, currency: currency.Code()}
	if err := m.changePot(ctx, tx, keys, w, pot, gross.Neg(), decimal.Zero); err != nil {
		return err
	}
	text := func(d decimal.Decimal) string {
		return currency.Code() + " " + d.Abs().StringFixed(int32(currency.Decimals()))
	}
	told := map[string]any{"name": w.Partner.Name, "amount": text(net), "at the bank": text(moved), "we pay": in.WePay, "reference": in.Reference, "payments": pieces}
	if !commission.IsZero() {
		told["commission that we keep"] = currency.Code() + " " + commission.StringFixed(int32(currency.Decimals()))
	}
	if in.Note != nil {
		told["note"] = *in.Note
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: SettlementRecord, ID: id, Office: top, New: told})
}

// Settlements gives those that were made, the newest first.
func Settlements(ctx context.Context, q database.Querier, p coreapi.ListPartnerSettlementsParams) (out coreapi.PartnerSettlementList, err error) {
	_, before, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	if out.Items, err = settlements(ctx, q, `WHERE ($1::uuid IS NULL OR partner_id = $1) AND ($2::uuid IS NULL OR id < $2) ORDER BY id DESC LIMIT $3`, p.Partner, before, limit+1); err != nil {
		return out, err
	}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		out.Next = listing.Cursor{ID: out.Items[limit-1].Id}.Text()
	}
	return out, nil
}

// Settlement gives one.
func Settlement(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.PartnerSettlementMade, err error) {
	list, err := settlements(ctx, q, `WHERE id = $1`, id)
	if err != nil {
		return out, err
	}
	if len(list) == 0 {
		return out, record.NotFound
	}
	return list[0], nil
}

func settlements(ctx context.Context, q database.Querier, rest string, args ...any) ([]coreapi.PartnerSettlementMade, error) {
	places, err := places(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT id, partner_id, currency, until, paid::numeric, given_back::numeric, came::numeric, sent_back::numeric, pieces, net::numeric, moved::numeric, reference, note, entry_id, user_id, business_date, commission::numeric FROM payments.settlement `+rest, args...)
	if err != nil {
		return nil, err
	}
	var who, users []uuid.UUID
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (s coreapi.PartnerSettlementMade, err error) {
		var user uuid.UUID
		var paid, back, came, sent, net, moved, commission decimal.Decimal
		err = r.Scan(&s.Id, &s.Partner.Id, &s.Currency, &s.Until, &paid, &back, &came, &sent, &s.Pieces, &net, &moved, &s.Reference, &s.Note, &s.Entry, &user, &s.Day, &commission)
		text := func(d decimal.Decimal) string { return d.Abs().StringFixed(places[s.Currency]) }
		s.At, s.Paid, s.GivenBack, s.Came, s.SentBack, s.Net, s.Moved = made(s.Id), text(paid), text(back), text(came), text(sent), text(net), text(moved)
		s.Commission = commission.StringFixed(places[s.Currency])
		s.WePay, s.Differs = net.IsPositive(), net.Sub(moved).StringFixed(places[s.Currency])
		who, users = append(who, s.Partner.Id), append(users, user)
		return s, err
	})
	if err != nil {
		return nil, err
	}
	names, err := partners.Names(ctx, q, who)
	if err != nil {
		return nil, err
	}
	by, err := access.Names(ctx, q, users)
	for n := range list {
		list[n].Partner.Name, list[n].By = names[who[n]], by[users[n]]
	}
	return list, err
}
