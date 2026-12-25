package remittances

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

type rule struct {
	most, mostDay, fee, percent decimal.Decimal
	days, version               int
	reason                      string
}

// rules gives them with the currency of the institution, in which money is
// sent. Version 0 means that nobody set them.
func rules(ctx context.Context, q database.Querier) (r rule, currency money.Currency, err error) {
	i, err := organisation.Institution(ctx, q)
	if err != nil {
		return r, currency, err
	}
	if currency, err = organisation.Currency(ctx, q, i.GroupCurrency); err != nil {
		return r, currency, err
	}
	err = q.QueryRow(ctx, `SELECT most::numeric, most_day::numeric, fee::numeric, percent, days, version, reason FROM remittances.rule`).Scan(&r.most, &r.mostDay, &r.fee, &r.percent, &r.days, &r.version, &r.reason)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return r, currency, err
}

func (r rule) feeOf(amount money.Amount) (money.Amount, error) {
	part, err := amount.Times(r.percent).Over(decimal.NewFromInt(100))
	if err != nil {
		return amount, err
	}
	fee, err := part.Round()
	if err != nil {
		return amount, err
	}
	fixed, err := money.FromDecimal(r.fee, amount.Currency())
	if err != nil {
		return amount, err
	}
	return fee.Add(fixed)
}

func amountOf(text string, currency money.Currency) (money.Amount, error) {
	amount, err := money.Parse(text, currency)
	if err != nil {
		return amount, httpapi.Wrong("amount", "amount_wrong", "write an amount above zero with the decimals of the currency")
	}
	return amount, nil
}

// Rules gives them, and what it costs to send the amount if there is one.
func Rules(ctx context.Context, q database.Querier, asked *string) (out coreapi.RemittanceRules, err error) {
	r, currency, err := rules(ctx, q)
	if err != nil {
		return out, err
	}
	text := func(d decimal.Decimal) string { return d.StringFixed(int32(currency.Decimals())) }
	out = coreapi.RemittanceRules{Version: r.version, Currency: currency.Code(), Most: text(r.most), MostDay: text(r.mostDay), Fee: text(r.fee), Percent: r.percent.String(), Days: r.days, Reason: r.reason}
	if asked == nil || r.version == 0 {
		return out, nil
	}
	amount, err := amountOf(*asked, currency)
	if err != nil {
		return out, err
	}
	fee, err := r.feeOf(amount)
	if err != nil {
		return out, err
	}
	total, err := amount.Add(fee)
	if err != nil {
		return out, err
	}
	out.Cost = &struct {
		Fee   string `json:"fee"`
		Total string `json:"total"`
	}{text(fee.Decimal()), text(total.Decimal())}
	return out, nil
}

func SaveRules(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.RemittanceRulesInput) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	_, currency, err := rules(ctx, tx)
	if err != nil {
		return 0, err
	}
	var n [3]decimal.Decimal
	for i, x := range []struct{ field, text string }{{"most", in.Most}, {"most_day", in.MostDay}, {"fee", in.Fee}} {
		if n[i], err = decimal.NewFromString(x.text); err != nil {
			return 0, err // the agreement has checked it
		}
		if !n[i].Equal(n[i].Round(int32(currency.Decimals()))) {
			return 0, httpapi.Wrong(x.field, "too_many_decimals", "this currency has fewer digits after the point")
		}
	}
	percent, err := decimal.NewFromString(in.Percent)
	if err != nil {
		return 0, err
	}
	switch {
	case !n[0].IsPositive():
		return 0, httpapi.Wrong("most", "field_wrong", "this must be more than zero")
	case n[1].LessThan(n[0]):
		return 0, httpapi.Wrong("most_day", "day_below_one", "a day has at least the amount of one remittance")
	}
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: RuleRecord, Office: top}, in.Version, map[string]error{"rule_pkey": record.Changed}, func() (*map[string]any, error) {
		r, _, err := rules(ctx, tx)
		if err != nil || r.version == 0 {
			return nil, err
		}
		amount := func(d decimal.Decimal) string {
			return currency.Code() + " " + d.StringFixed(int32(currency.Decimals()))
		}
		return &map[string]any{"name": "Money sent by name", "most for one": amount(r.most), "most in a day": amount(r.mostDay), "fee": amount(r.fee), "fee in percent": r.percent.String(), "days": r.days, "reason": r.reason}, nil
	}, func() error {
		return record.Write(ctx, tx, in.Version, `INSERT INTO remittances.rule (most, most_day, fee, percent, days, reason, change_id, version) VALUES ($1, $2, $3, $4, $5, $6, $7, $8::integer + 1)`,
			`UPDATE remittances.rule SET most = $1, most_day = $2, fee = $3, percent = $4, days = $5, reason = $6, change_id = $7, version = version + 1 WHERE version = $8`,
			n[0], n[1], n[2], percent, in.Days, in.Reason, c.ID)
	})
}

