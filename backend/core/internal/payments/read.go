package payments

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// row is a payment as it is written down.
type row struct {
	ID               uuid.UUID
	Version          int
	Reference        string
	State            coreapi.PartnerPaymentState
	Partner          uuid.UUID
	Settings         int
	First            *uuid.UUID
	Service          coreapi.PartnerServiceName
	Bank             uuid.UUID
	Channel          coreapi.PayChannel
	Office, Home     uuid.UUID
	Account, Client  uuid.UUID
	Currency         string
	Amount, Arrives  decimal.Decimal
	Fee, Tax         decimal.Decimal
	PartnerFee       decimal.Decimal
	number           []byte
	NumberEnd        string
	Name             string
	Note             *string
	PartnerReference *string
	Why              *string
	Message          *uuid.UUID
	Asked            int
	Next             *time.Time
	Entry            uuid.UUID
	Moved            *uuid.UUID
	Date             day.Date
	Arrival          *uuid.UUID      // what goes back with it
	OtherBank        *string         // where that came from
	Returned         decimal.Decimal // what the partner gave back of it
	BillKey          *string         // under which the bill is paid once
	BillReference    *string
	BillPeriod       *string
	BillDue          *day.Date
	LateCharge       decimal.Decimal
	Alias            *string // with which the receiver was found
	Visitor          *string // who paid in cash
	phone            []byte
	Receipt          *string
	ToFetch          decimal.Decimal // cash that waits for the visitor
}

// bank is where the money goes.
func (p row) bank(ctx context.Context, q database.Querier) (coreapi.Bank, error) {
	if p.Arrival != nil {
		return coreapi.Bank{Name: p.bankName("")}, nil
	}
	if p.Service == coreapi.ServiceBill {
		names, err := partners.Names(ctx, q, []uuid.UUID{p.Partner})
		return coreapi.Bank{Id: p.Partner, Name: names[p.Partner]}, err
	}
	return partners.Bank(ctx, q, p.Bank)
}

// to is how the account tells of it.
func (p row) to() string {
	if p.Service == coreapi.ServiceBill {
		return "a biller"
	}
	return "another bank"
}

func (p row) bankName(known string) string {
	if p.Arrival == nil {
		return known
	}
	if p.OtherBank != nil {
		return *p.OtherBank
	}
	return "the bank of the sender"
}

