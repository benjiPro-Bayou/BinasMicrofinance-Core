package counter

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/cash"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/events"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// payment is one payment that the accounts have booked.
type payment struct {
	kind         coreapi.CounterKind
	brief        accounts.Brief
	to           *uuid.UUID
	amount       decimal.Decimal // below zero takes back another one
	rounded      decimal.Decimal // how much of it only rounds up the cash
	cash         bool
	person, note *string
	signed       []uuid.UUID
	cheque       *coreapi.CounterCheque
	undoes       *row
	through      *string // the alias that found the receiver
	booked       coreapi.AccountBooked
}

var kindTexts = map[coreapi.CounterKind]string{coreapi.CounterPaidIn: "deposit", coreapi.CounterPaidOut: "withdrawal", coreapi.CounterMoved: "transfer", coreapi.CounterLoanPaid: "loan payment"}

// keep moves the cash of the drawer and writes the payment down.
func (d at) keep(ctx context.Context, tx pgx.Tx, c change.Record, p payment) (out coreapi.CounterDone, err error) {
	out = coreapi.CounterDone{Id: p.booked.EntryId, Receipt: value(p.booked.Receipt), Balance: p.booked.Balance}
	currency, err := organisation.Currency(ctx, tx, p.brief.Currency)
	if err != nil {
		return out, err
	}
	amount, err := money.FromDecimal(p.amount.Abs(), currency)
	if err != nil {
		return out, err
	}
	told := map[string]any{"what": kindTexts[p.kind], "amount": p.brief.Currency + " " + amount.String(), "account": p.brief.Number}
	source := "counter." + string(p.kind)
	if p.undoes != nil {
		told["what"], told["takes back receipt"], source = "taken back: "+kindTexts[p.kind], p.undoes.Receipt, "counter.undoing"
	}
	if p.cash {
		paid, err := cash.Pay(ctx, tx, c, cash.Payment{Amount: amount, In: (p.kind != coreapi.CounterPaidOut) == p.amount.IsPositive(), Source: source, SourceID: out.Id, Reference: out.Receipt})
		if err != nil {
			return out, err
		}
		left := paid.Left.String()
		out.Drawer, out.DrawerFull = &left, &paid.Over
	}
	charges := decimal.Zero
	if p.undoes == nil {
		if charges, err = accounts.Extra(ctx, tx, out.Id, p.brief.ID); err != nil {
			return out, err
		}
	}
	unchecked, undoes := c.Alone() && p.kind == coreapi.CounterPaidOut, (*uuid.UUID)(nil)
	if p.undoes != nil {
		undoes = &p.undoes.ID
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO counter.payment (id, kind, office_id, turn_id, user_id, account_id, client_id, to_id, currency, amount, charges, balance, cash, receipt, person, note, unchecked, elsewhere, undoes, business_date, change_id, request_id, rounded, through)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, (SELECT approval_id FROM platform.change WHERE id = $21), $22, $23)`,
		out.Id, p.kind, d.Office, orNull(d.Turn), c.Actor.ID, p.brief.ID, p.brief.Client, p.to, p.brief.Currency, p.amount, charges, p.booked.Balance, p.cash, out.Receipt, p.person, p.note,
		unchecked, d.away(p.brief), undoes, c.BusinessDate, c.ID, p.rounded, p.through); err != nil {
		return out, err
	}
	if p.cheque != nil {
		if err := holds(ctx, tx, c, d, p); err != nil {
			return out, err
		}
		told["cheque"] = p.cheque.Number + ", " + p.cheque.Bank
	}
	ids := []uuid.UUID{p.brief.ID}
	if p.to != nil {
		ids = append(ids, *p.to)
	}
	known, err := parties(ctx, tx, ids)
	if err != nil {
		return out, err
	}
	told["name"] = known[p.brief.ID].Name
	if p.to != nil {
		told["to"] = known[*p.to].Number + ", " + known[*p.to].Name
	}
	if len(p.signed) > 0 {
		who, err := clients.Shorts(ctx, tx, p.signed)
		if err != nil {
			return out, err
		}
		var names []string
		for _, id := range p.signed {
			names = append(names, who[id].Name)
		}
		told["signed by"] = names
	}
	put := func(name string, v any, there bool) {
		if there {
			told[name] = v
		}
	}
	put("drawer", d.Drawer, d.Drawer != "")
	put("identity", "The teller compared the ID and the signature", p.undoes == nil && (p.kind == coreapi.CounterPaidOut || p.kind == coreapi.CounterMoved))
	put("paid in by", p.person, p.person != nil)
	put("found by", p.through, p.through != nil)
	put("note", p.note, p.note != nil)
	put("of it only rounds up the cash", p.brief.Currency+" "+p.rounded.Abs().String(), !p.rounded.IsZero())
	put("receipt", out.Receipt, out.Receipt != "")
	put("client of another branch", true, d.away(p.brief))
	put("without a second person", true, unchecked)
	if err := audit.Changed(ctx, tx, c, audit.Line{Record: PaymentRecord, ID: out.Id, Office: d.Office, New: told}); err != nil {
		return out, err
	}
	return out, events.Append(ctx, tx, c, PaymentRecord+".saved", 1, record.Event{ID: &out.Id, Version: 1})
}

func orNull(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// today is what a client took out at counters on this day.
type today struct{ alone, elsewhere decimal.Decimal }

func takenBy(ctx context.Context, q database.Querier, client uuid.UUID, currency string, on day.Date) (t today, err error) {
	return t, q.QueryRow(ctx, `
		SELECT coalesce(sum(amount) FILTER (WHERE unchecked), 0)::numeric, coalesce(sum(amount) FILTER (WHERE elsewhere AND kind IN ('withdrawal', 'transfer')), 0)::numeric
		FROM counter.payment p WHERE client_id = $1 AND currency = $2 AND business_date = $3 AND id >= $4 AND (unchecked OR elsewhere) AND undoes IS NULL
			AND NOT EXISTS (SELECT FROM counter.undone u WHERE u.payment_id = p.id)`, client, currency, on, accounts.Since(on)).Scan(&t.alone, &t.elsewhere)
}

// row is a payment as it was written down.
type row struct {
	ID              uuid.UUID
	Kind            coreapi.CounterKind
	Office          uuid.UUID
	Turn            *uuid.UUID
	User            uuid.UUID
	Account, Client uuid.UUID
	To              *uuid.UUID
	Currency        string
	Amount          decimal.Decimal
	Rounded         decimal.Decimal
	Charges         decimal.Decimal
	Balance         decimal.Decimal
	Cash            bool
	Receipt         string
	Person, Note    *string
	Unchecked       bool
	Elsewhere       bool
	Undoes          *uuid.UUID
	Date            day.Date
	FirstReceipt    *string
	UndoneBy        *uuid.UUID
	UndoneReceipt   *string
	Cheque          *string
	ChequeState     *coreapi.ChequeState
	Through         *string
}

func rows(ctx context.Context, q database.Querier, where string, args ...any) ([]row, error) {
	found, err := q.Query(ctx, `
		SELECT p.id, p.kind, p.office_id, p.turn_id, p.user_id, p.account_id, p.client_id, p.to_id, p.currency, p.amount, p.rounded, p.charges, p.balance, p.cash, p.receipt, p.person, p.note, p.unchecked, p.elsewhere, p.undoes, p.business_date,
			f.receipt, u.by_id, b.receipt, h.number, h.state, coalesce(p.through, f.through)
		FROM counter.payment p LEFT JOIN counter.payment f ON f.id = p.undoes LEFT JOIN counter.undone u ON u.payment_id = p.id LEFT JOIN counter.payment b ON b.id = u.by_id LEFT JOIN counter.cheque h ON h.payment_id = coalesce(p.undoes, p.id)
		WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(found, pgx.RowToStructByPos[row])
}

