package payments

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
)

// orderKey begins the key under which an order is paid once.
const orderKey = "order "

var (
	orderNumber = regexp.MustCompile(`^[A-Za-z0-9._-]{1,40}$`)
	errOrder    = httpapi.Wrong("number", "order_unknown", "the company sent no such order; begin again there")
	errOver     = problem("order_over", "this order is too old; begin again there")
)

type order struct {
	amount  decimal.Decimal
	text    string
	person  *uuid.UUID
	ends    time.Time
	minutes int
}

func orderOf(ctx context.Context, q database.Querier, partner uuid.UUID, number string) (o order, there bool, err error) {
	err = q.QueryRow(ctx, `SELECT amount::numeric, text, person, ends_at, minutes FROM payments.company_order WHERE partner_id = $1 AND number = $2`, partner, number).Scan(&o.amount, &o.text, &o.person, &o.ends, &o.minutes)
	if errors.Is(err, pgx.ErrNoRows) {
		return o, false, nil
	}
	return o, err == nil, err
}

// fromOrder takes what the company sent. The page in the phone of the client
// says only the number, so it cannot change the amount.
func fromOrder(ctx context.Context, q database.Querier, w partners.Way, number string) (b bill, err error) {
	o, there, err := orderOf(ctx, q, w.Partner.Id, number)
	switch {
	case err != nil:
		return b, err
	case !there:
		return b, errOrder
	case !o.ends.After(time.Now()):
		return b, errOver
	}
	return bill{key: orderKey + number, reference: &number, period: &o.text, amount: o.amount}, nil
}

// OrderFor says who alone may pay an order, if the company said it.
func OrderFor(ctx context.Context, q database.Querier, partner uuid.UUID, number string) (*uuid.UUID, error) {
	o, there, err := orderOf(ctx, q, partner, number)
	if err == nil && !there {
		err = errOrder
	}
	return o.person, err
}

// TakesOrders says whether a partner is paid only through its mini app.
func TakesOrders(ctx context.Context, q database.Querier, partner uuid.UUID) (bool, error) {
	w, err := partners.Of(ctx, q, partner, 0)
	return err == nil && w.Settings.Bills != nil && w.Settings.Bills.Arrives == coreapi.BillsOrder, err
}

func (m *Module) ordersOf(ctx context.Context, q database.Querier, code string, test bool) (w partners.Way, err error) {
	service := coreapi.ServiceBill
	if test {
		service = ""
	}
	if w, err = asks(ctx, q, code, test, coreapi.MayOrder, service); err == nil && (w.Settings.Bills == nil || w.Settings.Bills.Arrives != coreapi.BillsOrder) {
		err = noService
	}
	return w, err
}

// MiniAppsOf finds the partner behind a question about a mini app.
func (m *Module) MiniAppsOf(ctx context.Context, q database.Querier, code string, test bool) (uuid.UUID, error) {
	w, err := m.ordersOf(ctx, q, code, test)
	return w.Partner.Id, err
}

// Order takes an order of a company. The same order again changes nothing and
// says what became of it.
func (m *Module) Order(ctx context.Context, i *program.Institution, keys *personal.Keys, code string, in inside.PartnerOrder) (out inside.PartnerOrderState, err error) {
	if record.Texts(map[string]*string{"text": &in.Text}) != nil || len([]rune(in.Text)) > 100 || !orderNumber.MatchString(in.Number) {
		return out, no(http.StatusUnprocessableEntity, "not_complete", "the number or the text of the order is missing, too long or has other signs")
	}
	if in.Minutes == 0 {
		in.Minutes = 60
	}
	if in.Minutes < 5 || in.Minutes > 7*24*60 {
		return out, no(http.StatusUnprocessableEntity, "not_complete", "an order can be paid from 5 minutes to 7 days")
	}
	w, err := m.ordersOf(ctx, i.Pool, code, in.Test)
	if err != nil {
		return out, err
	}
	if in.Currency != w.Settings.Money.Currency {
		return out, no(http.StatusUnprocessableEntity, "currency_wrong", "orders are in "+w.Settings.Money.Currency)
	}
	_, amount, err := currencyOf(ctx, i.Pool, in.Currency, in.Amount)
	if isProblem(err) {
		return out, no(http.StatusUnprocessableEntity, "amount_wrong", "this is no amount in this currency")
	}
	if err != nil {
		return out, err
	}
	if in.Test {
		return inside.PartnerOrderState{Number: in.Number, State: "open", Returned: "0"}, nil
	}
	if _, err := i.Pool.Exec(ctx, `INSERT INTO payments.company_order (partner_id, number, amount, text, person, ends_at, minutes) VALUES ($1, $2, $3, $4, $5, now() + make_interval(mins => $6), $6) ON CONFLICT DO NOTHING`,
		w.Partner.Id, in.Number, amount, in.Text, in.Person, in.Minutes); err != nil {
		return out, err
	}
	o, _, err := orderOf(ctx, i.Pool, w.Partner.Id, in.Number)
	if err != nil {
		return out, err
	}
	if !o.amount.Equal(amount) || o.text != in.Text || o.minutes != in.Minutes || value(o.person) != value(in.Person) {
		return out, no(http.StatusConflict, "reference_used", "another order had this number")
	}
	return stateOf(ctx, i.Pool, keys, w, in.Number, o)
}

// OrderState says what became of an order.
func (m *Module) OrderState(ctx context.Context, i *program.Institution, keys *personal.Keys, code, number string, test bool) (out inside.PartnerOrderState, err error) {
	w, err := m.ordersOf(ctx, i.Pool, code, test)
	if err != nil {
		return out, err
	}
	if test {
		return inside.PartnerOrderState{Number: number, State: "open", Returned: "0"}, nil
	}
	o, there, err := orderOf(ctx, i.Pool, w.Partner.Id, number)
	if err != nil {
		return out, err
	}
	if !there {
		return out, no(http.StatusNotFound, "order_unknown", "you never sent this order")
	}
	return stateOf(ctx, i.Pool, keys, w, number, o)
}

func stateOf(ctx context.Context, q database.Querier, keys *personal.Keys, w partners.Way, number string, o order) (out inside.PartnerOrderState, err error) {
	currency, err := organisation.Currency(ctx, q, w.Settings.Money.Currency)
	if err != nil {
		return out, err
	}
	out = inside.PartnerOrderState{Number: number, State: "open"}
	if !o.ends.After(time.Now()) {
		out.State = "over"
	}
	var state string
	back := decimal.Zero
	// At most one try did not fail, and a later one is never before it.
	err = q.QueryRow(ctx, `SELECT reference, state, returned::numeric FROM payments.payment WHERE number_found = $1 AND partner_id = $2 AND bill_key = $3 ORDER BY id DESC LIMIT 1`,
		keys.SearchValue(billPlace, number), w.Partner.Id, orderKey+number).Scan(&out.Reference, &state, &back)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		err = nil
	case err != nil:
	case state == string(coreapi.PayPaid):
		out.State = "paid"
	case state != string(coreapi.PayFailed):
		out.State = "checking"
	case out.State == "open":
		out.State = "refused"
	}
	out.Returned = back.StringFixed(int32(currency.Decimals()))
	return out, err
}
