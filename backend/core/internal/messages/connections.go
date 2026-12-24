package messages

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/secrets"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
	"binascore.local/backend/platform/storage"
)

// Institution is what the other program must know to find the right one.
type Institution = *program.Institution

// senders that fit each connection.
var senders = map[coreapi.ConnectionName][]coreapi.ConnectionSender{
	coreapi.ConnectionNameSms:       {coreapi.ConnectionSenderNone, coreapi.ConnectionSenderTest, coreapi.ConnectionSenderGateway},
	coreapi.ConnectionNameSmsSecond: {coreapi.ConnectionSenderNone, coreapi.ConnectionSenderTest, coreapi.ConnectionSenderGateway},
	coreapi.ConnectionNameEmail:     {coreapi.ConnectionSenderNone, coreapi.ConnectionSenderTest, coreapi.ConnectionSenderSmtp},
	coreapi.ConnectionNameFiles:     {coreapi.ConnectionSenderNone, coreapi.ConnectionSenderS3},
}

var order = []coreapi.ConnectionName{coreapi.ConnectionNameSms, coreapi.ConnectionNameSmsSecond, coreapi.ConnectionNameEmail, coreapi.ConnectionNameFiles}

// secretOf is where the password is. Files are read by the core itself, all
// others by the message program; neither can open what is for the other.
func secretOf(institution string, name coreapi.ConnectionName) string {
	if name == coreapi.ConnectionNameFiles {
		return "core-" + institution + "/files"
	}
	return "message-" + institution + "/" + string(name)
}

func hookSecret(id uuid.UUID) string { return "hook-" + id.String() }

// Secrets are the passwords and keys for the connections and hooks.
func (m *Module) Secrets(ctx context.Context, q database.Querier, institution string) ([]secrets.Secret, error) {
	list, err := m.Connections(ctx, q)
	if err != nil {
		return nil, err
	}
	kinds := map[coreapi.ConnectionName]secrets.Secret{
		coreapi.ConnectionNameSms:       {Text: "Key of the SMS company", Fields: []string{"key"}, UsedBy: []string{"message"}},
		coreapi.ConnectionNameSmsSecond: {Text: "Key of the second SMS company", Fields: []string{"key"}, UsedBy: []string{"message"}},
		coreapi.ConnectionNameEmail:     {Text: "Access to the mail server", Fields: []string{"username", "password"}, UsedBy: []string{"message"}},
		coreapi.ConnectionNameFiles:     {Text: "Access to the file storage", Fields: []string{"access_key", "secret_key"}, UsedBy: []string{"core"}},
	}
	var all []secrets.Secret
	for _, c := range list {
		s := kinds[c.Name]
		s.Name, s.Base = string(c.Name), secretOf(institution, c.Name)
		s.Needed = c.Sender != coreapi.ConnectionSenderNone && c.Sender != coreapi.ConnectionSenderTest
		all = append(all, s)
	}
	hooks, err := hooks(ctx, q)
	for _, h := range hooks {
		all = append(all, secrets.Secret{Name: hookSecret(h.Id), Text: "Signature for " + h.Name, Base: "message-" + institution + "/" + hookSecret(h.Id),
			Fields: []string{"key"}, UsedBy: []string{"message"}, Needed: h.Active})
	}
	return all, err
}

// Connections gives all connections, also those that are not set up.
func (m *Module) Connections(ctx context.Context, q database.Querier) ([]coreapi.Connection, error) {
	rows, err := q.Query(ctx, `
		SELECT name, version, sender, address, port, encryption, from_name, from_address, bucket, reports FROM messages.connection`)
	if err != nil {
		return nil, err
	}
	saved, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (c coreapi.Connection, err error) {
		return c, r.Scan(&c.Name, &c.Version, &c.Sender, &c.Address, &c.Port, &c.Encryption, &c.FromName, &c.FromAddress, &c.Bucket, &c.Reports)
	})
	if err != nil {
		return nil, err
	}
	list := make([]coreapi.Connection, 0, len(order))
	for _, name := range order {
		c := coreapi.Connection{Name: name, Sender: coreapi.ConnectionSenderNone, Encryption: coreapi.ConnectionEncryptionTls}
		if i := slices.IndexFunc(saved, func(s coreapi.Connection) bool { return s.Name == name }); i >= 0 {
			c = saved[i]
		}
		c.TestSender = m.cfg.TestSender && name != coreapi.ConnectionNameFiles
		list = append(list, c)
	}
	return list, nil
}

