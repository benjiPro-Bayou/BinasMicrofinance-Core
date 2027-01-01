// Package payments sends money of clients to other banks and wallets through a
// partner. The money leaves the account at once and lies on a clearing account
// until the partner says what happened. No clear answer never means that it
// failed: the partner is asked again, and nothing goes out twice.
package payments

import (
	"context"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/counter"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
)

// How the audit trail calls the records.
const (
	Record     = accounts.OutsidePayment
	LoadRecord = "payments.load"
	// DisputeRecord is a dispute with a partner.
	DisputeRecord = "payments.dispute"
	// SettlementRecord is a settlement with a partner.
	SettlementRecord = "payments.settlement"
	ReportRecord     = "payments.report_line"
	BillRecord       = "payments.bill"
	DifferenceRecord = "payments.difference"
)

// The places of sealed values.
const (
	numberPlace = "payments.payment.number"
	checkPlace  = "payments.name_check.number"
)

// ReportRight is what somebody needs to bring in the report of a partner.
const ReportRight action.Name = "payments.difference.solve"

// BillRight is what somebody needs to bring in the bills of a biller.
const BillRight action.Name = "payments.bill.save"

func Actions() []action.Definition {
	partner := []action.Name{"partners.partner.view"}
	return []action.Definition{
		{Name: "payments.payment.view", Kind: action.View, Text: "See payments to other banks and wallets", Needs: []action.Name{"organisation.office.view"}},
		{Name: "payments.quote.view", Kind: action.View, Text: "Ask for the name and the fee of a payment to another bank", Needs: []action.Name{"payments.payment.view", "partners.bank.view", "counter.payment.view"}},
		{Name: "payments.payment.make", Kind: action.Money, Text: "Send money of a client to another bank or wallet", Needs: []action.Name{"payments.quote.view", "cash.counter.view"}},
		{Name: "payments.cash.give", Kind: action.Money, Text: "Give a visitor the cash back for a bill that was not paid", Needs: []action.Name{"payments.payment.view", "cash.counter.view"}},
		{Name: "payments.payment.decide", Kind: action.Money, Text: "Say what became of a payment without an answer", Needs: []action.Name{"payments.payment.view"}},
		{Name: "payments.return.make", Kind: action.Money, Text: "Give money back between clients and partners", Needs: []action.Name{"payments.payment.view"}},
		{Name: "payments.dispute.view", Kind: action.View, Text: "See disputes with partners", Needs: []action.Name{"payments.payment.view"}},
		{Name: "payments.dispute.save", Kind: action.Change, Text: "Open and close disputes with partners", Needs: []action.Name{"payments.dispute.view"}},
		{Name: "payments.money.view", Kind: action.View, Text: "See the money that lies with partners", Needs: partner},
		{Name: "payments.settlement.view", Kind: action.View, Text: "See settlements with partners and differences to their reports", Needs: append([]action.Name{"payments.payment.view"}, partner...)},
		{Name: "payments.settlement.make", Kind: action.Money, Text: "Settle with a partner", Needs: []action.Name{"payments.settlement.view"}},
		{Name: ReportRight, Kind: action.Change, Text: "Load reports of partners and solve differences", Needs: []action.Name{"payments.settlement.view"}},
		{Name: BillRight, Kind: action.Change, Text: "Load bills that billers send in files", Needs: []action.Name{"payments.settlement.view"}},
		{Name: "payments.load.make", Kind: action.Money, Text: "Load money to a partner", Needs: append([]action.Name{"payments.money.view"}, partner...)},
	}
}

