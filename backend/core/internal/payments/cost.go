package payments

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
)

// cost is what a payment costs. The client loses the total, the receiver gets
// what arrives, and the partner takes its part of the fee.
type cost struct {
	currency                           money.Currency
	amount, arrives, fee, tax, partner decimal.Decimal
}

func (c cost) total() decimal.Decimal { return c.arrives.Add(c.fee).Add(c.tax) }

// clears is what the partner takes from us.
func (c cost) clears() decimal.Decimal { return c.arrives.Add(c.partner) }

func (c cost) text(d decimal.Decimal) string { return d.StringFixed(int32(c.currency.Decimals())) }

func (c cost) shown() coreapi.PartnerCost {
	return coreapi.PartnerCost{Currency: c.currency.Code(), Amount: c.text(c.amount), Fee: c.text(c.fee), Tax: c.text(c.tax), Total: c.text(c.total()), Arrives: c.text(c.arrives)}
}

// step finds the fee for an amount. The last one counts for all above.
func step(f coreapi.PartnerFees, amount decimal.Decimal) (client, partner decimal.Decimal, err error) {
	for n, s := range f.Steps {
		until, err := money.ParseDecimal(s.Until)
		if err != nil {
			return client, partner, err
		}
		if n < len(f.Steps)-1 && amount.GreaterThan(until) {
			continue
		}
		if client, err = money.ParseDecimal(s.Client); err == nil {
			partner, err = money.ParseDecimal(s.Partner)
		}
		return client, partner, err
	}
	return client, partner, nil
}

func costOf(f coreapi.PartnerFees, currency money.Currency, amount decimal.Decimal) (c cost, err error) {
	c = cost{currency: currency, amount: amount, arrives: amount}
	if c.fee, c.partner, err = step(f, amount); err != nil {
		return c, err
	}
	percent, err := money.ParseDecimal(f.TaxPercent)
	if err != nil {
		return c, err
	}
	places := int32(currency.Decimals())
	c.tax = decimal.Max(c.fee.Sub(c.partner), decimal.Zero).Mul(percent).Shift(-2).Round(places)
	all := c.fee.Add(c.tax)
	switch f.Payer {
	case coreapi.PayerReceiver:
		c.arrives = amount.Sub(all)
	case coreapi.PayerShared:
		c.arrives = amount.Sub(all.Shift(0).Div(decimal.NewFromInt(2)).Round(places))
	}
	if !c.arrives.IsPositive() {
		return c, httpapi.Wrong("amount", "fee_too_high", "nothing would arrive after the fee")
	}
	return c, nil
}

// ask is what a client wants to send.
type ask struct {
	client   uuid.UUID
	service  coreapi.PartnerServiceName
	bank     coreapi.Bank
	channel  coreapi.PayChannel
	currency money.Currency
	amount   decimal.Decimal
	today    day.Date
	clock    string // now, as 08:00
}

func (a *ask) setClock(ctx context.Context, q database.Querier) error {
	_, zone, err := access.Clock(ctx, q)
	if err != nil {
		return err
	}
	at, err := time.LoadLocation(zone)
	if err == nil {
		a.clock = time.Now().In(at).Format("15:04")
	}
	return err
}

// inHours says whether a time of the day lies in the hours of a partner. A form
// cannot say midnight, so 23:59 means until the end of the day.
func inHours(clock, from, until string) bool {
	return clock >= from && (clock < until || until == "23:59")
}

// option is a partner that can take the payment.
type option struct {
	way  partners.Way
	cost cost
	back bool // money that came in goes back, which no limit of a day stops
}