func (m *Module) connection(ctx context.Context, q database.Querier, name coreapi.ConnectionName) (coreapi.Connection, error) {
	list, err := m.Connections(ctx, q)
	if err != nil {
		return coreapi.Connection{}, err
	}
	i := slices.IndexFunc(list, func(c coreapi.Connection) bool { return c.Name == name })
	if i < 0 {
		return coreapi.Connection{}, record.NotFound
	}
	return list[i], nil
}

var (
	hostName   = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?$`)
	hostPort   = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?(:[0-9]{1,5})?$`)
	bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
)

func webAddress(text string, live bool) bool {
	u, err := url.Parse(text)
	return err == nil && u.Host != "" && u.User == nil && u.Fragment == "" && (u.Scheme == "https" || u.Scheme == "http" && !live)
}

func value[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}

func (m *Module) SaveConnection(ctx context.Context, tx pgx.Tx, c change.Record, name coreapi.ConnectionName, in coreapi.ConnectionInput) (int, error) {
	allowed, known := senders[name]
	if !known {
		return 0, record.NotFound
	}
	if !slices.Contains(allowed, in.Sender) {
		return 0, httpapi.Wrong("sender", "sender_wrong", "this kind of sender does not fit here")
	}
	if in.Sender == coreapi.ConnectionSenderTest && !m.cfg.TestSender {
		return 0, httpapi.Wrong("sender", "test_sender_off", "this copy does not allow the test sender")
	}
	live := m.cfg.Environment == "live"
	s := coreapi.Connection{Address: strings.TrimSpace(value(in.Address)), Port: value(in.Port), Encryption: value(in.Encryption), Bucket: value(in.Bucket),
		FromName: strings.TrimSpace(value(in.FromName)), FromAddress: strings.TrimSpace(value(in.FromAddress)), Reports: value(in.Reports)}
	if s.Encryption == "" {
		s.Encryption = coreapi.ConnectionEncryptionTls
	}
	if live && s.Encryption == coreapi.ConnectionEncryptionNone {
		return 0, httpapi.Wrong("encryption", "encryption_needed", "the live system sends nothing without encryption")
	}
	if strings.ContainsAny(s.FromName, "\r\n\x00") {
		return 0, httpapi.Wrong("from_name", "field_wrong", "this text has signs that cannot be read")
	}
	switch in.Sender {
	case coreapi.ConnectionSenderTest:
		s.Reports = true
	case coreapi.ConnectionSenderGateway:
		if !webAddress(s.Address, live) {
			return 0, httpapi.Wrong("address", "address_wrong", "an address starts with https://")
		}
		if s.FromName == "" {
			return 0, httpapi.Wrong("from_name", "field_missing", "this field is empty")
		}
	case coreapi.ConnectionSenderSmtp:
		if !hostName.MatchString(s.Address) {
			return 0, httpapi.Wrong("address", "address_wrong", "this is not the name of a server")
		}
		if s.Port == 0 {
			return 0, httpapi.Wrong("port", "field_missing", "this field is empty")
		}
		if a, err := mail.ParseAddress(s.FromAddress); err != nil || a.Address != s.FromAddress {
			return 0, httpapi.Wrong("from_address", "email_wrong", "this is not an email address")
		}
		s.Reports = false // a mail server never knows
	case coreapi.ConnectionSenderS3:
		if !hostPort.MatchString(s.Address) {
			return 0, httpapi.Wrong("address", "address_wrong", "this is not the name of a server")
		}
		if !bucketName.MatchString(s.Bucket) {
			return 0, httpapi.Wrong("bucket", "bucket_wrong", "a bucket has 3 to 63 small letters, digits, points or lines")
		}
	}
	return record.Save(ctx, tx, c, audit.Line{Record: "messages.connection"}, in.Version, map[string]error{"connection_pkey": record.Changed,
		"no_test_in_live": httpapi.Wrong("sender", "test_sender_off", "the live system takes no test sender")},
		func() (*coreapi.Connection, error) {
			old, err := m.connection(ctx, tx, name)
			if old.Version == 0 {
				return nil, err
			}
			return &old, err
		}, func() error {
			return record.Write(ctx, tx, in.Version, `
				INSERT INTO messages.connection (name, sender, address, port, encryption, from_name, from_address, bucket, reports, change_id, version)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11 + 1)`, `
				UPDATE messages.connection SET sender = $2, address = $3, port = $4, encryption = $5, from_name = $6, from_address = $7,
					bucket = $8, reports = $9, change_id = $10, version = version + 1 WHERE name = $1 AND version = $11`,
				name, in.Sender, s.Address, s.Port, s.Encryption, s.FromName, s.FromAddress, s.Bucket, s.Reports, c.ID)
		})
}

