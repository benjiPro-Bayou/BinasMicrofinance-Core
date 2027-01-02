// Package access decides who somebody is and what they may do: users, their
// passwords, one-time codes, authenticator apps and sessions, and the roles
// with their rights in the role matrix.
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
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/live"
	"binascore.local/backend/platform/personal"
)

// Actions of this module for the role matrix.
func Actions() []action.Definition {
	list := []action.Definition{
		{Name: "access.user.view", Kind: action.View, Text: "See users"},
		{Name: "access.user.save", Kind: action.Change, Text: "Add or change a user", Needs: []action.Name{"organisation.office.view", "organisation.employee.view", "organisation.country.view"}},
		{Name: "access.user.give_roles", Kind: action.Change, Text: "Give a user roles", Needs: []action.Name{"access.matrix.view", "organisation.office.view"}},
		{Name: "access.user.change_phone", Kind: action.Change, Text: "Change the registered phone of a user"},
		{Name: "access.user.reset_password", Kind: action.Change, Text: "Send a user a code for a new password"},
		{Name: "access.user.unlock", Kind: action.Change, Text: "Unlock a user"},
		{Name: "access.user.unlink_app", Kind: action.Change, Text: "Unlink the authenticator app of a user"},
		{Name: "access.user.sign_out", Kind: action.Change, Check: action.Afterwards, Text: "Sign a user out everywhere"},
		{Name: "access.session.view", Kind: action.View, Text: "See who is signed in"},
		{Name: "access.session.end", Kind: action.Change, Check: action.Afterwards, Text: "End a session"},
		{Name: "access.matrix.view", Kind: action.View, Text: "See roles and rights"},
		{Name: "access.matrix.save", Kind: action.Change, Text: "Change the rights of roles"},
		{Name: "access.role.save", Kind: action.Change, Text: "Add or change a role", Needs: []action.Name{"access.matrix.view"}},
		{Name: "access.conflict.save", Kind: action.Change, Text: "Say which rights do not fit together", Needs: []action.Name{"access.matrix.view"}},
		{Name: "access.review.view", Kind: action.View, Text: "See the access review"},
		{Name: "access.review.start", Kind: action.Change, Text: "Start an access review"},
		{Name: "access.review.answer", Kind: action.Change, Check: action.Apart, Text: "Confirm or end the roles of users in the access review", Needs: []action.Name{"access.user.view", "organisation.office.view"}},
		{Name: "access.emergency.view", Kind: action.View, Text: "See emergency access"},
		{Name: "access.emergency.ask", Kind: action.Change, Check: action.Apart, Text: "Ask for emergency access, or end it", Needs: []action.Name{"access.user.view", "access.matrix.view"}},
		{Name: "access.emergency.agree", Kind: action.Change, Check: action.Apart, Text: "Agree to emergency access"},
		{Name: "access.system.view", Kind: action.View, Text: "See other systems and their keys"},
		{Name: "access.system.save", Kind: action.Change, Text: "Add or change another system", Needs: []action.Name{"organisation.office.view", "access.user.view"}},
		{Name: "access.system.add_key", Kind: action.Change, Text: "Give another system a key"},
		{Name: "access.system.stop_key", Kind: action.Change, Check: action.Afterwards, Text: "Stop a key of another system"},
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
	who, rows := messages.Field{Name: "user", Text: "User name", Sample: "abel.desta"}, messages.Field{Name: "rows", Text: "Number of rows", Sample: "6200"}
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
		code(JoinCode, "Code to open the app", "Client app", "Code for the app",
			"[code] is your code to open the app. It ends after 5 minutes. Never tell it to anybody, also not to our staff.", "482913"),
		code(NewPhoneCode, "Code for a new phone", "Client app", "Code for a new phone",
			"[code] lets a new phone into your account. It ends after 5 minutes. Not you? Tell it to nobody and call us at once.", "482913"),
		code(ForgotCode, "Code for a new PIN or password in the app", "Client app", "Code for a new PIN or password",
			"[code] is your code to choose a new PIN or password in the app. It ends after 5 minutes. Not you? Call us at once.", "482913"),
		code(AliasCode, "Code for an alias", "Client app", "Code for your alias",
			"[code] is your code. With it people can pay you with this phone number or email. It ends after 5 minutes. You did not ask for it? Tell it to nobody.", "482913"),
		code(WebCode, "Code to sign in to online banking", "Online banking", "Code for online banking",
			"[code] is your code to sign in to online banking. It ends after 5 minutes. Never tell it to anybody, also not to our staff.", "482913"),
		code(WebPayCode, "Code for a payment or change in online banking", "Online banking", "Code for a payment",
			"[code] is your code for a payment or a change in online banking. It ends after 5 minutes. You do not pay or change anything now? Tell it to nobody and call us at once.", "482913"),
		security(newDevice, "New phone or browser used", "New sign in",
			"Your account was used on a new phone or browser on [time]. Not you? Tell your administrator at once."),
		security(passwordChanged, "Password, code or PIN changed", "Your sign in was changed",
			"Your password, code app or PIN was changed on [time]. Not you? Tell your administrator at once."),
		security(phoneChanged, "Registered phone changed", "Your phone number was changed",
			"The phone number for your sign in codes was changed on [time]. Not you? Tell your administrator at once."),
		alert(userLocked, "User locked", "A user is locked", "[user] is locked after too many wrong passwords or codes on [time].", who),
		alert(administratorAdded, "Administrator added", "New administrator", "[user] became an administrator on [time].", who),
		alert(emergencyAsked, "Emergency access asked", "Emergency access asked", "Somebody asks for emergency access for [user] on [time]. Two people must agree. Look at it in the office portal.", who),
		alert(emergencyStarted, "Emergency access started", "Emergency access started", "Emergency access for [user] started on [time]. Everything done with it is in the audit trail.", who),
		alert(reviewStarted, "Access review started", "Confirm the roles of your people", "An access review started. Roles that nobody confirms end after [time]. Answer in the office portal, under Access review."),
		alert(keyEnds, "Key of another system ends", "A key ends soon", "A key of [system] ends after [time]. Without a new one that system stops working. Look at it in the office portal, under System and Other systems.",
			messages.Field{Name: "system", Text: "Name of the system", Sample: "Payroll (system)"}),
		alert(secretDue, "Password or key needs a change", "Change a password or key", "[secret]: the day for a new one is [time]. Change it in the office portal, under Security and Secrets vault.",
			messages.Field{Name: "secret", Text: "Name of the password or key", Sample: "Key of the SMS company"}),
		alert(vaultAway, "Secrets vault away", "The secrets vault does not answer", "The secrets vault does not answer since [time]. Payments stop soon."),
		alert(auditChanged, "Audit trail changed", "The audit trail was changed", "The check of the audit trail on [time] found records that somebody changed or removed."),
		alert(largeExport, "Large file taken out", "A large file left the system", "[user] took a file with [rows] rows out on [time]. Which one is in the office portal, under Reports, Made and exported, or in the audit trail.", who, rows),
		alert(jobFailed, "Job stopped", "A job stopped", "A job stopped on [time] and needs a person. While the day end waits, the business date stays. Look at it in the office portal, under System and Jobs."),
		alert(reportFailed, "Report by time failed", "A report was not sent", "[report], due on [time], could not be made after three tries. Who waits for it and why is in the office portal, under Reports, Sent by time.",
			messages.Field{Name: "report", Text: "Name of the report", Sample: "Trial balance"}),
	}
}