// fits says whether a partner can take the payment now, before any money of
// the client moves.
func (a ask) fits(ctx context.Context, q database.Querier, id uuid.UUID) (o option, err error) {
	if o.way, err = partners.Of(ctx, q, id, 0); err != nil {
		return o, err
	}
	name := o.way.Partner.Name
	if err := o.way.Open(a.service, a.today); err != nil {
		return o, err
	}
	s, l := partners.Service(o.way.Settings, a.service), o.way.Settings.Limits
	switch {
	case s == nil || !slices.Contains(s.Channels, a.channel):
		return o, problem("partner_service_off", name+" cannot be used for this here")
	case o.way.Settings.Money.Currency != a.currency.Code():
		return o, problem("partner_currency", name+" takes no payments in "+a.currency.Code())
	case !inHours(a.clock, l.From, l.Until):
		return o, problem("partner_hours", "payments through "+name+" go from "+l.From+" to "+l.Until)
	}
	least, err := money.ParseDecimal(l.Least)
	if err != nil {
		return o, err
	}
	most, err := money.ParseDecimal(l.Most)
	if err != nil {
		return o, err
	}
	if a.amount.LessThan(least) || a.amount.GreaterThan(most) {
		return o, httpapi.Wrong("amount", "partner_amount", "a payment there has from "+l.Least+" to "+l.Most+" "+a.currency.Code())
	}
	fees := o.way.Settings.Fees
	if a.service == coreapi.ServiceBill { // a bill arrives whole, or it stays open
		fees.Payer = coreapi.PayerSender
	}
	if o.cost, err = costOf(fees, a.currency, a.amount); err != nil {
		return o, err
	}
	return o, a.room(ctx, q, o)
}

// room checks the limits of the day and the money that lies with the partner.
func (a ask) room(ctx context.Context, q database.Querier, o option) error {
	l, id := o.way.Settings.Limits, o.way.Partner.Id
	most, err := money.ParseDecimal(l.ClientDay)
	if err != nil {
		return err
	}
	var sent, all decimal.Decimal
	if err := q.QueryRow(ctx, `SELECT (SELECT coalesce(sum(amount), 0) FROM payments.payment WHERE client_id = $1 AND business_date = $2 AND partner_id = $3 AND currency = $4 AND state <> 'failed')::numeric,
		(SELECT coalesce(sum(amount), 0) FROM payments.day WHERE partner_id = $3 AND business_date = $2 AND currency = $4)::numeric`, a.client, a.today, id, a.currency.Code()).Scan(&sent, &all); err != nil {
		return err
	}
	if sent.Add(a.amount).GreaterThan(most) {
		return httpapi.Wrong("amount", "partner_client_day", "this client can send "+o.cost.text(decimal.Max(most.Sub(sent), decimal.Zero))+" more today")
	}
	if most, err = money.ParseDecimal(l.PartnerDay); err != nil {
		return err
	}
	if all.Add(a.amount).GreaterThan(most) {
		return problem("partner_day_full", "no more payments go through "+o.way.Partner.Name+" today")
	}
	return potOf(o.way).room(ctx, q, o)
}

// choose gives the first partner that can take the payment. inTurn makes other
// payments through the same partner wait, so that two cannot use the same money.
func (a ask) choose(ctx context.Context, q database.Querier, inTurn func(partners.Way) error, not ...uuid.UUID) (option, error) {
	list, err := partners.Route(ctx, q, a.service, a.bank, a.amount)
	if err != nil {
		return option{}, err
	}
	var first error
	for _, id := range list {
		if slices.Contains(not, id) {
			continue
		}
		if inTurn != nil {
			w, err := partners.Of(ctx, q, id, 0)
			if err == nil {
				err = inTurn(w)
			}
			if err != nil && !isProblem(err) {
				return option{}, err
			}
		}
		o, err := a.fits(ctx, q, id)
		if err == nil {
			return o, nil
		}
		if !isProblem(err) {
			return option{}, err
		}
		if first == nil {
			first = err
		}
	}
	if first == nil {
		first = problem("no_partner", "no partner can take this payment")
	}
	return option{}, first
}

func currencyOf(ctx context.Context, q database.Querier, code, text string) (c money.Currency, d decimal.Decimal, err error) {
	if c, err = organisation.Currency(ctx, q, code); err != nil {
		return c, d, err
	}
	a, err := money.Parse(text, c)
	if err != nil {
		return c, d, httpapi.Wrong("amount", "too_many_decimals", "this is no amount in "+code)
	}
	if !a.IsPositive() {
		return c, d, httpapi.Wrong("amount", "field_wrong", "this must be more than zero")
	}
	return c, a.Decimal(), nil
}
