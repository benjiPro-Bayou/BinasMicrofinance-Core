package access

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

const (
	userFrom = ` FROM access.user_account u JOIN access.proof p ON p.user_id = u.id `
	// userState needs today as the first argument.
	userState = `CASE WHEN u.status = 'disabled' OR $1::date NOT BETWEEN u.starts_on AND coalesce(u.ends_on, 'infinity') THEN 'disabled'
		WHEN p.locked_until > clock_timestamp() THEN 'locked' WHEN p.password IS NULL THEN 'new' ELSE 'active' END`
	userWhere = ` WHERE u.kind = 'person' AND NOT EXISTS (SELECT FROM unnest($2::text[]) w WHERE position(w IN lower(u.first_name || ' ' || u.last_name || ' ' || u.username)) = 0)
		AND ($3::uuid[] IS NULL OR u.office_id = ANY($3)) AND ($4::text IS NULL OR ` + userState + ` = $4)
		AND ($5::uuid[] IS NULL OR u.office_id = ANY($5))
		AND ($6::uuid IS NULL OR EXISTS (SELECT FROM access.user_role a WHERE a.user_id = u.id AND a.role_id = $6 AND coalesce(a.ends_on, 'infinity') >= $1::date))`
)

func Users(ctx context.Context, q database.Querier, p coreapi.ListUsersParams) (coreapi.UserList, error) {
	none := coreapi.UserList{}
	name, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return none, err
	}
	below, err := officesBelow(ctx, q, p.Below)
	if err != nil {
		return none, err
	}
	r, err := readRules(ctx, q)
	if err != nil {
		return none, err
	}
	args := []any{r.today(), listing.Words(p.Search), below, p.State, reach.List(ctx), p.Role}
	limit := listing.Limit(p.Limit)
	rows, err := q.Query(ctx, `
		SELECT u.id, u.version, u.username, u.first_name || ' ' || u.last_name, u.office_id, `+userState+`,
			CASE WHEN p.app IS NULL THEN 'sms' ELSE 'app' END, p.signed_in_at`+userFrom+userWhere+`
			AND ($7::uuid IS NULL OR (lower(u.first_name || ' ' || u.last_name), u.id) > ($8, $7))
		ORDER BY lower(u.first_name || ' ' || u.last_name), u.id LIMIT $9`, append(args, after, name, limit+1)...)
	if err != nil {
		return none, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (u coreapi.User, err error) {
		return u, r.Scan(&u.Id, &u.Version, &u.Username, &u.Name, &u.Office.Id, &u.State, &u.By, &u.LastSignIn)
	})
	if err != nil {
		return none, err
	}
	answer := coreapi.UserList{Items: list}
	if len(list) > limit {
		answer.Items = list[:limit]
		last := list[limit-1]
		answer.Next = listing.Cursor{Sort: strings.ToLower(last.Name), ID: last.Id}.Text()
	}
	ids := make([]uuid.UUID, len(answer.Items))
	for n, u := range answer.Items {
		ids[n] = u.Id
	}
	names, err := roleNames(ctx, q, r.today(), ids)
	if err != nil {
		return none, err
	}
	for n := range answer.Items {
		answer.Items[n].Roles = append([]string{}, names[answer.Items[n].Id]...)
	}
	if err := nameOffices(ctx, q, answer.Items, func(u *coreapi.User) *coreapi.Named { return &u.Office }); err != nil {
		return none, err
	}
	return answer, q.QueryRow(ctx, `SELECT count(*) FROM (SELECT`+userFrom+userWhere+` LIMIT $7) x`, append(args, listing.MostCounted)...).Scan(&answer.Count)
}

func tries(ctx context.Context, q database.Querier, user uuid.UUID, limit int, and string, args ...any) ([]coreapi.SignInTry, error) {
	rows, err := q.Query(ctx, `SELECT at, origin, device, result FROM access.sign_in_try WHERE user_id = $1 `+and+` ORDER BY id DESC LIMIT $2`,
		append([]any{user, limit}, args...)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (t coreapi.SignInTry, err error) {
		return t, r.Scan(&t.At, &t.Origin, &t.Device, &t.Result)
	})
}