const (
	newDevice          = "access.new_device"
	passwordChanged    = "access.password_changed"
	phoneChanged       = "access.phone_changed"
	userLocked         = "access.user_locked"
	administratorAdded = "access.administrator_added"
	emergencyAsked     = "access.emergency_asked"
	emergencyStarted   = "access.emergency_started"
	reviewStarted      = "access.review_started"
	keyEnds            = "access.key_ends"
	secretDue          = "access.secret_due"
	vaultAway          = "access.vault_away"
	jobFailed          = "access.job_failed"
	largeExport        = "access.large_export"
	reportFailed       = "access.report_failed"
	auditChanged       = "access.audit_changed"
)

const phonePlace, appPlace = "access.user_account.phone", "access.proof.app"

// Module holds what the servers of this program keep in memory. Everything
// that decides something is in the database.
type Module struct {
	messages  *messages.Module
	catalogue *action.Catalogue
	givers    map[action.Name][]action.Name
	hashing   hashing
	sending   sync.WaitGroup // codes on their way after the answer

	mu    sync.Mutex
	known map[string]rules
	asked map[uuid.UUID]window
}

func New(m *messages.Module, c *action.Catalogue) *Module {
	return &Module{messages: m, catalogue: c, givers: givers(c), hashing: make(hashing, max(2, runtime.NumCPU())), known: map[string]rules{}, asked: map[uuid.UUID]window{}}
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
	Key    string // of another system, instead of a session
	Field  bool   // the field app, which has its own entry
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
	errSystem     = problem(http.StatusConflict, "another_system", "this is another system and not a person")
	errKey        = problem(http.StatusUnauthorized, "key_wrong", "this key is wrong, stopped or over")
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
	r, err := readRules(ctx, tx)
	if err != nil {
		return err
	}
	list, err := accounts(ctx, tx, r.today(), `u.status = 'active' AND u.id <> $2 AND u.id IN (SELECT user_id FROM access.administrator)`, about)
	if err != nil {
		return err
	}
	for _, a := range list {
		if !a.Administrator {
			continue
		}
		if err := m.tell(ctx, tx, keys, a, kind, values); err != nil {
			return err
		}
	}
	return nil
}

