// Package access decides who somebody is and what they may do: users, their
// passwords, one-time codes, authenticator apps and sessions. Which role may
// do what comes with piece 1G; until then only an administrator may do more
// than look after the own account.
package access

import (
	"context"
	"net/http"
	"runtime"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/live"
	"binascore.local/backend/platform/personal"
)

// Actions of this module for the role matrix.
func Actions() []action.Definition {
	list := []action.Definition{
		{Name: "access.user.view", Kind: action.View, Text: "See users"},
		{Name: "access.user.save", Kind: action.Change, Text: "Add or change a user"},
		{Name: "access.user.change_phone", Kind: action.Change, Text: "Change the registered phone of a user"},
		{Name: "access.user.reset_password", Kind: action.Change, Text: "Send a user a code for a new password"},
		{Name: "access.user.unlock", Kind: action.Change, Text: "Unlock a user"},
		{Name: "access.user.unlink_app", Kind: action.Change, Text: "Unlink the authenticator app of a user"},
		{Name: "access.user.sign_out", Kind: action.Change, Text: "Sign a user out everywhere"},
		{Name: "access.session.view", Kind: action.View, Text: "See who is signed in"},
		{Name: "access.session.end", Kind: action.Change, Text: "End a session"},
		{Name: "access.setting.view", Kind: action.View, Text: "See the rules for signing in"},
		{Name: "access.setting.save", Kind: action.Change, Text: "Change the rules for signing in"},
	}
	for name, text := range map[action.Name]string{
		"access.sign_in.start": "Sign in with a password", "access.sign_in.prove": "Sign in with a code", "access.sign_in.send": "Send the code again",
		"access.password.forgotten": "Ask for a code for a new password", "access.password.choose": "Choose a new password with a code",
	} {
		list = append(list, action.Definition{Name: name, Kind: action.Guest, Text: text})
	}
	for name, text := range map[action.Name]string{
		"access.own.view": "See the own account", "access.own.sign_out": "Sign out", "access.own.send_code": "Ask for a code",
		"access.own.change_password": "Change the own password", "access.own.start_app": "Start to link an authenticator app",
		"access.own.link_app": "Link an authenticator app", "access.own.unlink_app": "Go back to codes by SMS",
		"access.own.make_recovery_codes": "Make recovery codes", "access.own.list_notices": "See the own notifications",
		"access.own.read_notices": "Mark notifications as read",
	} {
		list = append(list, action.Definition{Name: name, Kind: action.Own, Text: text})
	}
	return list
}

// Messages are the messages of this module with their first texts.
func Messages() []messages.Kind {
	moment := messages.Field{Name: "time", Text: "Day and time", Sample: "24 Dec 2026, 09:41"}
	who := messages.Field{Name: "user", Text: "User name", Sample: "abel.desta"}
	code := func(kind, name, group, title, body string, digits string) messages.Kind {
		return messages.Kind{Kind: kind, Name: name, Group: group, Class: inside.CodeClass,
			Fields: []messages.Field{{Name: "code", Text: "The code", Sample: digits}},
			First:  []string{inside.SMS}, Second: inside.SMSSecond, SecondAfter: 30, Title: title, Body: body}
	}
	security := func(kind, name, title, body string) messages.Kind {
		return messages.Kind{Kind: kind, Name: name, Group: "Security", Class: inside.SecurityClass, Fields: []messages.Field{moment},
			First: []string{inside.SMS}, Second: inside.Email, SecondAfter: 120, Title: title, Body: body}
	}
	alert := func(kind, name, title, body string, fields ...messages.Field) messages.Kind {
		return messages.Kind{Kind: kind, Name: name, Group: "Alert for administrators", Class: inside.SecurityClass, Fields: append(fields, moment),
			First: []string{inside.Email}, Second: inside.SMS, SecondAfter: 60, Title: title, Body: body}
	}
	return []messages.Kind{
		code(SignInCode, "Sign in code", "Sign in", "Sign in code",
			"[code] is your code to sign in. It ends after 5 minutes. Never tell it to anybody, also not to our staff.", "482913"),
		code(ConfirmCode, "Code for a change of the own account", "Sign in", "Code for a change",
			"[code] is your code to change your sign in. It ends after 5 minutes. Not you? Tell your administrator at once.", "482913"),
		code(ResetCode, "Code for a new password", "Sign in", "New password",
			"[code] is your code to choose a new password on the sign in page. It ends soon. Never tell it to anybody.", "48291356"),
		code(FirstCode, "Code from an administrator", "Sign in", "Choose your password",
			"[code] is your code to choose your password on the sign in page. Never tell it to anybody.", "48291356"),
		security(newDevice, "New phone or browser used", "New sign in",
			"Your account was used on a new phone or browser on [time]. Not you? Tell your administrator at once."),
		security(passwordChanged, "Password, code or PIN changed", "Your sign in was changed",
			"Your password, code app or PIN was changed on [time]. Not you? Tell your administrator at once."),
		security(phoneChanged, "Registered phone changed", "Your phone number was changed",
			"The phone number for your sign in codes was changed on [time]. Not you? Tell your administrator at once."),
		alert(userLocked, "User locked", "A user is locked", "[user] is locked after too many wrong passwords or codes on [time].", who),
		alert(administratorAdded, "Administrator added", "New administrator", "[user] became an administrator on [time].", who),
		alert(vaultAway, "Secrets vault away", "The secrets vault does not answer", "The secrets vault does not answer since [time]. Payments stop soon."),
		alert(auditChanged, "Audit trail changed", "The audit trail was changed", "The check of the audit trail on [time] found records that somebody changed or removed."),
	}
}