func one(ctx context.Context, q database.Querier, id uuid.UUID) (row, error) {
	list, err := rows(ctx, q, `p.id = $1`, id)
	if err != nil {
		return row{}, err
	}
	if len(list) == 0 {
		return row{}, record.NotFound
	}
	return list[0], reach.Check(ctx, list[0].Office)
}

// places gives the decimals of each currency.
func places(ctx context.Context, q database.Querier) (func(string, decimal.Decimal) string, error) {
	list, err := organisation.Currencies(ctx, q)
	known := map[string]int32{}
	for _, c := range list {
		known[c.Code] = int32(c.Decimals)
	}
	return func(code string, d decimal.Decimal) string { return d.StringFixed(known[code]) }, err
}

// parties names what was paid: accounts, and loans.
func parties(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]coreapi.CounterParty, error) {
	out, err := accounts.Parties(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	lent, err := loans.Parties(ctx, q, slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { _, there := out[id]; return there }))
	maps.Copy(out, lent)
	return out, err
}

func show(ctx context.Context, q database.Querier, list []row) ([]coreapi.CounterPayment, error) {
	var about, turns, users, offices []uuid.UUID
	for _, r := range list {
		about, users, offices = append(about, r.Account), append(users, r.User), append(offices, r.Office)
		if r.To != nil {
			about = append(about, *r.To)
		}
		if r.Turn != nil {
			turns = append(turns, *r.Turn)
		}
	}
	named, err := parties(ctx, q, about)
	if err != nil {
		return nil, err
	}
	drawers, err := cash.DeskNames(ctx, q, turns)
	if err != nil {
		return nil, err
	}
	names, err := access.Names(ctx, q, users)
	if err != nil {
		return nil, err
	}
	at, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	text, err := places(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]coreapi.CounterPayment, len(list))
	for n, r := range list {
		x := coreapi.CounterPayment{Id: r.ID, At: made(r.ID), Day: r.Date, Kind: r.Kind, Office: coreapi.Named{Id: r.Office, Name: at[r.Office]}, Teller: coreapi.Named{Id: r.User, Name: names[r.User]}, Account: named[r.Account],
			Currency: r.Currency, Amount: text(r.Currency, r.Amount), Charges: text(r.Currency, r.Charges), Balance: text(r.Currency, r.Balance), Cash: r.Cash, Cheque: r.Cheque, Receipt: r.Receipt, Person: r.Person, Note: r.Note,
			Unchecked: r.Unchecked, Elsewhere: r.Elsewhere, Through: r.Through}
		if !r.Rounded.IsZero() {
			rounded := text(r.Currency, r.Rounded)
			x.Rounded = &rounded
		}
		if r.To != nil {
			to := named[*r.To]
			x.To = &to
		}
		if r.Turn != nil {
			name := drawers[*r.Turn]
			x.Drawer = &name
		}
		if r.Undoes != nil {
			x.Undoes = &coreapi.CounterOther{Id: *r.Undoes, Receipt: r.FirstReceipt}
		}
		if r.UndoneBy != nil {
			x.UndoneBy = &coreapi.CounterOther{Id: *r.UndoneBy, Receipt: r.UndoneReceipt}
		}
		out[n] = x
	}
	return out, nil
}