// Messages about payments, for clients and for staff.
func Messages() []messages.Kind {
	field := func(name, text, sample string) messages.Field {
		return messages.Field{Name: name, Text: text, Sample: sample}
	}
	amount, bank, reference := field("amount", "Amount", "ETB 1,500.00"), field("bank", "Bank or wallet", "Sample Bank"), field("reference", "Reference", "700112345678")
	partner := field("partner", "Partner", "Sample Switch")
	kind := func(name, text, title, body string, class inside.Class, first string, fields ...messages.Field) messages.Kind {
		return messages.Kind{Kind: name, Name: text, Group: "Payments to other banks", Class: class, Fields: fields, First: []string{first}, Title: title, Body: body}
	}
	client := func(name, text, title, body string, fields ...messages.Field) messages.Kind {
		return kind(name, text, title, body, inside.PaymentClass, inside.SMS, fields...)
	}
	staff := func(name, text, title, body string, fields ...messages.Field) messages.Kind {
		return kind(name, text, title, body, inside.SecurityClass, inside.Email, fields...)
	}
	return []messages.Kind{
		client(tellPaid, "A payment to another bank arrived", "Payment sent", "[amount] arrived at [bank]. Reference [reference].", amount, bank, reference),
		client(tellBack, "A payment to another bank came back", "Payment came back", "[amount] to [bank] could not be sent. The money is back in your account. Reference [reference].", amount, bank, reference),
		client(tellWaits, "A payment to another bank waits for an answer", "Payment on its way", "[amount] to [bank] is on its way and not confirmed yet. Please do not send it again. Reference [reference].", amount, bank, reference),
		client(tellCame, "Money came from another bank", "Money received", "[amount] came from [sender]. It is in your account now. Reference [reference].", amount, field("sender", "Sender", "Sample Person"), reference),
		client(tellReturned, "A payment to another bank was given back", "Money given back", "[amount] of your payment to [bank] came back. It is in your account now. Reference [reference].", amount, bank, reference),
		client(tellFetch, "A bill that a visitor paid in cash was not paid", "Your bill was not paid", "[amount] for [bank] could not be paid. Fetch your money with the fee in any branch. Bring your receipt and your ID. Reference [reference].", amount, bank, reference),
		client(tellToken, "The code of a paid bill", "Your code from [biller]", "Your code from [biller] is [code]. Reference [reference].", field("biller", "Biller", "Sample Power"), field("code", "Code", "1234 5678 9012 3456"), reference),
		staff(alertCode, "A partner sent an unknown code", "[partner] sent a code that we do not know", "[partner] answered with the code [code]. Please add it to the settings of the partner. Until then such payments stay on hold.", partner, field("code", "Code", "94")),
		staff(alertStopped, "A service of a partner stopped by itself", "[service] of [partner] stopped", "[partner] failed [count] times in a row, so [service] stopped by itself. Somebody has to open it again on the page of the partner.", partner, field("service", "Service", "send"), field("count", "Failures", "5")),
		staff(alertDecide, "Nobody can ask a partner about a payment", "A payment to [partner] needs a decision", "[partner] gave no answer about the payment [reference], and we cannot ask by ourselves. Please call the partner and say what became of it.", partner, reference),
		staff(alertMoney, "The money with a partner runs low", "Money with [partner]: [level]", "[amount] is left for payments through [partner]. Level: [level]. Please load money.", partner, amount, field("level", "Level", "low")),
	}
}

const (
	tellReturned = "payments.client_returned"
	tellFetch    = "payments.visitor_fetches"
	tellToken    = "payments.client_bill_code"
	tellCame     = "payments.client_received"
	tellPaid     = "payments.client_arrived"
	tellBack     = "payments.client_back"
	tellWaits    = "payments.client_waits"
	alertCode    = "payments.staff_unknown_code"
	alertStopped = "payments.staff_service_stopped"
	alertDecide  = "payments.staff_decision"
	alertMoney   = "payments.staff_money_low"
)

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

// Module holds what the other parts of the program do for payments.
type Module struct {
	Accounts *accounts.Module
	Counter  *counter.Module
	Partner  *inside.Other // the partner program
	// Place gives where a secret is in the Vault now.
	Place func(ctx context.Context, q database.Querier) (func(name, base string) string, error)
	// TellClient and TellStaff send messages.
	TellClient func(ctx context.Context, tx pgx.Tx, keys *personal.Keys, client uuid.UUID, kind string, values func(language string) map[string]string) (bool, error)
	// TellPhone sends one to somebody who is no client.
	TellPhone func(ctx context.Context, tx pgx.Tx, keys *personal.Keys, phone personal.Text, kind string, values map[string]string) error
	// CameBack hears of a payment whose whole money is back in the account.
	CameBack  func(ctx context.Context, tx pgx.Tx, c change.Record, payment uuid.UUID) error
	TellStaff func(ctx context.Context, tx pgx.Tx, keys *personal.Keys, may action.Name, offices []uuid.UUID, kind string, values map[string]string) error
}

// Join lets the counter count what clients sent away from another branch.
func (m *Module) Join() {
	m.Counter.Sent = func(ctx context.Context, q database.Querier, client uuid.UUID, currency string, on day.Date) (sum decimal.Decimal, err error) {
		return sum, q.QueryRow(ctx, `SELECT coalesce(sum(amount), 0)::numeric FROM payments.payment WHERE client_id = $1 AND business_date = $2 AND currency = $3
			AND office_id <> home_id AND channel = 'teller' AND state <> 'failed'`, client, on, currency).Scan(&sum)
	}
}

// SecretName is how the list of secrets calls that of a partner.
func SecretName(code string, test bool) string {
	if test {
		return "partner-" + code + "-test"
	}
	return "partner-" + code + "-live"
}

// SecretBase is its first place in the Vault.
func SecretBase(institution, code string, test bool) string {
	kind := "live"
	if test {
		kind = "test"
	}
	return "partner-" + institution + "/" + code + "-" + kind
}

