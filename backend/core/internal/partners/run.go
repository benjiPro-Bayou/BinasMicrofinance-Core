package partners

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

// print names what was tested: the connection and the services. Limits, fees
// and accounts can change without new tests.
func print(s coreapi.PartnerSettings) ([]byte, error) {
	content, err := json.Marshal([]any{s.Connection, s.Services})
	sum := sha256.Sum256(content)
	return sum[:], err
}

// Tested is the service that the tests of a payment use: the first one that
// sends money of a client.
func Tested(s coreapi.PartnerSettings) *coreapi.PartnerService {
	for n, v := range s.Services {
		if v.IsOn && v.Direction == coreapi.DirectionDebit {
			return &s.Services[n]
		}
	}
	return nil
}

// Service gives a service that is switched on.
func Service(s coreapi.PartnerSettings, name coreapi.PartnerServiceName) *coreapi.PartnerService {
	for n, v := range s.Services {
		if v.Service == name && v.IsOn {
			return &s.Services[n]
		}
	}
	return nil
}

// needed are the tests that must pass before real money moves.
func needed(s coreapi.PartnerSettings) []coreapi.PartnerTestKind {
	list := []coreapi.PartnerTestKind{}
	if Service(s, coreapi.ServiceNameCheck) != nil {
		list = append(list, coreapi.TestNameCheck)
	}
	if Tested(s) != nil {
		list = append(list, coreapi.TestAccepted, coreapi.TestRefused, coreapi.TestNoAnswer)
	}
	if Service(s, coreapi.ServiceReceive) != nil {
		list = append(list, coreapi.TestReceived)
	}
	if Service(s, coreapi.ServiceReverse) != nil {
		list = append(list, coreapi.TestReturned)
	}
	return list
}

func tests(ctx context.Context, q database.Querier, id uuid.UUID, s *coreapi.PartnerSettings) ([]coreapi.PartnerTest, error) {
	out := []coreapi.PartnerTest{}
	if s == nil {
		return out, nil
	}
	of, err := print(*s)
	if err != nil {
		return nil, err
	}
	// What the partner sends to us does not hang on how we write to it, so that
	// test counts for all settings.
	rows, err := q.Query(ctx, `SELECT DISTINCT ON (kind) kind, ok, ran_at, what FROM partners.test WHERE partner_id = $1 AND (print = $2 OR kind = 'received') ORDER BY kind, ran_at DESC`, id, of)
	if err != nil {
		return nil, err
	}
	ran, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (t coreapi.PartnerTest, err error) {
		return t, r.Scan(&t.Kind, &t.Ok, &t.RanAt, &t.What)
	})
	for _, kind := range needed(*s) {
		t := coreapi.PartnerTest{Kind: kind}
		if n := slices.IndexFunc(ran, func(t coreapi.PartnerTest) bool { return t.Kind == kind }); n >= 0 {
			t = ran[n]
		}
		out = append(out, t)
	}
	return out, err
}

// tested refuses a new connection or new services of a partner that works,
// until their tests have passed.
func tested(ctx context.Context, tx pgx.Tx, id uuid.UUID, s coreapi.PartnerSettings) error {
	r, err := readRun(ctx, tx, id)
	if err != nil || r == nil || r.StoppedAt != nil {
		return err
	}
	now, err := Newest(ctx, tx, id)
	if err != nil {
		return err
	}
	was, err := print(now.Settings)
	if err != nil {
		return err
	}
	is, err := print(s)
	if err != nil || bytes.Equal(was, is) {
		return err
	}
	list, err := tests(ctx, tx, id, &s)
	if err == nil && slices.ContainsFunc(list, func(t coreapi.PartnerTest) bool { return !t.Ok }) {
		err = problem("partner_not_tested", "this partner is in use; run the tests with the new connection and services first")
	}
	return err
}