// made is the time in a key of version 7.
func made(id uuid.UUID) time.Time {
	var ms int64
	for _, b := range id[:6] {
		ms = ms<<8 | int64(b)
	}
	return time.UnixMilli(ms).UTC()
}

// Payment gives one payment, for its receipt.
func Payment(ctx context.Context, q database.Querier, id uuid.UUID) (coreapi.CounterPayment, error) {
	r, err := one(ctx, q, id)
	if err != nil {
		return coreapi.CounterPayment{}, err
	}
	list, err := show(ctx, q, []row{r})
	if err != nil {
		return coreapi.CounterPayment{}, err
	}
	return list[0], nil
}

// Payments gives what was paid at the counters, the newest first.
func Payments(ctx context.Context, q database.Querier, me uuid.UUID, p coreapi.ListCounterPaymentsParams) (out coreapi.CounterPaymentList, err error) {
	out.Items = []coreapi.CounterPayment{}
	_, before, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	var user *uuid.UUID
	if value(p.Mine) {
		user = &me
	}
	offices := reach.List(ctx)
	if p.Office != nil {
		if err := reach.Check(ctx, *p.Office); err != nil {
			return out, err
		}
		offices = []uuid.UUID{*p.Office}
	}
	oldest := uuid.Nil
	if p.From != nil {
		oldest = accounts.Since(*p.From)
	}
	var receipt *string
	var about, who []uuid.UUID
	if p.Text != nil {
		text := strings.TrimSpace(*p.Text)
		if about, who, err = accounts.Search(ctx, q, text, coreapi.NumberSavings); err != nil {
			return out, err
		}
		if strings.ContainsFunc(text, unicode.IsDigit) {
			receipt = &text
			lent, _, err := accounts.Search(ctx, q, text, coreapi.NumberLoan)
			if err != nil {
				return out, err
			}
			about = append(about, lent...)
		}
	}
	limit := listing.Limit(p.Limit)
	list, err := rows(ctx, q, `($1::uuid[] IS NULL OR p.office_id = ANY($1)) AND p.id >= $2 AND ($3::uuid IS NULL OR p.id < $3) AND ($4::date IS NULL OR p.business_date >= $4) AND ($5::date IS NULL OR p.business_date <= $5)
		AND ($6::text IS NULL OR p.kind = $6) AND ($7::uuid IS NULL OR p.user_id = $7) AND (NOT $8 OR p.receipt = $9 OR p.account_id = ANY($10) OR p.to_id = ANY($10) OR p.client_id = ANY($11)) AND ($12::uuid IS NULL OR p.request_id = $12) ORDER BY p.id DESC LIMIT $13`,
		offices, oldest, before, p.From, p.Until, p.Kind, user, p.Text != nil, receipt, about, who, p.Request, limit+1)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].ID}.Text()
	}
	out.Items, err = show(ctx, q, list)
	return out, err
}