const (
	newDevice          = "access.new_device"
	passwordChanged    = "access.password_changed"
	phoneChanged       = "access.phone_changed"
	userLocked         = "access.user_locked"
	administratorAdded = "access.administrator_added"
	vaultAway          = "access.vault_away"
	auditChanged       = "access.audit_changed"
)

const phonePlace, appPlace = "access.user_account.phone", "access.proof.app"

// Module holds what the servers of this program keep in memory. Everything
// that decides something is in the database.
type Module struct {
	messages *messages.Module
	hashing  hashing
	sending  sync.WaitGroup // codes on their way after the answer

	mu    sync.Mutex
	known map[string]rules
	asked map[uuid.UUID]window
}

func New(m *messages.Module) *Module {
	return &Module{messages: m, hashing: make(hashing, max(2, runtime.NumCPU())), known: map[string]rules{}, asked: map[uuid.UUID]window{}}
}

// Close waits for the codes that are still on their way.
func (m *Module) Close() { m.sending.Wait() }

type window struct {
	minute int64
	count  int
}

// tooMany counts the requests of a user in this minute, on this server.
func (m *Module) tooMany(user uuid.UUID, limit int) bool {
	minute := time.Now().Unix() / 60
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.asked) > 20_000 {
		for id, w := range m.asked {
			if w.minute != minute {
				delete(m.asked, id)
			}
		}
	}
	w := m.asked[user]
	if w.minute != minute {
		w = window{minute: minute}
	}
	w.count++
	m.asked[user] = w
	return w.count > limit
}

// Visitor is where a request comes from.
type Visitor struct {
	Origin string // network address
	Device string // browser and system, in words
	Token  string // of the session
	Known  string // the secret of this browser, kept for a year
}

func problem(status int, code, message string) httpapi.Problem {
	return httpapi.Problem{Status: status, Code: code, Message: message}
}

var (
	errSignIn     = problem(http.StatusUnauthorized, "sign_in_wrong", "the user name or the password is wrong")
	errCode       = httpapi.Problem{Status: http.StatusUnprocessableEntity, Code: "code_wrong", Message: "this code is wrong, old or used", Field: "code"}
	errLocked     = problem(http.StatusForbidden, "user_locked", "too many wrong tries; wait or ask an administrator")
	errEnded      = problem(http.StatusForbidden, "access_ended", "this access is switched off or not started")
	errNetwork    = problem(http.StatusForbidden, "network_not_allowed", "the portals open only from the network of the institution")
	errTries      = problem(http.StatusTooManyRequests, "too_many_tries", "too many wrong tries from this address; wait a minute")
	errRequests   = problem(http.StatusTooManyRequests, "too_many_requests", "too many requests; wait a minute")
	errManyCodes  = problem(http.StatusTooManyRequests, "too_many_codes", "too many codes in one hour")
	errNotSent    = problem(http.StatusServiceUnavailable, "code_not_sent", "no SMS company took the code; use a recovery code or try later")
	errNotAllowed = problem(http.StatusForbidden, "not_allowed", "this needs another right")
	errSelf       = problem(http.StatusConflict, "own_access", "somebody else must do this for you")
)