// KeepTest writes down what came of a test.
func KeepTest(ctx context.Context, q database.Querier, id uuid.UUID, s coreapi.PartnerSettings, kind coreapi.PartnerTestKind, ok bool, what string, user *uuid.UUID) (coreapi.PartnerTest, error) {
	t := coreapi.PartnerTest{Kind: kind, Ok: ok, What: &what}
	of, err := print(s)
	if err != nil {
		return t, err
	}
	return t, q.QueryRow(ctx, `INSERT INTO partners.test (partner_id, print, kind, ok, what, user_id) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (partner_id, print, kind) DO UPDATE SET ok = excluded.ok, what = excluded.what, ran_at = now(), user_id = excluded.user_id RETURNING ran_at`,
		id, of, kind, ok, what, user).Scan(&t.RanAt)
}

// CheckSettings looks at settings that are only tried.
func CheckSettings(ctx context.Context, q database.Querier, s *coreapi.PartnerSettings, live bool) error {
	return check(ctx, q, s, live)
}

// run is when a partner works.
type run struct {
	Version   int                          `json:"-"`
	StartsAt  time.Time                    `json:"starts_at"`
	StoppedAt *time.Time                   `json:"stopped_at,omitempty"`
	Reason    *string                      `json:"stop_reason,omitempty"`
	Services  []coreapi.PartnerServiceName `json:"services_stopped,omitempty"`
}

// holdRun reads it, and lets nobody else change it meanwhile.
func holdRun(ctx context.Context, tx pgx.Tx, id uuid.UUID) (*run, error) {
	var there bool
	if err := tx.QueryRow(ctx, `SELECT true FROM partners.partner WHERE id = $1 FOR UPDATE`, id).Scan(&there); errors.Is(err, pgx.ErrNoRows) {
		return nil, record.NotFound
	} else if err != nil {
		return nil, err
	}
	return readRun(ctx, tx, id)
}

func readRun(ctx context.Context, q database.Querier, id uuid.UUID) (*run, error) {
	var r run
	err := q.QueryRow(ctx, `SELECT version, starts_at, stopped_at, stop_reason, services_stopped FROM partners.run WHERE partner_id = $1`, id).Scan(&r.Version, &r.StartsAt, &r.StoppedAt, &r.Reason, &r.Services)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &r, err
}

func saveRun(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, r run) (int, error) {
	if r.Services == nil {
		r.Services = []coreapi.PartnerServiceName{}
	}
	return record.Save(ctx, tx, c, audit.Line{Record: RunRecord, ID: id}, r.Version, nil, func() (*run, error) { return readRun(ctx, tx, id) }, func() error {
		_, err := tx.Exec(ctx, `INSERT INTO partners.run (partner_id, starts_at, stopped_at, stop_reason, services_stopped, change_id, version) VALUES ($1, $2, $3, $4, $5, $6, 1)
			ON CONFLICT (partner_id) DO UPDATE SET starts_at = excluded.starts_at, stopped_at = excluded.stopped_at, stop_reason = excluded.stop_reason, services_stopped = excluded.services_stopped,
				change_id = excluded.change_id, version = partners.run.version + 1`, id, r.StartsAt, r.StoppedAt, r.Reason, r.Services, c.ID)
		return err
	})
}