// saved is a user as the form and the audit trail know it.
type saved struct {
	Version     int     `json:"version"`
	Username    string  `json:"username"`
	FirstName   string  `json:"first_name"`
	LastName    string  `json:"last_name"`
	Email       string  `json:"email"`
	Office      string  `json:"office_id"`
	Employee    *string `json:"employee_id,omitempty"`
	Language    string  `json:"language"`
	Phone       string  `json:"phone,omitempty"` // the last digits only, for who checks a change
	PhoneSealed string  `json:"phone_sealed"`
	NeedsApp    bool    `json:"needs_app"`
	StartsOn    string  `json:"starts_on"`
	EndsOn      *string `json:"ends_on,omitempty"`
	Status      string  `json:"status"`
}

func readUser(ctx context.Context, q database.Querier, id uuid.UUID) (*saved, error) {
	var s saved
	var phone []byte
	err := q.QueryRow(ctx, `
		SELECT version, username, first_name, last_name, email, office_id::text, employee_id::text, language, phone, needs_app,
			starts_on::text, ends_on::text, status FROM access.user_account WHERE id = $1`, id).
		Scan(&s.Version, &s.Username, &s.FirstName, &s.LastName, &s.Email, &s.Office, &s.Employee, &s.Language, &phone, &s.NeedsApp,
			&s.StartsOn, &s.EndsOn, &s.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	s.PhoneSealed = base64.StdEncoding.EncodeToString(phone)
	return &s, err
}

// savedUser adds the end of the phone number to what the audit trail keeps.
func savedUser(ctx context.Context, q database.Querier, keys *personal.Keys, id uuid.UUID) (*saved, error) {
	s, err := readUser(ctx, q, id)
	if s == nil || err != nil {
		return nil, err
	}
	sealed, err := base64.StdEncoding.DecodeString(s.PhoneSealed)
	if err != nil {
		return nil, err
	}
	phone, err := keys.Open(ctx, phonePlace, id.String(), sealed)
	s.Phone = phone.String()
	return s, err
}

func User(ctx context.Context, i *program.Institution, id uuid.UUID) (coreapi.UserFull, error) {
	var u coreapi.UserFull
	r, err := readRules(ctx, i.Pool)
	if err != nil {
		return u, err
	}
	keys, err := i.Keys(ctx)
	if err != nil {
		return u, err
	}
	var phone []byte
	var employee *uuid.UUID
	var kind string
	err = i.Pool.QueryRow(ctx, `
		SELECT u.kind, u.id, u.version, u.username, u.first_name, u.last_name, u.email, u.office_id, u.employee_id, u.language, u.phone,
			u.needs_app, u.starts_on, u.ends_on, u.status, `+userState+`, p.locked_until, p.app_linked_at,
			(SELECT count(*) FROM access.recovery_code c WHERE c.user_id = u.id AND c.used_at IS NULL)`+userFrom+`WHERE u.id = $2`, r.today(), id).
		Scan(&kind, &u.Id, &u.Version, &u.Username, &u.FirstName, &u.LastName, &u.Email, &u.Office.Id, &employee, &u.Language, &phone,
			&u.NeedsApp, &u.StartsOn, &u.EndsOn, &u.Status, &u.State, &u.LockedUntil, &u.AppLinkedAt, &u.RecoveryLeft)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, record.NotFound
	}
	if err != nil {
		return u, err
	}
	if err := reach.Check(ctx, u.Office.Id); err != nil {
		return coreapi.UserFull{}, err
	}
	if kind == "system" {
		return coreapi.UserFull{}, errSystem
	}
	if u.State != coreapi.UserStateLocked {
		u.LockedUntil = nil
	}
	number, err := keys.Open(ctx, phonePlace, id.String(), phone)
	if err != nil {
		return u, err
	}
	u.Phone = number.String()
	if employee != nil {
		name, err := organisation.EmployeeName(ctx, i.Pool, *employee)
		if err != nil {
			return u, err
		}
		u.Employee = &coreapi.Named{Id: *employee, Name: name}
	}
	names, err := organisation.OfficeNames(ctx, i.Pool, []uuid.UUID{u.Office.Id})
	if err != nil {
		return u, err
	}
	u.Office.Name = names[u.Office.Id]
	roles, err := userRoles(ctx, i.Pool, r.today(), []uuid.UUID{id})
	if err != nil {
		return u, err
	}
	u.Roles = append([]coreapi.UserRole{}, roles[id]...)
	u.Tries, err = tries(ctx, i.Pool, id, 20, "")
	return u, err
}