// Start is what a new institution begins with. Without it nothing is sent.
type Start struct {
	Most    string `json:"most"`
	MostDay string `json:"most_day"`
	Fee     string `json:"fee"`
	Percent string `json:"percent"`
	Days    int    `json:"days"`
}

func Install(ctx context.Context, tx pgx.Tx, c change.Record, s Start) error {
	if s.Days == 0 {
		return nil
	}
	_, err := SaveRules(ctx, tx, c, coreapi.RemittanceRulesInput{Most: s.Most, MostDay: s.MostDay, Fee: s.Fee, Percent: s.Percent, Days: s.Days, Reason: "Sample of the start file"})
	return err
}

// open gives one that waits for its receiver, for whoever changes it.
func open(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int) (row, string, error) {
	x, err := held(ctx, tx, id)
	if err != nil {
		return x, "", err
	}
	if err := x.near(ctx); err != nil {
		return x, "", err
	}
	switch {
	case x.State != coreapi.RemittanceReady:
		return x, "", errEnded
	case x.Version != version:
		return x, "", record.Changed
	}
	names, err := clients.Names(ctx, tx, []uuid.UUID{x.Client})
	return x, names[x.Client], err
}

// Correct changes who gets it, at the branch that took the money. A name that
// head office let go counts only for that name, so another one is held again
// when it has to be looked at.
func Correct(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.RemittanceReceiverInput) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	x, sender, err := open(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	to, err := readReceiver(ctx, tx, k, in.Receiver)
	if err != nil {
		return 0, err
	}
	phone, err := to.sealPhone(k, id)
	if err != nil {
		return 0, err
	}
	hold, released := x.Held, x.released
	if to.name != x.Receiver {
		look, err := looks(ctx, tx, x.Client, to.name)
		if err != nil {
			return 0, err
		}
		hold, released = look, false
	}
	if _, err := tx.Exec(ctx, `UPDATE remittances.remittance SET receiver = $2, phone = $3, paper_found = $4, held = $5, released = $6, version = version + 1 WHERE id = $1`, id, to.name, phone, to.paper, hold, released); err != nil {
		return 0, err
	}
	old := map[string]any{"name": sender, "receiver": x.Receiver, "reference": "•••• " + x.ReferenceEnd, "only with this ID paper": x.paper != nil}
	now := map[string]any{"name": sender, "receiver": to.name, "reference": old["reference"], "only with this ID paper": to.paper != nil, "reason": in.Reason}
	if x.phone != nil {
		was, err := k.Open(ctx, phonePlace, id.String(), x.phone)
		if err != nil {
			return 0, err
		}
		old["phone"] = was.String()
	}
	if !to.phone.IsEmpty() {
		now["phone"] = to.phone.String()
	}
	return x.Version + 1, tell(ctx, tx, c, audit.Line{Record: Record, ID: id, Office: x.Office, Old: old, New: now}, x.Version+1)
}

// Release lets one go after somebody at head office looked at the names.
func Release(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.RemittanceRelease) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	x, sender, err := open(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	if !x.Held {
		return 0, errNotHeld
	}
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return 0, err
	}
	c.AskedOf(top)
	if _, err := tx.Exec(ctx, `UPDATE remittances.remittance SET held = false, released = true, version = version + 1 WHERE id = $1`, id); err != nil {
		return 0, err
	}
	old := map[string]any{"name": sender, "receiver": x.Receiver, "reference": "•••• " + x.ReferenceEnd, "held": true}
	now := map[string]any{"name": sender, "receiver": x.Receiver, "reference": old["reference"], "held": false, "reason": in.Reason}
	return x.Version + 1, tell(ctx, tx, c, audit.Line{Record: Record, ID: id, Office: x.Office, Old: old, New: now}, x.Version+1)
}