// Start lets real payments go through a partner from a time on. Everything has
// to be filled in, and its tests have to have passed.
func Start(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.PartnerStart) (int, error) {
	old, err := holdRun(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if old == nil && in.Version != 0 || old != nil && old.Version != in.Version {
		return 0, record.Changed
	}
	if old != nil && old.StoppedAt == nil {
		return 0, problem("partner_on", "this partner is not stopped")
	}
	full, err := Full(ctx, tx, id, nil)
	if err != nil {
		return 0, err
	}
	if len(full.Missing) > 0 {
		return 0, problem("partner_not_ready", "something is not filled in yet; the page of the partner says what")
	}
	if len(full.Tests) == 0 {
		return 0, problem("partner_not_ready", "no service is switched on that can be used yet")
	}
	if slices.ContainsFunc(full.Tests, func(t coreapi.PartnerTest) bool { return !t.Ok }) {
		return 0, problem("partner_not_tested", "a test has not passed yet; the page of the partner says which")
	}
	if full.Partner.Settings == nil || *full.Partner.Settings != *full.SettingsNumber {
		return 0, problem("settings_later", "the newest settings count later; start the partner when they do")
	}
	today, err := organisation.BusinessDate(ctx, tx)
	if err != nil {
		return 0, err
	}
	if u := full.Partner.ContractUntil; u != nil && u.Before(today) {
		return 0, problem("contract_over", "the contract with this partner has ended")
	}
	r := run{Version: in.Version, StartsAt: time.Now().UTC()}
	if in.StartsAt != nil && in.StartsAt.After(r.StartsAt) {
		r.StartsAt = in.StartsAt.UTC()
	}
	return saveRun(ctx, tx, c, id, r)
}

// Stop ends new payments through a partner at once. Those on the way are
// finished.
func Stop(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, reason string) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &reason}); err != nil {
		return 0, err
	}
	r, err := holdRun(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if r == nil || r.StoppedAt != nil {
		return 0, problem("partner_off", "no payment goes through this partner")
	}
	now := time.Now().UTC()
	r.StoppedAt, r.Reason = &now, &reason
	return saveRun(ctx, tx, c, id, *r)
}

// Reopen opens a service that stopped by itself.
func Reopen(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.PartnerServiceOpen) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	r, err := holdRun(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if r == nil || r.Version != in.Version {
		return 0, record.Changed
	}
	n := slices.Index(r.Services, in.Service)
	if n < 0 {
		return 0, problem("service_not_stopped", "this service has not stopped")
	}
	r.Services = slices.Delete(r.Services, n, n+1)
	if _, err := tx.Exec(ctx, `UPDATE partners.failures SET in_a_row = 0 WHERE partner_id = $1 AND service = $2`, id, in.Service); err != nil {
		return 0, err
	}
	return saveRun(ctx, tx, c, id, *r)
}

// Went counts how a service does. After too many failures in a row it stops by
// itself, and the answer says so. A clear refusal is an answer, so it is no
// failure: a wrong account number of a client says nothing about the partner.
func Went(ctx context.Context, tx pgx.Tx, id uuid.UUID, service coreapi.PartnerServiceName, well bool, stopAfter int, change func() (change.Record, error)) (stopped bool, err error) {
	if well {
		_, err := tx.Exec(ctx, `UPDATE partners.failures SET in_a_row = 0 WHERE partner_id = $1 AND service = $2 AND in_a_row > 0`, id, service)
		return false, err
	}
	var n int
	if err := tx.QueryRow(ctx, `INSERT INTO partners.failures (partner_id, service, in_a_row) VALUES ($1, $2, 1)
		ON CONFLICT (partner_id, service) DO UPDATE SET in_a_row = partners.failures.in_a_row + 1 RETURNING in_a_row`, id, service).Scan(&n); err != nil || n < stopAfter {
		return false, err
	}
	r, err := holdRun(ctx, tx, id)
	if err != nil || r == nil || slices.Contains(r.Services, service) {
		return false, err
	}
	r.Services = append(r.Services, service)
	c, err := change()
	if err != nil {
		return false, err
	}
	_, err = saveRun(ctx, tx, c, id, *r)
	return err == nil, err
}

// Way is a partner with the settings that count for a payment.
type Way struct {
	Partner  coreapi.Partner
	Number   int
	Settings coreapi.PartnerSettings
}

// Account is the ledger account for one use.
func (w Way) Account(name coreapi.PartnerAccountName) uuid.UUID {
	for _, a := range w.Settings.Money.Accounts {
		if a.Name == name {
			return a.AccountId
		}
	}
	return uuid.Nil
}

// Of gives a partner with the settings that count now, or with those of a
// payment that began before.
func Of(ctx context.Context, q database.Querier, id uuid.UUID, number int) (w Way, err error) {
	p, err := one(ctx, q, id)
	if err != nil {
		return w, err
	}
	if p == nil {
		return w, record.NotFound
	}
	if w.Partner = *p; number == 0 {
		if p.Settings == nil {
			return w, problem("partner_off", "no payment goes through this partner")
		}
		number = *p.Settings
	}
	s, err := settings(ctx, q, id, number)
	if err != nil {
		return w, err
	}
	if s == nil {
		return w, record.NotFound
	}
	w.Number, w.Settings = number, s.Settings
	return w, nil
}