// tellThose tells everybody who can use an action today, at most as many as
// read it with profit.
func (m *Module) tellThose(ctx context.Context, tx pgx.Tx, keys *personal.Keys, r rules, name action.Name, but uuid.UUID, at []uuid.UUID, kind string, values map[string]string) error {
	list, err := accounts(ctx, tx, r.today(), `u.status = 'active' AND p.password IS NOT NULL AND u.id <> $2 AND ($5::uuid[] IS NULL OR u.office_id = ANY($5)) AND u.id IN (
		SELECT user_id FROM access.held WHERE action = $3 AND (level IN ('make', 'both') OR $4) AND role_id IS NOT NULL
			AND $1::date BETWEEN starts_on AND coalesce(ends_on, 'infinity'))
		ORDER BY u.id LIMIT 2000`, but, name, m.kind(name) == action.View, at)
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

// TellThose sends a message to everybody who may do an action.
func (m *Module) TellThose(ctx context.Context, tx pgx.Tx, keys *personal.Keys, name action.Name, kind string, values map[string]string) error {
	r, err := readRules(ctx, tx)
	if err != nil {
		return err
	}
	return m.tellThose(ctx, tx, keys, r, name, uuid.Nil, nil, kind, values)
}

func (m *Module) kind(name action.Name) action.Kind {
	d, _ := m.catalogue.Find(name)
	return d.Kind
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
	Strong             bool // decides about access or approves: more is asked before somebody helps with the sign in
	NeedsApp           bool // of the own or because of a role
	Works              bool // today
	Password           string
	PasswordSet        *time.Time
	App, AppWaiting    []byte
	AppLinked          *time.Time
	AppStep            int64
	Wrong              int
	LockedUntil        *time.Time
	RecoveryMade, Left int
	Other              *otherSystem // nothing for a person
}

func (a account) name() string { return a.FirstName + " " + a.LastName }

func (a account) system() bool { return a.Other != nil }

func (a account) locked() bool { return a.LockedUntil != nil && a.LockedUntil.After(time.Now()) }

func (a account) by() string {
	if a.App != nil {
		return "app"
	}
	return "sms"
}

// accounts finds users as they are on a day, which is $1 in the condition.
func accounts(ctx context.Context, q database.Querier, today day.Date, where string, args ...any) ([]account, error) {
	rows, err := q.Query(ctx, `
		SELECT u.id, u.username, u.first_name, u.last_name, u.email, u.office_id, u.language, u.phone, u.phone_changed_at,
			EXISTS (SELECT FROM access.administrator a WHERE a.user_id = u.id AND $1::date BETWEEN a.starts_on AND coalesce(a.ends_on, 'infinity')),
			EXISTS (SELECT FROM access.held h WHERE h.user_id = u.id AND h.role_id IS NOT NULL
				AND (h.level IN ('check', 'both') OR h.level = 'make' AND h.action LIKE 'access.%')),
			u.needs_app OR EXISTS (SELECT FROM access.held h WHERE h.user_id = u.id AND h.needs_app AND $1::date BETWEEN h.starts_on AND coalesce(h.ends_on, 'infinity')),
			u.status = 'active' AND $1::date BETWEEN u.starts_on AND coalesce(u.ends_on, 'infinity'), coalesce(p.password, ''), p.password_set_at,
			p.app, p.app_waiting, p.app_linked_at, p.app_step, p.wrong, p.locked_until,
			(SELECT count(*) FROM access.recovery_code r WHERE r.user_id = u.id),
			(SELECT count(*) FROM access.recovery_code r WHERE r.user_id = u.id AND r.used_at IS NULL),
			CASE WHEN s.user_id IS NOT NULL THEN jsonb_build_object('responsible', s.responsible_id, 'networks', s.networks, 'requests', s.requests_a_minute) END
		FROM access.user_account u JOIN access.proof p ON p.user_id = u.id LEFT JOIN access.system s ON s.user_id = u.id WHERE `+where, append([]any{today}, args...)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (a account, err error) {
		err = r.Scan(&a.ID, &a.Username, &a.FirstName, &a.LastName, &a.Email, &a.Office, &a.Language, &a.Phone, &a.PhoneChanged, &a.Administrator,
			&a.Strong, &a.NeedsApp, &a.Works, &a.Password, &a.PasswordSet, &a.App, &a.AppWaiting, &a.AppLinked, &a.AppStep, &a.Wrong,
			&a.LockedUntil, &a.RecoveryMade, &a.Left, &a.Other)
		return a, err
	})
}

// one gives an account, or false when there is none.
func one(ctx context.Context, q database.Querier, today day.Date, where string, arg any) (account, bool, error) {
	list, err := accounts(ctx, q, today, where, arg)
	if err != nil || len(list) == 0 {
		return account{}, false, err
	}
	return list[0], true, nil
}
