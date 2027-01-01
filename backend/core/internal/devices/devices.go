// Package devices keeps the phones of clients. A phone is known by a key that
// it made itself and never gives away. A client uses one phone at a time, and
// a new one needs more than a password, a code and a PIN.
package devices

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// Names in the audit trail.
const (
	Registration = "devices.registration"
	Phone        = "devices.phone"
	Alert        = "devices.alert"
	accessRecord = "devices.access"
	ruleRecord   = "devices.rule"
)

const looksAtAlerts action.Name = "devices.alert.look"

const (
	opened     = "devices.opened"
	webOpened  = "devices.web_opened"
	refusedNow = "devices.refused"
	visitAsked = "devices.visit"
	newPhone   = "devices.new_phone"
	blockedNow = "devices.blocked"
	secretNew  = "devices.secret_changed"
	alertMade  = "devices.alert_made"
	webChanged = "devices.web_changed"
)

func Actions() []action.Definition {
	see := []action.Name{"clients.client.view"}
	client := func(name action.Name, text string) action.Definition {
		return action.Definition{Name: name, Kind: action.Guest, Text: text}
	}
	return []action.Definition{
		{Name: "devices.registration.view", Kind: action.View, Text: "See the phones with which clients use the app", Needs: see},
		{Name: "devices.registration.block", Kind: action.Change, Check: action.Afterwards, Text: "Block the phone of a client at once", Needs: see},
		{Name: "devices.registration.open", Kind: action.Change, Text: "Open a blocked phone again", Needs: see},
		{Name: "devices.registration.decide", Kind: action.Change, Text: "Let the phone of a client in, or refuse it", Needs: see},
		{Name: "devices.access.reset", Kind: action.Change, Text: "Take the sign in of a client to the app away", Needs: append(see, "devices.registration.view")},
		{Name: "devices.phone.view", Kind: action.View, Text: "See the phones of all clients and their alerts", Needs: append(see, "organisation.office.view")},
		{Name: "devices.phone.number", Kind: action.View, Text: "See the whole number of a phone"},
		{Name: "devices.phone.block", Kind: action.Change, Text: "Block a phone for all its clients"},
		{Name: looksAtAlerts, Kind: action.Change, Text: "Say that an alert about a phone was looked at", Needs: []action.Name{"devices.phone.view"}},
		{Name: "devices.rule.view", Kind: action.View, Text: "See the rules for phones of clients"},
		{Name: "devices.rule.save", Kind: action.Change, Text: "Change the rules for phones of clients"},
		client("devices.own.register", "A client comes with a phone"),
		client("devices.own.answer", "A client answers about a new phone"),
		client("devices.own.end", "A client blocks or takes out a phone"),
		client("devices.own.secret", "A client chooses a PIN or password"),
		client("devices.own.language", "A client chooses the language of the messages"),
	}
}