var userName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,38}[a-z0-9]$`)

// Save adds or changes a user. The registered phone changes on its own.
func (m *Module) Save(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, id uuid.UUID, in coreapi.UserInput) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	in.Username = cleanName(in.Username)
	if !userName.MatchString(in.Username) {
		return 0, httpapi.Wrong("username", "username_form", "3 to 40 small letters, digits, points or lines")
	}
	if err := record.Texts(map[string]*string{"first_name": &in.FirstName, "last_name": &in.LastName}); err != nil {
		return 0, err
	}
	email := ""
	if in.Email != nil {
		email = strings.TrimSpace(*in.Email)
	}
	if a, err := mail.ParseAddress(email); email != "" && (err != nil || a.Address != email) {
		return 0, httpapi.Wrong("email", "email_wrong", "this is not an email address")
	}
	languages, language, _, err := organisation.Languages(ctx, tx)
	if err != nil {
		return 0, err
	}
	if in.Language != nil {
		language = *in.Language
	}
	if !slices.ContainsFunc(languages, func(l coreapi.Language) bool { return l.Code == language }) {
		return 0, httpapi.Wrong("language", "language_unknown", "no active country uses this language")
	}
	if in.EndsOn != nil && in.EndsOn.String() < in.StartsOn.String() {
		return 0, httpapi.Wrong("ends_on", "date_order", "the last day is before the first")
	}
	before, err := readUser(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	r, err := readRules(ctx, tx)
	if err != nil {
		return 0, err
	}
	if before != nil {
		a, _, err := one(ctx, tx, r.today(), `u.id = $2`, id)
		if err != nil {
			return 0, err
		}
		if a.system() {
			return 0, errSystem
		}
		if err := reach.Check(ctx, a.Office); err != nil {
			return 0, err
		}
		if c.Actor.ID != id {
			if err := mayTouch(ctx, tx, r.today(), c.Actor, a); err != nil {
				return 0, err
			}
		}
	}
	if before != nil && c.Actor.ID == id {
		return 0, errSelf
	}
	if before != nil && before.Username != in.Username {
		return 0, httpapi.Wrong("username", "username_stays", "a user name stays as it is")
	}
	// Only what is new is checked, so somebody of a closed office can still be
	// switched off.
	if before == nil || before.Office != in.OfficeId.String() {
		if err := organisation.OpenOffice(ctx, tx, "office_id", in.OfficeId); err != nil {
			return 0, err
		}
	}
	if in.EmployeeId != nil && (before == nil || before.Employee == nil || *before.Employee != in.EmployeeId.String()) {
		if name, err := organisation.EmployeeName(ctx, tx, *in.EmployeeId); err != nil {
			return 0, err
		} else if name == "" {
			return 0, httpapi.Wrong("employee_id", "employee_unknown", "this member of staff does not exist")
		}
	}
	var phone []byte
	if before == nil {
		if phone, err = sealPhone(ctx, tx, keys, id, in.Phone); err != nil {
			return 0, err
		}
	} else if in.Phone != nil {
		return 0, httpapi.Wrong("phone", "phone_apart", "the registered phone changes on its own")
	}
	version := 0
	save := func() (err error) {
		version, err = record.Save(ctx, tx, c, audit.Line{Record: "access.user_account", ID: id, Office: in.OfficeId}, in.Version, map[string]error{
			"user_account_pkey":            record.Changed,
			"user_account_username_key":    httpapi.Wrong("username", "username_taken", "somebody has this user name"),
			"user_account_employee_id_key": httpapi.Wrong("employee_id", "employee_taken", "this member of staff has a user"),
		}, func() (*saved, error) { return savedUser(ctx, tx, keys, id) }, func() error {
			args := []any{id, in.FirstName, in.LastName, email, in.OfficeId, in.EmployeeId, language, in.NeedsApp, in.StartsOn, in.EndsOn, in.Status, c.ID}
			if in.Version > 0 {
				return record.Write(ctx, tx, in.Version, "", `
				UPDATE access.user_account SET first_name = $2, last_name = $3, email = $4, office_id = $5, employee_id = $6, language = $7,
					needs_app = $8, starts_on = $9, ends_on = $10, status = $11, change_id = $12, version = version + 1
				WHERE id = $1 AND version = $13`, args...)
			}
			if _, err := tx.Exec(ctx, `
			INSERT INTO access.user_account (id, first_name, last_name, email, office_id, employee_id, language, needs_app,
				starts_on, ends_on, status, change_id, username, phone)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`, append(args, in.Username, phone)...); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO access.proof (user_id) VALUES ($1)`, id)
			return err
		})
		return err
	}
	if before == nil {
		err = save()
	} else {
		err = keepAdministrators(ctx, tx, r.today(), save)
	}
	if err != nil {
		return 0, err
	}
	if in.Status == coreapi.UserInputStatusDisabled {
		return version, endSessions(ctx, tx, id, uuid.Nil, "disabled")
	}
	return version, nil
}