// Find looks for the account of a client who stands at the counter. Clients of
// other branches are found only by a whole number, and only at an open drawer.
func Find(ctx context.Context, q database.Querier, me uuid.UUID, text string) (out coreapi.CounterFound, err error) {
	out.Items = []coreapi.CounterChoice{}
	desk, err := cash.DeskOf(ctx, q, me)
	if err != nil {
		return out, err
	}
	list, err := accounts.ToServe(ctx, q, strings.TrimSpace(text))
	if err != nil {
		return out, err
	}
	for _, a := range list {
		own := reach.Check(ctx, a.Office.Id) == nil
		if !own && desk == nil {
			continue
		}
		out.Items = append(out.Items, coreapi.CounterChoice{Account: a, Elsewhere: isAway(desk, a.Office.Id)})
	}
	return out, nil
}

func isAway(desk *cash.Desk, office uuid.UUID) bool { return desk != nil && desk.Office != office }

// Look opens an account for whoever serves its client. Accounts out of reach
// are open only at an open drawer. The answer gives a context that reads them,
// and says whether the client belongs to another branch.
func Look(ctx context.Context, q database.Querier, me, id uuid.UUID) (free context.Context, a accounts.Brief, desk *cash.Desk, err error) {
	if desk, err = cash.DeskOf(ctx, q, me); err != nil {
		return ctx, a, nil, err
	}
	list, err := accounts.Briefs(ctx, q, []uuid.UUID{id})
	if err != nil {
		return ctx, a, nil, err
	}
	a, there := list[id]
	if !there {
		return ctx, a, nil, record.NotFound
	}
	if err := reach.Check(ctx, a.Office); err != nil && desk == nil {
		return ctx, a, nil, cash.ErrNoDrawer
	}
	return reach.Without(ctx), a, desk, nil
}

// Room is what a counter can do for a client now, beside the limits.
func Room(ctx context.Context, q database.Querier, desk *cash.Desk, a accounts.Brief, withCash bool) (out coreapi.CounterPossible, err error) {
	if desk == nil {
		return out, cash.ErrNoDrawer
	}
	on, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	r, err := ruleAt(ctx, q, desk.Office)
	if err != nil {
		return out, err
	}
	taken, err := takenBy(ctx, q, a.Client, a.Currency, on)
	if err != nil {
		return out, err
	}
	if a.Currency != r.currency {
		r.alone, r.elsewhere = decimal.Zero, decimal.Zero
	}
	left := func(most, used decimal.Decimal) string {
		return decimal.Max(most.Sub(used), decimal.Zero).StringFixed(a.Places)
	}
	out.Alone, out.AloneLeft = r.alone.StringFixed(a.Places), left(r.alone, taken.alone)
	if isAway(desk, a.Office) {
		most := left(r.elsewhere, taken.elsewhere)
		out.ElsewhereLeft = &most
	}
	if withCash {
		free, err := desk.Free(ctx, q, a.Currency)
		if err != nil {
			return out, err
		}
		text := free.StringFixed(a.Places)
		out.Drawer = &text
	}
	return out, nil
}

// OfClient says whether a client belongs to an account as an owner or signer.
func OfClient(ctx context.Context, q database.Querier, a accounts.Brief) ([]uuid.UUID, error) {
	who, err := accounts.Signers(ctx, q, a.ID)
	if err == nil && !slices.Contains(who, a.Client) {
		who = append([]uuid.UUID{a.Client}, who...)
	}
	return who, err
}