func rows(ctx context.Context, q database.Querier, rest string, args ...any) ([]row, error) {
	found, err := q.Query(ctx, `
		SELECT p.id, p.version, p.reference, p.state, p.partner_id, p.settings_number, p.first_partner_id, p.service, coalesce(p.bank_id, '00000000-0000-0000-0000-000000000000'), p.channel, p.office_id, p.home_id, coalesce(p.account_id, '00000000-0000-0000-0000-000000000000'), coalesce(p.client_id, '00000000-0000-0000-0000-000000000000'), p.currency, p.amount::numeric, p.arrives::numeric, p.fee::numeric, p.tax::numeric, p.partner_fee::numeric,
			p.number, p.number_end, p.name, p.note, p.partner_reference, p.why, p.message_id, p.asked, p.next_at, p.entry_id, p.moved_entry, p.business_date, p.arrival_id, p.other_bank, p.returned::numeric, p.bill_key, p.bill_reference, p.bill_period, p.bill_due, p.late_charge::numeric, p.alias, p.visitor, p.visitor_phone, p.receipt, p.to_fetch::numeric
		FROM payments.payment p `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(found, func(r pgx.CollectableRow) (x row, err error) {
		return x, r.Scan(&x.ID, &x.Version, &x.Reference, &x.State, &x.Partner, &x.Settings, &x.First, &x.Service, &x.Bank, &x.Channel, &x.Office, &x.Home, &x.Account, &x.Client, &x.Currency, &x.Amount, &x.Arrives, &x.Fee, &x.Tax, &x.PartnerFee,
			&x.number, &x.NumberEnd, &x.Name, &x.Note, &x.PartnerReference, &x.Why, &x.Message, &x.Asked, &x.Next, &x.Entry, &x.Moved, &x.Date, &x.Arrival, &x.OtherBank, &x.Returned, &x.BillKey, &x.BillReference, &x.BillPeriod, &x.BillDue, &x.LateCharge, &x.Alias, &x.Visitor, &x.phone, &x.Receipt, &x.ToFetch)
	})
}

// held gives one for a change, and keeps others waiting who want to change it.
func held(ctx context.Context, tx pgx.Tx, id uuid.UUID) (row, error) {
	list, err := rows(ctx, tx, `WHERE p.id = $1 FOR UPDATE OF p`, id)
	if err != nil {
		return row{}, err
	}
	if len(list) == 0 {
		return row{}, record.NotFound
	}
	return list[0], nil
}

// near: the branch that asked or the branch of the client is within reach.
func (p row) near(ctx context.Context) error {
	err := reach.Check(ctx, p.Office)
	if err != nil {
		err = reach.Check(ctx, p.Home)
	}
	return err
}

func show(ctx context.Context, q database.Querier, list []row) ([]coreapi.PartnerPayment, error) {
	var about, offices, partner, bank []uuid.UUID
	for _, x := range list {
		about, offices, partner, bank = append(about, x.Account), append(offices, x.Office), append(partner, x.Partner), append(bank, x.Bank)
	}
	from, err := accounts.Parties(ctx, q, about)
	if err != nil {
		return nil, err
	}
	at, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	names, err := partners.Names(ctx, q, append(partner, bank...))
	if err != nil {
		return nil, err
	}
	currencies, err := organisation.Currencies(ctx, q)
	if err != nil {
		return nil, err
	}
	places := map[string]int32{}
	for _, c := range currencies {
		places[c.Code] = int32(c.Decimals)
	}
	out := make([]coreapi.PartnerPayment, len(list))
	for n, x := range list {
		if x.Service == coreapi.ServiceBill {
			x.Bank = x.Partner
		}
		text := func(d decimal.Decimal) string { return d.StringFixed(places[x.Currency]) }
		out[n] = coreapi.PartnerPayment{Id: x.ID, Version: x.Version, Reference: x.Reference, State: x.State, At: made(x.ID), Day: x.Date, Partner: coreapi.Named{Id: x.Partner, Name: names[x.Partner]}, Service: x.Service, Channel: x.Channel,
			Office: coreapi.Named{Id: x.Office, Name: at[x.Office]}, Bank: coreapi.Named{Id: x.Bank, Name: x.bankName(names[x.Bank])}, Number: "••" + x.NumberEnd, Name: &list[n].Name, Note: x.Note,
			Cost:     coreapi.PartnerCost{Currency: x.Currency, Amount: text(x.Amount), Fee: text(x.Fee), Tax: text(x.Tax), Total: text(x.Arrives.Add(x.Fee).Add(x.Tax)), Arrives: text(x.Arrives)},
			Settings: x.Settings, PartnerReference: x.PartnerReference, Why: x.Why, Returned: text(x.Returned), GivenBack: []coreapi.PartnerGivenBack{}, Arrival: x.Arrival, Alias: x.Alias}
		if x.Visitor != nil {
			out[n].Visitor = &coreapi.PayingVisitor{Name: *x.Visitor, Receipt: value(x.Receipt), ToFetch: text(x.ToFetch), Fetched: []coreapi.CashFetched{}}
		} else {
			out[n].Account = ptr(from[x.Account])
		}
		if x.Service == coreapi.ServiceBill {
			out[n].Bill = &coreapi.PaidBill{Reference: x.BillReference, Period: x.BillPeriod, DueOn: x.BillDue, LateCharge: text(x.LateCharge)}
		}
		if x.State == coreapi.PayUnknown {
			out[n].AskAt = x.Next
		}
	}
	return out, nil
}

// List gives payments through partners, the newest first. A branch sees those
// that it took and those of its clients.
func List(ctx context.Context, q database.Querier, p coreapi.ListPartnerPaymentsParams) (out coreapi.PartnerPaymentList, err error) {
	out.Items = []coreapi.PartnerPayment{}
	_, before, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	list, err := rows(ctx, q, `WHERE ($1::uuid[] IS NULL OR p.office_id = ANY($1) OR p.home_id = ANY($1)) AND ($2::uuid IS NULL OR p.id < $2) AND ($3::uuid IS NULL OR p.partner_id = $3) AND ($4::uuid IS NULL OR p.account_id = $4)
		AND ($5::text IS NULL OR p.state = $5) AND ($6::text IS NULL OR p.reference = $6 OR p.partner_reference = $6) AND ($7::uuid IS NULL OR p.request_id = $7) AND ($9::uuid IS NULL OR p.settlement_id = $9) AND ($10::text IS NULL OR p.service = $10) ORDER BY p.id DESC LIMIT $8`,
		reach.List(ctx), before, p.Partner, p.Account, p.State, p.Reference, p.Request, limit+1, p.Settlement, p.Service)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].ID}.Text()
	}
	out.Items, err = show(ctx, q, list)
	for n := range out.Items {
		out.Items[n].Steps = []coreapi.PartnerPaymentStep{}
	}
	return out, err
}

// Some gives payments by their keys.
func Some(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]coreapi.PartnerPayment, error) {
	list, err := rows(ctx, q, `WHERE p.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	all, err := show(ctx, q, list)
	out := map[uuid.UUID]coreapi.PartnerPayment{}
	for _, p := range all {
		out[p.Id] = p
	}
	return out, err
}

// Get gives one with its steps.
func Get(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.PartnerPayment, err error) {
	list, err := rows(ctx, q, `WHERE p.id = $1`, id)
	if err != nil {
		return out, err
	}
	if len(list) == 0 {
		return out, record.NotFound
	}
	if err := list[0].near(ctx); err != nil {
		return out, err
	}
	all, err := show(ctx, q, list)
	if err != nil {
		return out, err
	}
	out = all[0]
	found, err := q.Query(ctx, `SELECT id, what, partner_id, about FROM payments.step WHERE payment_id = $1 ORDER BY id`, id)
	if err != nil {
		return out, err
	}
	var who []uuid.UUID
	out.Steps, err = pgx.CollectRows(found, func(r pgx.CollectableRow) (s coreapi.PartnerPaymentStep, err error) {
		var key, partner uuid.UUID
		err = r.Scan(&key, &s.What, &partner, &s.About)
		s.At, who = made(key), append(who, partner)
		return s, err
	})
	if err != nil {
		return out, err
	}
	names, err := partners.Names(ctx, q, who)
	for n := range out.Steps {
		name := names[who[n]]
		out.Steps[n].Partner = &name
	}
	if err == nil && out.Visitor != nil {
		out.Visitor.Fetched, err = fetched(ctx, q, id, out.Cost.Currency)
	}
	if err == nil {
		out.GivenBack, err = givenBack(ctx, q, id, out.Cost.Currency)
	}
	return out, err
}

// Names gives the references of payments.
func Names(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `SELECT id, reference FROM payments.payment WHERE id = ANY($1)`, ids)
}

// made is the time in a key of version 7.
func made(id uuid.UUID) time.Time {
	var ms int64
	for _, b := range id[:6] {
		ms = ms<<8 | int64(b)
	}
	return time.UnixMilli(ms).UTC()
}