func sealPhone(ctx context.Context, tx pgx.Tx, keys *personal.Keys, id uuid.UUID, text *string) ([]byte, error) {
	if text == nil || strings.TrimSpace(*text) == "" {
		return nil, httpapi.Wrong("phone", "field_missing", "this field is empty")
	}
	number, ok, err := organisation.Phone(ctx, tx, *text)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, httpapi.Wrong("phone", "phone_form", "this is not a phone number")
	}
	return keys.Seal(phonePlace, id.String(), personal.New(number))
}

// other reads the user whom an administrator changes, and holds the row.
func other(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID) (account, error) {
	if c.Actor.ID == id {
		return account{}, errSelf
	}
	r, err := readRules(ctx, tx)
	if err != nil {
		return account{}, err
	}
	if _, err := tx.Exec(ctx, `SELECT FROM access.proof WHERE user_id = $1 FOR UPDATE`, id); err != nil {
		return account{}, err
	}
	a, known, err := one(ctx, tx, r.today(), `u.id = $2`, id)
	if err != nil {
		return a, err
	}
	if !known {
		return a, record.NotFound
	}
	if a.system() {
		return a, errSystem
	}
	if err := reach.Check(ctx, a.Office); err != nil {
		return a, err
	}
	return a, mayTouch(ctx, tx, r.today(), c.Actor, a)
}

func done(ctx context.Context, tx pgx.Tx, c change.Record, a account, what map[string]any) error {
	return audit.Changed(ctx, tx, c, audit.Line{Record: "access.user_account", ID: a.ID, Office: a.Office, New: what})
}

// ChangePhone tells the old number, so a false change is noticed.
func (m *Module) ChangePhone(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, id uuid.UUID, in coreapi.UserPhone) (int, error) {
	a, err := other(ctx, tx, c, id)
	if err != nil {
		return 0, err
	}
	r, err := readRules(ctx, tx)
	if err != nil {
		return 0, err
	}
	phone, err := sealPhone(ctx, tx, keys, id, &in.Phone)
	if err != nil {
		return 0, err
	}
	if err := m.tell(ctx, tx, keys, a, phoneChanged, map[string]string{"time": r.moment(time.Now())}); err != nil {
		return 0, err
	}
	version, err := record.Save(ctx, tx, c, audit.Line{Record: "access.user_account", ID: id, Office: a.Office}, in.Version, nil,
		func() (*saved, error) { return savedUser(ctx, tx, keys, id) }, func() error {
			return record.Write(ctx, tx, in.Version, "", `
				UPDATE access.user_account SET phone = $2, phone_changed_at = clock_timestamp(), change_id = $3, version = version + 1
				WHERE id = $1 AND version = $4`, id, phone, c.ID)
		})
	if err != nil {
		return 0, err
	}
	// A code on its way to the old number is over.
	if _, err := tx.Exec(ctx, `UPDATE access.code SET state = 'replaced' WHERE subject_kind = 'user' AND subject_id = $1 AND state = 'open'`, id); err != nil {
		return 0, err
	}
	return version, endSessions(ctx, tx, id, uuid.Nil, "phone")
}

