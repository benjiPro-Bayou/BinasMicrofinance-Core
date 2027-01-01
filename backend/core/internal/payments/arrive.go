package payments

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/aliases"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// ArrivalRecord is how the audit trail calls money that came in.
const ArrivalRecord = "payments.arrival"

const fromPlace = "payments.arrival.from_number"

// no is what a partner hears. It never says more about a client than that the
// account cannot take the money.
func no(status int, code, message string) error {
	return inside.Refusal{Status: status, Code: code, Message: message}
}

var (
	noAccount = no(http.StatusUnprocessableEntity, "account_unknown", "no account here can take money with this number")
	noService = no(http.StatusForbidden, "service_off", "this service is switched off")
)

// Access says how a partner may ask us.
func (m *Module) Access(ctx context.Context, i *program.Institution, code string) (out inside.PartnerAccess, err error) {
	w, err := partners.Coded(ctx, i.Pool, code)
	if err != nil {
		return out, unknownPartner(err)
	}
	if w.Partner.Settings != nil { // what is only prepared opens no door
		if w, err = partners.Of(ctx, i.Pool, w.Partner.Id, 0); err != nil {
			return out, err
		}
	}
	place, err := m.Place(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	s := w.Settings
	out = inside.PartnerAccess{ID: w.Partner.Id, On: w.Partner.State == coreapi.PartnerOn, Addresses: s.Connection.AllowedAddresses, PerMinute: s.Access.RequestsAMinute,
		TestSecret: place(SecretName(code, true), SecretBase(i.Code, code, true)), LiveSecret: place(SecretName(code, false), SecretBase(i.Code, code, false))}
	for _, may := range s.Access.May {
		out.May = append(out.May, string(may))
	}
	return out, nil
}

func unknownPartner(err error) error {
	if errors.Is(err, record.NotFound) || isProblem(err) {
		return no(http.StatusNotFound, "partner_unknown", "there is no such partner")
	}
	return err
}

// asks finds the partner, and whether it may ask for this now.
func asks(ctx context.Context, q database.Querier, code string, test bool, may coreapi.PartnerAccessMay, service coreapi.PartnerServiceName) (w partners.Way, err error) {
	if w, err = partners.Coded(ctx, q, code); err != nil {
		return w, unknownPartner(err)
	}
	if !test { // what counts now, and not what is being prepared
		if w, err = partners.Of(ctx, q, w.Partner.Id, 0); isProblem(err) {
			return w, noService
		} else if err != nil {
			return w, err
		}
	}
	if may != "" && !slices.Contains(w.Settings.Access.May, may) || service != "" && partners.Service(w.Settings, service) == nil {
		return w, noService
	}
	if test {
		return w, nil
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err == nil && w.Open(service, today) != nil {
		err = noService
	}
	return w, err
}

// takes finds the account of a client that can take money. It gives the extra
// number too, when somebody pays with one.
func takes(ctx context.Context, q database.Querier, number, currency string) (b accounts.Brief, x *aliases.Extra, err error) {
	found, err := accounts.WithNumbers(ctx, q, []string{number})
	if err != nil {
		return b, nil, err
	}
	id, there := found[number]
	if !there {
		if x, err = aliases.Arrives(ctx, q, number); err != nil {
			return b, nil, err
		}
	}
	if x != nil {
		id, there = x.Account, true
	}
	if !there {
		return b, nil, noAccount
	}
	all, err := accounts.Briefs(ctx, q, []uuid.UUID{id})
	if err != nil {
		return b, nil, err
	}
	if b = all[id]; currency != "" && b.Currency != currency || b.Status != coreapi.AccountActive && b.Status != coreapi.AccountDormant {
		return b, nil, noAccount
	}
	return b, x, nil
}

// NameFor tells a partner who owns an account, so that its client can say yes.
func (m *Module) NameFor(ctx context.Context, i *program.Institution, code string, in inside.PartnerAsksName) (out inside.PartnerHearsName, err error) {
	w, err := asks(ctx, i.Pool, code, in.Test, coreapi.MayNameCheck, "")
	if err != nil {
		return out, err
	}
	if in.Test { // nobody learns a real name in the test area
		return inside.PartnerHearsName{Name: "Test Person", Currency: w.Settings.Money.Currency}, nil
	}
	b, _, err := takes(ctx, i.Pool, in.Number, in.Currency)
	if err != nil {
		return out, err
	}
	who, err := accounts.Parties(ctx, i.Pool, []uuid.UUID{b.ID})
	return inside.PartnerHearsName{Name: who[b.ID].Name, Currency: b.Currency}, err
}

// Arrive puts money that a partner brings into the account of a client, once
// for each reference of the partner.
func (m *Module) Arrive(ctx context.Context, i *program.Institution, keys *personal.Keys, code string, in inside.PartnerArrival) (out inside.PartnerArrived, err error) {
	texts := map[string]*string{"reference": &in.Reference, "from_name": &in.FromName}
	for name, text := range map[string]*string{"from_bank": &in.FromBank, "note": &in.Note, "from_number": &in.FromNumber} {
		if *text != "" { // the partner may leave these out
			texts[name] = text
		}
	}
	if record.Texts(texts) != nil || len([]rune(in.Reference)) > 60 || len([]rune(in.FromName)) > 200 || len([]rune(in.FromBank)) > 100 || len([]rune(in.Note)) > 140 || len(in.FromNumber) > 60 {
		return out, no(http.StatusUnprocessableEntity, "not_complete", "the reference, the name of the sender or another text is missing or too long")
	}
	service := coreapi.ServiceReceive
	if in.Test { // the test passes before the service is switched on
		service = ""
	}
	w, err := asks(ctx, i.Pool, code, in.Test, coreapi.MaySend, service)
	if err != nil {
		return out, err
	}
	if in.Currency != w.Settings.Money.Currency {
		return out, no(http.StatusUnprocessableEntity, "currency_wrong", "money comes in "+w.Settings.Money.Currency)
	}
	currency, amount, err := currencyOf(ctx, i.Pool, in.Currency, in.Amount)
	if err != nil {
		if !isProblem(err) {
			return out, err
		}
		return out, no(http.StatusUnprocessableEntity, "amount_wrong", "this is no amount in this currency")
	}
	if in.Test {
		_, err := partners.KeepTest(ctx, i.Pool, w.Partner.Id, w.Settings, coreapi.TestReceived, true, "a signed payment came from the partner", nil)
		return inside.PartnerArrived{Reference: "000000000000", Status: "paid"}, err
	}
	// Money waits while we cannot prove to ourselves that the keys are safe.
	if err := i.Vault.MoneyAllowed(); err != nil {
		return out, no(http.StatusServiceUnavailable, "later", "send it again in a few minutes")
	}
	content, err := json.Marshal(in)
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(content)
	out.Status = "paid"
	err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		on, err := organisation.HoldBusinessDate(ctx, tx)
		if err != nil {
			return err
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		// Two with the same reference wait here for each other.
		done, err := tx.Exec(ctx, `INSERT INTO payments.arrival_key (partner_id, reference, print, arrival_id) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, w.Partner.Id, in.Reference, sum[:], id)
		if err != nil {
			return err
		}
		if done.RowsAffected() == 0 {
			var print []byte
			if err := tx.QueryRow(ctx, `SELECT k.print, a.reference FROM payments.arrival_key k JOIN payments.arrival a ON a.id = k.arrival_id WHERE k.partner_id = $1 AND k.reference = $2`, w.Partner.Id, in.Reference).Scan(&print, &out.Reference); err != nil {
				return err
			}
			if !bytes.Equal(print, sum[:]) {
				return no(http.StatusConflict, "reference_used", "another payment had this reference")
			}
			return nil
		}
		c, err := change.OnServer(ctx, tx, "payments.arrival.take", on, change.ServerWork)
		if err != nil {
			return err
		}
		out.Reference, err = m.arrive(ctx, tx, keys, c, id, w, currency, amount, in)
		return err
	})
	return out, err
}

func (m *Module) arrive(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, id uuid.UUID, w partners.Way, currency money.Currency, amount decimal.Decimal, in inside.PartnerArrival) (reference string, err error) {
	l := w.Settings.Limits
	least, err := money.ParseDecimal(l.Least)
	if err != nil {
		return "", err
	}
	most, err := money.ParseDecimal(l.Most)
	if err != nil {
		return "", err
	}
	if amount.LessThan(least) || amount.GreaterThan(most) {
		return "", no(http.StatusUnprocessableEntity, "over_limit", "a payment has from "+l.Least+" to "+l.Most+" "+currency.Code())
	}
	a := ask{}
	if err := a.setClock(ctx, tx); err != nil {
		return "", err
	}
	if a.clock < l.From || a.clock >= l.Until {
		return "", no(http.StatusUnprocessableEntity, "outside_hours", "payments come from "+l.From+" to "+l.Until)
	}
	to, extra, err := takes(ctx, tx, in.Number, currency.Code())
	if err != nil {
		return "", err
	}
	// The money that the partner has with us, or owes us, changes first, so
	// that two payments cannot use the same money.
	p := potFor(w, w.Settings.Money.In)
	if err := p.hold(ctx, tx); err != nil {
		return "", err
	}
	use := map[coreapi.PartnerPotKind]coreapi.PartnerAccountName{coreapi.PotWithPartner: coreapi.AccountWithPartner, coreapi.PotWithUs: coreapi.AccountPartnerDeposit, coreapi.PotOpen: coreapi.AccountClearingIn}[p.kind]
	moves := amount.Neg()
	switch p.kind {
	case coreapi.PotWithPartner:
		moves = amount
	case coreapi.PotWithUs:
		if p.free().LessThan(amount) {
			return "", no(http.StatusUnprocessableEntity, "deposit_low", "not enough money of yours lies with us")
		}
	case coreapi.PotOpen:
		open, err := money.ParseDecimal(w.Settings.Money.LargestOpen)
		if err != nil {
			return "", err
		}
		if open.IsPositive() && p.free().Sub(amount).LessThan(open.Neg()) {
			return "", no(http.StatusUnprocessableEntity, "open_full", "too much is not settled yet")
		}
	}
	account := w.Account(use)
	if account == uuid.Nil {
		return "", noService
	}
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return "", err
	}
	side, err := line(top, account, currency, amount.Neg())
	if err != nil {
		return "", err
	}
	if reference, err = newReference(ctx, tx, c.BusinessDate); err != nil {
		return "", err
	}
	ctx = reach.Without(ctx)
	note, payer := in.Note, (*string)(nil)
	if extra != nil {
		payer, note = ptr(extra.Who()), *extra.Note(&in.Note)
	}
	b, err := m.Accounts.Book(ctx, tx, c, accounts.Other{Account: to.ID, Kind: coreapi.MoveTransfer, Amount: amount, Source: ArrivalRecord, SourceID: id, Lines: side,
		What: "payment from another bank", Note: note, Reference: reference, Channel: coreapi.ChannelPartner, Office: to.Office})
	if isProblem(err) {
		// Why is for the people here. The partner hears only that it cannot be.
		return "", no(http.StatusUnprocessableEntity, "account_refused", "this account cannot take the payment")
	}
	if err != nil {
		return "", err
	}
	if extra != nil {
		if err := extra.Paid(ctx, tx, c, b.ID, amount); err != nil {
			return "", err
		}
	}
	var sealed []byte
	var end *string
	if in.FromNumber != "" {
		if sealed, err = keys.Seal(fromPlace, id.String(), personal.New(in.FromNumber)); err != nil {
			return "", err
		}
		end = ptr(in.FromNumber[max(0, len(in.FromNumber)-4):])
	}
	settled := p.kind != coreapi.PotOpen
	if _, err := tx.Exec(ctx, `
		INSERT INTO payments.arrival (id, reference, partner_id, settings_number, partner_reference, home_id, account_id, client_id, currency, amount, from_name, from_bank, from_number, from_end, note, entry_id, settled, business_date, change_id, payer)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20)`,
		id, reference, w.Partner.Id, w.Number, in.Reference, to.Office, to.ID, to.Client, currency.Code(), amount, in.FromName, orNone(in.FromBank), sealed, end, orNone(in.Note), b.ID, settled, c.BusinessDate, c.ID, payer); err != nil {
		return "", err
	}
	if err := m.changeIn(ctx, tx, keys, w, moves, decimal.Zero); err != nil {
		return "", err
	}
	text := currency.Code() + " " + amount.StringFixed(int32(currency.Decimals()))
	if _, err := m.TellClient(ctx, tx, keys, to.Client, tellCame, func(string) map[string]string {
		return map[string]string{"amount": text, "sender": in.FromName, "reference": reference}
	}); err != nil {
		return "", err
	}
	return reference, tell(ctx, tx, c, audit.Line{Record: ArrivalRecord, ID: id, Office: to.Office, New: map[string]any{"name": reference, "account": to.Number, "amount": text, "sender": in.FromName, "partner": w.Partner.Name, "reference of the partner": in.Reference}}, 1)
}

// StatusFor tells a partner whether its money arrived.
func (m *Module) StatusFor(ctx context.Context, i *program.Institution, code, reference string) (out inside.PartnerArrived, err error) {
	w, err := asks(ctx, i.Pool, code, true, coreapi.MayStatus, "") // also while the partner is stopped
	if err != nil {
		return out, err
	}
	out.Status = "paid"
	err = i.Pool.QueryRow(ctx, `SELECT a.reference FROM payments.arrival_key k JOIN payments.arrival a ON a.id = k.arrival_id WHERE k.partner_id = $1 AND k.reference = $2`, w.Partner.Id, reference).Scan(&out.Reference)
	if errors.Is(err, pgx.ErrNoRows) {
		err = no(http.StatusNotFound, "payment_unknown", "no payment came with this reference")
	}
	return out, err
}

// BalanceFor tells a partner what it has with us.
func (m *Module) BalanceFor(ctx context.Context, i *program.Institution, code string) (out inside.PartnerBalance, err error) {
	w, err := asks(ctx, i.Pool, code, true, coreapi.MayBalance, "")
	if err != nil {
		return out, err
	}
	p := potFor(w, coreapi.SettleWithUs)
	if w.Settings.Money.In != coreapi.SettleWithUs && w.Settings.Money.Out != coreapi.SettleWithUs {
		return out, noService
	}
	if err := p.read(ctx, i.Pool, ``); err != nil {
		return out, err
	}
	c, err := organisation.Currency(ctx, i.Pool, p.currency)
	places := int32(c.Decimals())
	return inside.PartnerBalance{Currency: p.currency, Balance: p.balance.StringFixed(places), Free: p.free().StringFixed(places)}, err
}

// arrived is money that came in, with its sums as numbers.
type arrived struct {
	coreapi.PartnerArrival
	amount, returned decimal.Decimal
}

func arrivals(ctx context.Context, q database.Querier, rest string, args ...any) ([]arrived, error) {
	rows, err := q.Query(ctx, `SELECT id, reference, partner_id, partner_reference, home_id, account_id, currency, amount::numeric, returned::numeric, from_name, from_bank, from_end, note, settled, business_date, payer FROM payments.arrival `+rest, args...)
	if err != nil {
		return nil, err
	}
	var who, offices, about []uuid.UUID
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x arrived, err error) {
		var end *string
		err = r.Scan(&x.Id, &x.Reference, &x.Partner.Id, &x.PartnerReference, &x.Office.Id, &x.Account.Id, &x.Currency, &x.amount, &x.returned, &x.FromName, &x.FromBank, &end, &x.Note, &x.Settled, &x.Day, &x.Payer)
		if x.At, x.SentBack = made(x.Id), []coreapi.PartnerPayment{}; end != nil {
			x.FromNumber = ptr("••" + *end)
		}
		who, offices, about = append(who, x.Partner.Id), append(offices, x.Office.Id), append(about, x.Account.Id)
		return x, err
	})
	if err != nil {
		return nil, err
	}
	names, err := partners.Names(ctx, q, who)
	if err != nil {
		return nil, err
	}
	at, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	to, err := accounts.Parties(ctx, q, about)
	if err != nil {
		return nil, err
	}
	places, err := places(ctx, q)
	for n := range list {
		x := &list[n]
		x.Partner.Name, x.Office.Name, x.Account = names[x.Partner.Id], at[x.Office.Id], to[x.Account.Id]
		x.Amount, x.Returned = x.amount.StringFixed(places[x.Currency]), x.returned.StringFixed(places[x.Currency])
	}
	return list, err
}

// Arrivals gives money that came in, the newest first. A branch sees that of
// its clients.
func Arrivals(ctx context.Context, q database.Querier, p coreapi.ListPartnerArrivalsParams) (out coreapi.PartnerArrivalList, err error) {
	out.Items = []coreapi.PartnerArrival{}
	_, before, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	list, err := arrivals(ctx, q, `WHERE ($1::uuid[] IS NULL OR home_id = ANY($1)) AND ($2::uuid IS NULL OR id < $2) AND ($3::uuid IS NULL OR partner_id = $3) AND ($4::uuid IS NULL OR account_id = $4) AND ($5::text IS NULL OR reference = $5 OR partner_reference = $5)
		AND ($7::uuid IS NULL OR settlement_id = $7) ORDER BY id DESC LIMIT $6`, reach.List(ctx), before, p.Partner, p.Account, p.Reference, limit+1, p.Settlement)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].Id}.Text()
	}
	for _, x := range list {
		out.Items = append(out.Items, x.PartnerArrival)
	}
	return out, nil
}

// Arrival gives one with what went back of it.
func Arrival(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.PartnerArrival, err error) {
	list, err := arrivals(ctx, q, `WHERE id = $1`, id)
	if err != nil {
		return out, err
	}
	if len(list) == 0 {
		return out, record.NotFound
	}
	out = list[0].PartnerArrival
	if err := reach.Check(ctx, out.Office.Id); err != nil {
		return out, err
	}
	back, err := rows(ctx, q, `WHERE p.arrival_id = $1 ORDER BY p.id`, id)
	if err != nil {
		return out, err
	}
	out.SentBack, err = show(ctx, q, back)
	for n := range out.SentBack {
		out.SentBack[n].Steps = []coreapi.PartnerPaymentStep{}
	}
	return out, err
}

// places are the digits after the point of each currency.
func places(ctx context.Context, q database.Querier) (map[string]int32, error) {
	all, err := organisation.Currencies(ctx, q)
	out := map[string]int32{}
	for _, c := range all {
		out[c.Code] = int32(c.Decimals)
	}
	return out, err
}