// InstallTestSenders lets somebody sign in to a new test copy: the codes are
// in the answers of the server. The database of the live system refuses it.
func InstallTestSenders(ctx context.Context, tx pgx.Tx, date day.Date) error {
	c, err := change.OnServer(ctx, tx, "messages.connection.save", date, change.Installation)
	if err != nil {
		return err
	}
	for _, name := range []string{"sms", "sms_second", "email"} {
		if _, err := tx.Exec(ctx, `
			INSERT INTO messages.connection (name, sender, address, port, encryption, from_name, from_address, bucket, reports, change_id)
			VALUES ($1, 'test', '', 0, 'tls', '', '', '', true, $2)`, name, c.ID); err != nil {
			return err
		}
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: "messages.connection", New: map[string]any{"sender": "test"}})
}

// testMark stands before every test.
const testMark = "TEST "

// Test tries one connection. The message goes to whoever asks and to nobody
// else, so it cannot be used to send a false message to a client. It is
// recorded like a change, because it costs money.
func (m *Module) Test(ctx context.Context, tx pgx.Tx, i Institution, c change.Record, name coreapi.ConnectionName, own To, in coreapi.ConnectionTest) (coreapi.ConnectionTested, error) {
	var none coreapi.ConnectionTested
	set, err := m.connection(ctx, tx, name)
	if err != nil {
		return none, err
	}
	var answer inside.Sent
	to := own.Phone
	if name == coreapi.ConnectionNameEmail {
		to = own.Email
	}
	if name == coreapi.ConnectionNameFiles {
		to = personal.New("")
		answer = m.testFiles(ctx, i, set)
	} else {
		if to.IsEmpty() {
			return none, httpapi.Problem{Status: http.StatusConflict, Code: "no_own_address", Message: "your own user has no address for this test"}
		}
		if err := record.Texts(map[string]*string{"title": &in.Title, "text": &in.Text}); err != nil {
			return none, err
		}
		short, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		answer, err = inside.Ask[inside.Sent](short, m.message, i, "POST", "/tests",
			inside.TestMessage{Connection: string(name), To: to.Reveal(), Title: testMark + in.Title, Text: testMark + in.Text})
		if err != nil {
			return none, away(err)
		}
	}
	if err := audit.Changed(ctx, tx, c, audit.Line{Record: "messages.connection",
		New: map[string]any{"test_of": name, "to": to.String(), "ok": answer.OK, "problem": answer.Problem}}); err != nil {
		return none, err
	}
	return coreapi.ConnectionTested{Ok: answer.OK, Test: answer.Test, Text: answer.Text, Parts: answer.Parts, Problem: filled(answer.Problem)}, nil
}