// Reset takes the password away at once. The code for the new one goes out
// after this is saved, see SendFirst.
func (m *Module) Reset(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.UserReset) (int, error) {
	a, err := other(ctx, tx, c, id)
	if err != nil {
		return 0, err
	}
	if !a.Works {
		return 0, errEnded
	}
	if err := keepOld(ctx, tx, id); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE access.proof SET password = NULL, password_set_at = NULL, wrong = 0, locked_until = NULL WHERE user_id = $1`, id); err != nil {
		return 0, err
	}
	if err := endSessions(ctx, tx, id, uuid.Nil, "reset"); err != nil {
		return 0, err
	}
	s, err := readUser(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	return s.Version, done(ctx, tx, c, a, map[string]any{"password_reset": in.Checked})
}

// SendFirst sends the code with which somebody chooses a password. Sent is
// false when no SMS company took it; it is then sent again by a reset.
func (m *Module) SendFirst(ctx context.Context, i *program.Institution, id uuid.UUID, version int) (coreapi.CodeSent, error) {
	answer := coreapi.CodeSent{Version: version}
	keys, err := i.Keys(ctx)
	if err != nil {
		return answer, err
	}
	r, err := readRules(ctx, i.Pool)
	if err != nil {
		return answer, err
	}
	a, known, err := one(ctx, i.Pool, r.today(), `u.id = $2`, id)
	if err != nil || !known || a.Password != "" {
		return answer, err
	}
	sent, err := m.sendCode(ctx, i, keys, a, FirstCode)
	var p httpapi.Problem
	if errors.As(err, &p) {
		return answer, nil
	}
	answer.Sent, answer.TestCode = err == nil, sent.TestCode
	return answer, err
}

func Unlock(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID) error {
	a, err := other(ctx, tx, c, id)
	if err != nil {
		return err
	}
	if !a.locked() {
		return problem(http.StatusConflict, "not_locked", "this user is not locked")
	}
	if _, err := tx.Exec(ctx, `UPDATE access.proof SET wrong = 0, locked_until = NULL WHERE user_id = $1`, id); err != nil {
		return err
	}
	return done(ctx, tx, c, a, map[string]any{"unlocked": true})
}

func (m *Module) UnlinkUserApp(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, id uuid.UUID, in coreapi.UserUnlink) error {
	a, err := other(ctx, tx, c, id)
	if err != nil {
		return err
	}
	if a.App == nil {
		return problem(http.StatusConflict, "app_not_linked", "no app is linked")
	}
	r, err := readRules(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE access.proof SET app = NULL, app_waiting = NULL, app_linked_at = NULL WHERE user_id = $1`, id); err != nil {
		return err
	}
	// Recovery codes were perhaps kept next to the phone. New ones are made at
	// the next sign in.
	if _, err := tx.Exec(ctx, `DELETE FROM access.recovery_code WHERE user_id = $1`, id); err != nil {
		return err
	}
	if err := endSessions(ctx, tx, id, uuid.Nil, "app"); err != nil {
		return err
	}
	if err := m.tell(ctx, tx, keys, a, passwordChanged, map[string]string{"time": r.moment(time.Now())}); err != nil {
		return err
	}
	return done(ctx, tx, c, a, map[string]any{"app_unlinked": in.Reason})
}

func SignOutUser(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID) error {
	r, err := readRules(ctx, tx)
	if err != nil {
		return err
	}
	a, known, err := one(ctx, tx, r.today(), `u.id = $2`, id)
	if err != nil {
		return err
	}
	if !known {
		return record.NotFound
	}
	if a.system() {
		return errSystem
	}
	if err := endSessions(ctx, tx, id, uuid.Nil, "administrator"); err != nil {
		return err
	}
	return done(ctx, tx, c, a, map[string]any{"signed_out": true})
}

// Staffing says who can work with the system today.
type Staffing struct {
	Users          int // who can sign in
	Administrators int
	Roles          int // besides the one of the administrators
}

func CountStaffing(ctx context.Context, q database.Querier) (s Staffing, err error) {
	r, err := readRules(ctx, q)
	if err != nil {
		return s, err
	}
	list, err := administrators(ctx, q, r.today())
	if err != nil {
		return s, err
	}
	s.Administrators = len(list)
	err = q.QueryRow(ctx, `SELECT (SELECT count(*)`+userFrom+`WHERE u.kind = 'person' AND `+userState+` IN ('active', 'locked')),
		(SELECT count(*) FROM access.role WHERE status = 'active' AND name <> $2)`, r.today(), administratorRole).Scan(&s.Users, &s.Roles)
	return s, err
}

// SignInRules are the rules for passwords and codes that count now.
func SignInRules(ctx context.Context, q database.Querier) (coreapi.SecurityRules, error) {
	r, err := readRules(ctx, q)
	return r.SecurityRules, err
}