func Messages() []messages.Kind {
	help := messages.Field{Name: "last4", Text: "Last signs of the number of the phone", Sample: "41B7"}
	model := messages.Field{Name: "model", Text: "Model of the phone", Sample: "Galaxy A15"}
	most := messages.Field{Name: "lower", Text: "The lower limit, empty when there is none", Sample: "Until 2027-01-04 at most ETB 5,000.00 can leave in one day."}
	client := func(kind, name, title, body string, fields ...messages.Field) messages.Kind {
		return messages.Kind{Kind: kind, Name: name, Group: "Client app", Class: inside.SecurityClass, Fields: fields, First: []string{inside.SMS}, Second: inside.Email, SecondAfter: 120, Title: title, Body: body}
	}
	return []messages.Kind{
		client(opened, "Phone opened", "Your app is open", "You can use the app on your [model] now. [lower] Not you? Call us at once.", model, most),
		client(webOpened, "Online banking opened", "Online banking is open", "You can use online banking now, with your username, your password and a code. [lower] Not you? Call us at once.", most),
		client(refusedNow, "Phone refused", "Your access was not opened", "We could not open the access for your [model]. Please bring your ID to a branch.", model),
		client(visitAsked, "Asked to come to a branch", "Please come to a branch", "To open the access for your [model], please bring your ID to a branch.", model),
		client(newPhone, "New phone wants to come in", "A new phone wants to use your account", "A [model] wants to use your account. Not you? Press \"No, stop it\" in the app on your phone, or call us at once.", model),
		client(blockedNow, "Phone blocked", "Your access was blocked", "Your [model] (number ends with [last4]) cannot use your account any more. Money still comes in. Not you? Call us.", model, help),
		client(secretNew, "PIN or password changed", "Your PIN or password was changed", "Your PIN or password for the app was changed on your [model]. Not you? Call us at once.", model),
		client(webChanged, "Codes for online banking changed", "Your codes were changed", "How you get your codes for online banking was changed. Not you? Call us at once."),
		{Kind: alertMade, Name: "Alert about a phone", Group: "Client app", Class: inside.SecurityClass, First: []string{inside.Email}, Title: "Look at a phone of a client",
			Fields: []messages.Field{help, {Name: "what", Text: "What happened", Sample: "Changed system"}}, Body: "[what], phone with the number that ends with [last4]. It is under Client phones."},
	}
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var (
	errState    = problem("phone_state", "this cannot be done with the phone as it is now")
	errPapers   = httpapi.Wrong("files", "phone_papers", "add a picture of the ID and one of the client")
	errClosed   = problem("phone_client_closed", "this client is not active, so the app cannot be used")
	errNoAccess = problem("phone_no_access", "this client does not use the app")
	errLower    = func(most, currency string, until string) error {
		return problem("phone_lower_limit", "from this phone at most "+currency+" "+most+" can leave in one day"+until)
	}
)

// no is an answer for the app. The app knows its words by the code.
func no(code, message string) error {
	return inside.Refusal{Status: http.StatusConflict, Code: code, Message: message}
}

var (
	noProof    = no("proof_wrong", "this is not signed by the phone, or too late")
	noKey      = no("key_wrong", "the key of a phone must be P-256")
	noFit      = no("details_wrong", "the account number, the names and the mobile number do not fit together")
	noJoint    = no("account_joint", "this account has more than one owner, so it cannot be used in the app")
	noCompany  = no("account_company", "an account of a company or a group cannot be used in the app")
	noMobile   = no("no_mobile", "the branch has no mobile number of this client")
	noName     = no("username_taken", "somebody else has this user name")
	noNameForm = no("username_form", "4 to 40 letters, digits, points or lines")
	noSignIn   = no("sign_in_wrong", "the user name or password is wrong, or locked for 30 minutes after 5 wrong tries")
	noTries    = no("too_many_tries", "too many wrong tries; wait an hour or come to a branch")
	noTry      = no("try_over", "this has ended; start again")
	noStep     = no("step_wrong", "this is not the next step")
	noCode     = no("code_wrong", "this code is wrong or too old")
	noCodes    = no("too_many_codes", "too many codes in one hour")
	noSMS      = no("sms_away", "no SMS can be sent at this moment")
	noPIN      = no("pin_wrong", "this PIN is wrong")
	noPINNow   = no("pin_locked", "the PIN is locked for 30 minutes after 5 wrong tries")
	noPINMore  = no("pin_must_change", "the PIN was locked three times; choose a new one")
	noEasyPIN  = no("pin_easy", "this PIN is easy to guess")
	noPINForm  = no("pin_form", "a PIN has 6 digits")
	noChoice   = no("proof_choice", "this proof cannot be chosen")
	noPictures = no("papers_wrong", "send three pictures: the front and the back of the ID, and your face")
	noPhone    = no("phone_unknown", "this phone is not registered for this client")
	noBlocked  = no("phone_blocked", "this phone is blocked; come to a branch with your ID")
	noReplaced = no("phone_replaced", "another phone is used now")
	noWaiting  = no("phone_waits", "this phone still waits for a proof")
	noSystem   = no("system_changed", "the system of this phone was changed, so the app cannot be used")
	noApp      = no("app_changed", "this app was changed; install it again from the store")
	noOldApp   = no("app_too_old", "this version of the app is too old; update it")
	noSession  = no("signed_out", "sign in again")
	noClosed   = no("client_closed", "this client is not active")
	noQuestion = no("question_over", "this question is not open any more")
)

// Module holds what this module needs of others.
type Module struct {
	Access   *access.Module
	Messages *messages.Module
	Files    files.Module
	// Tell sends a message to a client who has a phone, Those to staff who may
	// do an action.
	Tell  func(ctx context.Context, tx pgx.Tx, k *personal.Keys, client uuid.UUID, kind string, values func(string) map[string]string) (bool, error)
	Those func(ctx context.Context, tx pgx.Tx, k *personal.Keys, name action.Name, offices []uuid.UUID, kind string, values map[string]string) error
}

// Join puts the lower limit of a new phone before each payment, and takes the
// phones of clients along who move or are joined.
func (m *Module) Join(c *clients.Module, a *accounts.Module) {
	a.Checks = append(a.Checks, checkPayment)
	c.Moved = append(c.Moved, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, _ change.Record, client uuid.UUID, w clients.Way) error {
		_, err := tx.Exec(ctx, `UPDATE devices.registration SET office_id = $2 WHERE client_id = $1`, client, w.To)
		return err
	})
	c.Joined = append(c.Joined, joined)
}