func (m *Module) testFiles(ctx context.Context, i Institution, c coreapi.Connection) inside.Sent {
	if c.Sender != coreapi.ConnectionSenderS3 {
		return inside.Sent{Problem: "not_set_up"}
	}
	place, err := secrets.Places(ctx, i.Pool)
	if err != nil {
		return inside.Sent{Problem: "no_access"}
	}
	access, err := i.Vault.Secret(ctx, place(string(c.Name), secretOf(i.Code, c.Name)))
	if err != nil {
		return inside.Sent{Problem: "no_access"}
	}
	bucket, err := storage.Open(storage.Config{Endpoint: c.Address, Bucket: c.Bucket, Plain: c.Encryption == coreapi.ConnectionEncryptionNone,
		AccessKey: access["access_key"], SecretKey: access["secret_key"]})
	if err != nil {
		return inside.Sent{Problem: "not_set_up"}
	}
	short, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	switch err := bucket.Try(short, "test/"+uuid.NewString()); {
	case errors.Is(err, storage.ErrRefused):
		return inside.Sent{Problem: "no_access"}
	case err != nil:
		return inside.Sent{Problem: "no_answer"}
	}
	return inside.Sent{OK: true}
}

func hooks(ctx context.Context, q database.Querier) ([]coreapi.Hook, error) {
	rows, err := q.Query(ctx, `SELECT id, version, name, address, events, active FROM messages.hook ORDER BY lower(name)`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (h coreapi.Hook, err error) {
		return h, r.Scan(&h.Id, &h.Version, &h.Name, &h.Address, &h.Events, &h.Active)
	})
}

// Hooks lists the hooks. When the message program is away, the list comes
// without the news how they are doing.
func (m *Module) Hooks(ctx context.Context, i Institution) (coreapi.HookList, error) {
	list, err := hooks(ctx, i.Pool)
	if err != nil {
		return coreapi.HookList{}, err
	}
	answer := coreapi.HookList{Items: list, Events: []coreapi.EventType{}}
	for _, e := range m.events {
		answer.Events = append(answer.Events, coreapi.EventType{Type: e.Type, Text: e.Text})
	}
	short, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	states, err := inside.Ask[[]inside.HookState](short, m.message, i, "GET", "/hooks", nil)
	if err != nil && !errors.Is(err, inside.ErrAway) {
		return answer, err
	}
	for n := range list {
		h := &list[n]
		for _, s := range states {
			if s.ID == h.Id {
				h.LastGood, h.FailingSince, h.Problem = s.LastGood, s.Failing, filled(s.Problem)
			}
		}
	}
	return answer, nil
}

func (m *Module) SaveHook(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.HookInput) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	if err := record.Texts(map[string]*string{"name": &in.Name, "address": &in.Address}); err != nil {
		return 0, err
	}
	if !webAddress(in.Address, m.cfg.Environment == "live") {
		return 0, httpapi.Wrong("address", "address_wrong", "an address starts with https://")
	}
	slices.Sort(in.Events)
	in.Events = slices.Compact(in.Events)
	for _, e := range in.Events {
		if !slices.ContainsFunc(m.events, func(t EventType) bool { return t.Type == e }) {
			return 0, httpapi.Wrong("events", "event_unknown", "this event does not exist")
		}
	}
	return record.Save(ctx, tx, c, audit.Line{Record: "messages.hook", ID: id}, in.Version,
		map[string]error{"hook_pkey": record.Changed, "hook_name": httpapi.Wrong("name", "name_used", "another hook has this name")},
		func() (*coreapi.Hook, error) {
			list, err := hooks(ctx, tx)
			if i := slices.IndexFunc(list, func(h coreapi.Hook) bool { return h.Id == id }); i >= 0 {
				return &list[i], err
			}
			return nil, err
		}, func() error {
			return record.Write(ctx, tx, in.Version, `
				INSERT INTO messages.hook (id, name, address, events, active, change_id, version) VALUES ($1, $2, $3, $4, $5, $6, $7 + 1)`, `
				UPDATE messages.hook SET name = $2, address = $3, events = $4, active = $5, change_id = $6, version = version + 1
				WHERE id = $1 AND version = $7`, id, in.Name, in.Address, in.Events, in.Active, c.ID)
		})
}