// Coded gives a partner by its code, with its newest settings.
func Coded(ctx context.Context, q database.Querier, code string) (w Way, err error) {
	var id uuid.UUID
	if err := q.QueryRow(ctx, `SELECT id FROM partners.partner WHERE code = $1`, code).Scan(&id); errors.Is(err, pgx.ErrNoRows) {
		return w, record.NotFound
	} else if err != nil {
		return w, err
	}
	return Newest(ctx, q, id)
}

// Newest gives a partner with its newest settings, also before they count.
func Newest(ctx context.Context, q database.Querier, id uuid.UUID) (w Way, err error) {
	full, err := Full(ctx, q, id, nil)
	if err != nil {
		return w, err
	}
	if full.Settings == nil {
		return w, problem("partner_not_ready", "this partner has no settings yet")
	}
	return Way{Partner: full.Partner, Number: *full.SettingsNumber, Settings: *full.Settings}, nil
}

// Open says whether a payment can begin there now.
func (w Way) Open(service coreapi.PartnerServiceName, today interface{ String() string }) error {
	p := w.Partner
	off := problem("partner_off", p.Name+" takes no payments at the moment")
	switch {
	case p.State != coreapi.PartnerOn, slices.Contains(p.ServicesStopped, service):
		return off
	case p.ContractUntil != nil && p.ContractUntil.String() < today.String():
		return off
	}
	return nil
}

// Bank gives one bank or wallet.
func Bank(ctx context.Context, q database.Querier, id uuid.UUID) (b coreapi.Bank, err error) {
	list, err := banks(ctx, q, `b.id = $1`, id)
	if err == nil && len(list) == 0 {
		err = httpapi.Wrong("bank_id", "bank_unknown", "there is no such bank or wallet")
	}
	if err != nil {
		return b, err
	}
	return list[0], nil
}

// Access is what must be kept in the Vault for one partner.
type Access struct {
	Name, Code string
	Fields     []string
	On         bool
}

var signFields = map[coreapi.PartnerSignIn][]string{
	coreapi.SignInKey: {"key"}, coreapi.SignInPassword: {"user", "password"}, coreapi.SignInOauth2: {"client_id", "client_secret"}, coreapi.SignInCertificate: {"certificate", "certificate_key"},
}

// SecretFields are the parts of the secret that a connection needs.
func SecretFields(s coreapi.PartnerSettings) []string {
	c := s.Connection
	list := slices.Clone(signFields[c.SignIn])
	if c.Type == coreapi.ConnectFiles && c.SignIn == coreapi.SignInKey {
		list = []string{"user", "key"}
	}
	if c.Signed {
		list = append(list, "sign_key")
	}
	// What the partner needs to ask us. We made these, and the partner knows them.
	if c.Type != coreapi.ConnectSimulator && len(s.Access.May) > 0 {
		list = append(list, "their_key", "their_sign_key")
	}
	return list
}

// Secrets gives what partners need to let us in, by their newest settings.
func Secrets(ctx context.Context, q database.Querier) ([]Access, error) {
	rows, err := q.Query(ctx, `SELECT p.name, p.code, s.content, r.partner_id IS NOT NULL AND r.stopped_at IS NULL FROM partners.partner p
		JOIN LATERAL (SELECT content FROM partners.settings WHERE partner_id = p.id ORDER BY number DESC LIMIT 1) s ON true LEFT JOIN partners.run r ON r.partner_id = p.id ORDER BY p.code`)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (a Access, err error) {
		var content []byte
		var s coreapi.PartnerSettings
		if err = r.Scan(&a.Name, &a.Code, &content, &a.On); err == nil {
			err = json.Unmarshal(content, &s)
		}
		a.Fields = SecretFields(s)
		return a, err
	})
	return slices.DeleteFunc(list, func(a Access) bool { return len(a.Fields) == 0 }), err
}