// joined ends the app of a record that was a second one of the same client.
func joined(ctx context.Context, tx pgx.Tx, c change.Record, from, to uuid.UUID) error {
	list, err := read(ctx, tx, `WHERE r.client_id = $1 AND r.state IN ('started', 'waiting', 'active') FOR UPDATE OF r`, from)
	if err != nil {
		return err
	}
	for _, r := range list {
		state := coreapi.PhoneRemoved
		if r.State != coreapi.PhoneActive {
			state = coreapi.PhoneRefused
		}
		if err := end(ctx, tx, c, r, state, coreapi.EndJoined, nil); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `DELETE FROM devices.access WHERE client_id = $1`, from)
	if err == nil {
		err = forgetApp(ctx, tx, from)
	}
	if err == nil {
		_, err = tx.Exec(ctx, `UPDATE devices.registration SET client_id = $2 WHERE client_id = $1`, from, to)
	}
	return err
}

// The rules before anybody changed them.
func usual() coreapi.PhoneRule {
	return coreapi.PhoneRule{Clients: 3, DayMost: "5000", LowerDays: 3, ChangedSystem: coreapi.SystemLower, ChangedApp: coreapi.AppRefuse, OldestApp: "1", KeepMonths: 24}
}

func base(ctx context.Context, q database.Querier) (string, int32, error) {
	in, err := organisation.Institution(ctx, q)
	if err != nil {
		return "", 0, err
	}
	c, err := organisation.Currency(ctx, q, in.GroupCurrency)
	return in.GroupCurrency, int32(c.Decimals()), err
}

// Rule gives the rules for phones, the amount in the currency of the
// institution.
func Rule(ctx context.Context, q database.Querier) (coreapi.PhoneRule, error) {
	r := usual()
	var most decimal.Decimal
	err := q.QueryRow(ctx, `SELECT clients, branch_only, day_most::numeric, lower_days, changed_system, changed_app, oldest_app, keep_months, version FROM devices.rule`).
		Scan(&r.Clients, &r.BranchOnly, &most, &r.LowerDays, &r.ChangedSystem, &r.ChangedApp, &r.OldestApp, &r.KeepMonths, &r.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		most, err = decimal.RequireFromString(r.DayMost), nil
	}
	if err != nil {
		return r, err
	}
	currency, places, err := base(ctx, q)
	r.Currency, r.DayMost = &currency, most.StringFixed(places)
	return r, err
}

func SaveRule(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.PhoneRule) (int, error) {
	most, err := decimal.NewFromString(in.DayMost)
	if err != nil {
		return 0, httpapi.Wrong("day_most", "amount_wrong", "this is not an amount")
	}
	if _, places, err := base(ctx, tx); err != nil {
		return 0, err
	} else if !most.Equal(most.Round(places)) {
		return 0, httpapi.Wrong("day_most", "too_many_decimals", "this currency has fewer digits after the point")
	}
	return record.Save(ctx, tx, c, audit.Line{Record: ruleRecord}, in.Version, map[string]error{"rule_pkey": record.Changed}, func() (*map[string]any, error) {
		r, err := Rule(ctx, tx)
		if err != nil || r.Version == 0 {
			return nil, err
		}
		return &map[string]any{"name": "Rules for phones of clients", "clients": r.Clients, "branch_only": r.BranchOnly, "day_most": *r.Currency + " " + r.DayMost, "lower_days": r.LowerDays, "changed_system": r.ChangedSystem,
			"changed_app": r.ChangedApp, "oldest_app": r.OldestApp, "keep_months": r.KeepMonths}, nil
	}, func() error {
		return record.Write(ctx, tx, in.Version,
			`INSERT INTO devices.rule (clients, branch_only, day_most, lower_days, changed_system, changed_app, oldest_app, keep_months, change_id, version) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10 + 1)`,
			`UPDATE devices.rule SET clients = $1, branch_only = $2, day_most = $3, lower_days = $4, changed_system = $5, changed_app = $6, oldest_app = $7, keep_months = $8, change_id = $9, version = version + 1 WHERE version = $10`,
			in.Clients, in.BranchOnly, most, in.LowerDays, in.ChangedSystem, in.ChangedApp, in.OldestApp, in.KeepMonths, c.ID)
	})
}