// line is how the partner program reaches a partner.
func (m *Module) line(ctx context.Context, i *program.Institution, w partners.Way, test bool) (inside.PartnerLine, error) {
	place, err := m.Place(ctx, i.Pool)
	if err != nil {
		return inside.PartnerLine{}, err
	}
	n, code := w.Settings.Connection, w.Partner.Code
	address := n.LiveAddress
	if test {
		address = n.TestAddress
	}
	return inside.PartnerLine{Code: code, Secret: place(SecretName(code, test), SecretBase(i.Code, code, test)), Test: test, Type: string(n.Type), Address: address,
		SignIn: string(n.SignIn), KeyHeader: value(n.KeyHeader), TokenPath: value(n.TokenPath), WaitSeconds: n.WaitSeconds, Signed: n.Signed, HostKey: value(n.HostKey)}, nil
}

// leaves says whether a partner leaves files of this kind for us.
func leaves(s coreapi.PartnerSettings, kind coreapi.PartnerFileKind) bool {
	return slices.ContainsFunc(value(s.Connection.DailyFiles), func(f coreapi.PartnerDailyFile) bool { return f.Kind == kind })
}

// Fetch brings a file of the day that a partner left for us.
func (m *Module) Fetch(ctx context.Context, i *program.Institution, id uuid.UUID, kind coreapi.PartnerFileKind, on *day.Date) (name string, content []byte, err error) {
	w, err := partners.Of(ctx, i.Pool, id, 0)
	if err != nil {
		return "", nil, err
	}
	if w.Partner.State != coreapi.PartnerOn {
		return "", nil, problem("partner_off", w.Partner.Name+" does not work at the moment")
	}
	for _, f := range value(w.Settings.Connection.DailyFiles) {
		if f.Kind != kind {
			continue
		}
		if on == nil {
			today, err := organisation.BusinessDate(ctx, i.Pool)
			if err != nil {
				return "", nil, err
			}
			on = &today
		}
		at := strings.NewReplacer("{date}", on.String(), "{date_compact}", strings.ReplaceAll(on.String(), "-", "")).Replace(f.Path)
		line, err := m.line(ctx, i, w, false)
		if err != nil {
			return "", nil, err
		}
		got, err := inside.Ask[inside.PartnerFile](ctx, m.Partner, i, "POST", "/files", inside.PartnerFetch{Line: line, Path: at})
		switch {
		case err != nil:
			return "", nil, away(err)
		case got.Problem == "not_there":
			return "", nil, problem("file_not_there", w.Partner.Name+" did not leave the file "+at+" yet")
		case got.Problem != "":
			return "", nil, problem("partner_files_closed", "the server of "+w.Partner.Name+" did not let us in. The messages page and the secrets vault help to find out why")
		}
		return path.Base(at), got.Content, nil
	}
	return "", nil, problem("no_daily_file", "the settings of "+w.Partner.Name+" name no such file")
}

// talk asks the partner program to send one message.
func (m *Module) talk(ctx context.Context, i *program.Institution, w partners.Way, test bool, id uuid.UUID, s coreapi.PartnerService, moves bool, reference, amount string, values map[string]string) (r inside.PartnerResult, err error) {
	line, err := m.line(ctx, i, w, test)
	if err != nil {
		return r, err
	}
	n := w.Settings.Connection
	tries := 1
	if !moves {
		tries = n.CheckTries
	}
	ctx, cancel := context.WithTimeout(ctx, patience(w, tries))
	defer cancel()
	return inside.Ask[inside.PartnerResult](ctx, m.Partner, i, "POST", "/calls", inside.PartnerCall{ID: id, PartnerID: w.Partner.Id, Line: line, Service: told(s), MovesMoney: moves, Tries: tries, Reference: reference, Amount: amount, Values: values})
}

// told is a service as the partner program reads it.
func told(s coreapi.PartnerService) inside.PartnerService {
	out := inside.PartnerService{Service: string(s.Service), On: s.IsOn, Method: s.Method, Path: s.Path, AnswerPath: value(s.AnswerPath)}
	for _, f := range s.Fields {
		out.Fields = append(out.Fields, inside.PartnerField{Ours: string(value(f.Ours)), Fixed: f.Fixed, Theirs: f.Theirs, Change: string(value(f.Change)), Length: value(f.Length)})
	}
	for _, r := range s.Reads {
		out.Reads = append(out.Reads, inside.PartnerRead{What: string(r.What), Theirs: r.Theirs})
	}
	for _, a := range s.Answers {
		out.Answers = append(out.Answers, inside.PartnerAnswer{Theirs: a.Theirs, Result: string(a.Result), Why: value(a.Why)})
	}
	return out
}

func value[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}

func orNone(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}