// tell sends a message to one user and puts it into the inbox of the portal.
func (m *Module) tell(ctx context.Context, tx pgx.Tx, keys *personal.Keys, a account, kind string, values map[string]string) error {
	phone, err := keys.Open(ctx, phonePlace, a.ID.String(), a.Phone)
	if err != nil {
		return err
	}
	to := messages.To{Phone: phone, Email: personal.New(a.Email), Language: a.Language}
	if _, err := m.messages.Send(ctx, tx, keys, kind, to, values); err != nil {
		return err
	}
	if err := m.messages.Notify(ctx, tx, a.ID, a.Language, kind, values); err != nil {
		return err
	}
	return live.Tell(ctx, tx, a.ID, "notices")
}

// alert tells every administrator but the one it is about.
func (m *Module) alert(ctx context.Context, tx pgx.Tx, keys *personal.Keys, about uuid.UUID, kind string, values map[string]string) error {
	list, err := accounts(ctx, tx, `u.administrator AND u.status = 'active' AND u.id <> $1`, about)
	if err != nil {
		return err
	}
	for _, a := range list {
		if err := m.tell(ctx, tx, keys, a, kind, values); err != nil {
			return err
		}
	}
	return nil
}

// account is a user with what proves who it is. Everything stays sealed.
type account struct {
	ID                 uuid.UUID
	Username           string
	FirstName          string
	LastName           string
	Email              string
	Office             uuid.UUID
	Language           string
	Phone              []byte
	PhoneChanged       *time.Time
	Administrator      bool
	NeedsApp           bool
	Works              func(rules) bool
	Password           string
	PasswordSet        *time.Time
	App, AppWaiting    []byte
	AppLinked          *time.Time
	AppStep            int64
	Wrong              int
	LockedUntil        *time.Time
	RecoveryMade, Left int
}

func (a account) name() string { return a.FirstName + " " + a.LastName }

func (a account) locked() bool { return a.LockedUntil != nil && a.LockedUntil.After(time.Now()) }

func (a account) by() string {
	if a.App != nil {
		return "app"
	}
	return "sms"
}

func accounts(ctx context.Context, q database.Querier, where string, args ...any) ([]account, error) {
	rows, err := q.Query(ctx, `
		SELECT u.id, u.username, u.first_name, u.last_name, u.email, u.office_id, u.language, u.phone, u.phone_changed_at, u.administrator,
			u.needs_app, u.status, u.starts_on::text, coalesce(u.ends_on::text, '9999-12-31'), coalesce(p.password, ''), p.password_set_at,
			p.app, p.app_waiting, p.app_linked_at, p.app_step, p.wrong, p.locked_until,
			(SELECT count(*) FROM access.recovery_code r WHERE r.user_id = u.id),
			(SELECT count(*) FROM access.recovery_code r WHERE r.user_id = u.id AND r.used_at IS NULL)
		FROM access.user_account u JOIN access.proof p ON p.user_id = u.id WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (a account, err error) {
		var status, starts, ends string
		err = r.Scan(&a.ID, &a.Username, &a.FirstName, &a.LastName, &a.Email, &a.Office, &a.Language, &a.Phone, &a.PhoneChanged, &a.Administrator,
			&a.NeedsApp, &status, &starts, &ends, &a.Password, &a.PasswordSet, &a.App, &a.AppWaiting, &a.AppLinked, &a.AppStep, &a.Wrong,
			&a.LockedUntil, &a.RecoveryMade, &a.Left)
		a.Works = func(r rules) bool {
			today := r.today().String()
			return status == "active" && starts <= today && today <= ends
		}
		return a, err
	})
}

// one gives an account, or false when there is none.
func one(ctx context.Context, q database.Querier, where string, arg any) (account, bool, error) {
	list, err := accounts(ctx, q, where, arg)
	if err != nil || len(list) == 0 {
		return account{}, false, err
	}
	return list[0], true, nil
}
