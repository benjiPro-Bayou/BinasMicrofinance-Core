package messages

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/secrets"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/record"
)

var (
	inBrackets = regexp.MustCompile(`\[([^\[\]]*)\]`)
	aLink      = regexp.MustCompile(`(?i)(https?:|www\.|\b[a-z0-9-]+\.(com|net|org|et|info|io|me|ly|link|app)\b)`)
)

// check looks at the ways of a kind.
func (k Kind) check(first []string, second string, after int) error {
	for i, c := range first {
		if c == inside.SMSSecond || slices.Contains(first[:i], c) {
			return httpapi.Wrong("first", "way_wrong", "choose SMS, email or both")
		}
	}
	switch {
	case k.Optional && len(first) == 0:
		if second != "" {
			return httpapi.Wrong("second", "second_off", "a message that is switched off has no second way")
		}
	case len(first) == 0:
		return httpapi.Wrong("first", "field_missing", "this field is empty")
	case second != "" && (after < 10 || after > 86400):
		return httpapi.Wrong("second_after", "field_wrong", "from 10 seconds to one day")
	case slices.Contains(first, second):
		return httpapi.Wrong("second", "second_same", "the second way must be another one")
	case second == inside.SMSSecond && !slices.Contains(first, inside.SMS):
		return httpapi.Wrong("second", "second_company", "the second SMS company stands in for the first one")
	case k.Class == inside.CodeClass && (len(first) != 1 || first[0] != inside.SMS || second == inside.Email):
		// The code of a sign in must reach the registered phone, not a mailbox.
		return httpapi.Wrong("first", "code_by_sms", "a code goes by SMS only")
	}
	return nil
}

// checkText refuses a field that nobody fills and a link. Our messages never
// hold an address, so a client can know that one with a link is false.
func (k Kind) checkText(title, body string) error {
	for field, text := range map[string]string{"title": title, "body": body} {
		for _, f := range inBrackets.FindAllStringSubmatch(text, -1) {
			if !slices.ContainsFunc(k.Fields, func(x Field) bool { return x.Name == f[1] }) {
				return httpapi.Wrong(field, "field_unknown", "this message has no field ["+f[1]+"]")
			}
		}
		if aLink.MatchString(text) {
			return httpapi.Wrong(field, "link", "a message never holds a link")
		}
	}
	if strings.Contains(title, "[") && k.Class == inside.CodeClass {
		return httpapi.Wrong("title", "code_in_title", "the title of a code holds no field")
	}
	if k.Class == inside.CodeClass && strings.Count(body, "[code]") != 1 {
		return httpapi.Wrong("body", "code_missing", "the text needs the field [code] once")
	}
	return nil
}

type rule struct {
	version, textVersion int
	first                []string
	second               string
	after                int
	texts                []coreapi.MessageText
}

// rule gives what is saved, or what the program brings along.
func (m *Module) rule(ctx context.Context, q database.Querier, k Kind) (rule, error) {
	r := rule{first: k.First, second: k.Second, after: k.SecondAfter, texts: []coreapi.MessageText{{Language: "en", Title: k.Title, Body: k.Body}}}
	err := q.QueryRow(ctx, `
		SELECT version, text_version, first, coalesce(second, ''), second_after FROM messages.rule WHERE kind = $1`, k.Kind).
		Scan(&r.version, &r.textVersion, &r.first, &r.second, &r.after)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	rows, err := q.Query(ctx, `SELECT language, title, body FROM messages.text WHERE kind = $1 AND version = $2 ORDER BY language`, k.Kind, r.textVersion)
	if err != nil {
		return r, err
	}
	r.texts, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (t coreapi.MessageText, err error) {
		return t, row.Scan(&t.Language, &t.Title, &t.Body)
	})
	return r, err
}

func (r rule) shown(k Kind) coreapi.MessageKind {
	s := coreapi.MessageKind{Kind: k.Kind, Name: k.Name, Group: k.Group, Class: coreapi.MessageKindClass(k.Class), Version: r.version,
		TextVersion: r.textVersion, SecondAfter: r.after, CanBeOff: k.Optional, First: []coreapi.MessageChannel{}, Ready: []string{}}
	for _, c := range r.first {
		s.First = append(s.First, coreapi.MessageChannel(c))
	}
	if r.second != "" {
		c := coreapi.MessageChannel(r.second)
		s.Second = &c
	}
	for _, t := range r.texts {
		s.Ready = append(s.Ready, t.Language)
	}
	return s
}

// Kinds lists every kind of message.
func (m *Module) Kinds(ctx context.Context, q database.Querier) ([]coreapi.MessageKind, error) {
	list := make([]coreapi.MessageKind, 0, len(m.kinds))
	for _, k := range m.kinds {
		if k.own {
			continue
		}
		r, err := m.rule(ctx, q, k)
		if err != nil {
			return nil, err
		}
		list = append(list, r.shown(k))
	}
	return list, nil
}

func (m *Module) KindFull(ctx context.Context, q database.Querier, kind string) (coreapi.MessageKindFull, error) {
	var full coreapi.MessageKindFull
	k, known := m.find(kind)
	if !known || k.own {
		return full, record.NotFound
	}
	r, err := m.rule(ctx, q, k)
	if err != nil {
		return full, err
	}
	languages, main, _, err := organisation.Languages(ctx, q)
	if err != nil {
		return full, err
	}
	full = coreapi.MessageKindFull{Kind: r.shown(k), MainLanguage: main, Texts: r.texts, Fields: []coreapi.MessageField{},
		Languages: []coreapi.MessageLanguage{}, Older: []coreapi.OlderTexts{}}
	for _, f := range k.Fields {
		full.Fields = append(full.Fields, coreapi.MessageField{Name: f.Name, Text: f.Text, Sample: f.Sample})
	}
	for _, l := range languages {
		full.Languages = append(full.Languages, coreapi.MessageLanguage{Code: l.Code, Name: l.Name})
	}
	rows, err := q.Query(ctx, `
		SELECT t.version, c.recorded_at, t.language, t.title, t.body
		FROM messages.text t JOIN platform.change c ON c.id = t.change_id
		WHERE t.kind = $1 AND t.version < $2 AND t.version >= $2 - 20 ORDER BY t.version DESC, t.language`, kind, r.textVersion)
	if err != nil {
		return full, err
	}
	var version int
	var at time.Time
	var t coreapi.MessageText
	_, err = pgx.ForEachRow(rows, []any{&version, &at, &t.Language, &t.Title, &t.Body}, func() error {
		if n := len(full.Older); n == 0 || full.Older[n-1].Version != version {
			full.Older = append(full.Older, coreapi.OlderTexts{Version: version, SavedAt: at})
		}
		last := &full.Older[len(full.Older)-1]
		last.Texts = append(last.Texts, t)
		return nil
	})
	return full, err
}

// SaveKind saves the ways and, when a text changed, a new version of all
// texts of this kind.
func (m *Module) SaveKind(ctx context.Context, tx pgx.Tx, c change.Record, kind string, in coreapi.MessageKindInput) (int, error) {
	k, known := m.find(kind)
	if !known || k.own {
		return 0, record.NotFound
	}
	first := []string{}
	for _, w := range in.First {
		first = append(first, string(w))
	}
	second := ""
	if in.Second != nil {
		second = string(*in.Second)
	}
	if err := k.check(first, second, in.SecondAfter); err != nil {
		return 0, err
	}
	languages, main, _, err := organisation.Languages(ctx, tx)
	if err != nil {
		return 0, err
	}
	seen := map[string]bool{}
	for i := range in.Texts {
		t := &in.Texts[i]
		at := "texts." + strconv.Itoa(i) + "."
		if seen[t.Language] || !slices.ContainsFunc(languages, func(l coreapi.Language) bool { return l.Code == t.Language }) {
			return 0, httpapi.Wrong(at+"language", "language_wrong", "this language is there twice or no country uses it")
		}
		seen[t.Language] = true
		if err := record.Texts(map[string]*string{at + "title": &t.Title, at + "body": &t.Body}); err != nil {
			return 0, err
		}
		if err := k.checkText(t.Title, t.Body); err != nil {
			var p httpapi.Problem
			if errors.As(err, &p) {
				p.Field = at + p.Field
				return 0, p
			}
			return 0, err
		}
	}
	if !seen[main] {
		return 0, httpapi.Wrong("texts", "main_language", "the main language needs a text")
	}
	slices.SortFunc(in.Texts, func(a, b coreapi.MessageText) int { return strings.Compare(a.Language, b.Language) })

	old, err := m.rule(ctx, tx, k)
	if err != nil {
		return 0, err
	}
	version := old.textVersion
	fresh := version == 0 || !slices.Equal(old.texts, in.Texts)
	if fresh {
		version++
	}
	type shown struct {
		coreapi.MessageKind
		Texts []coreapi.MessageText `json:"texts"`
	}
	return record.Save(ctx, tx, c, audit.Line{Record: "messages.rule"}, in.Version,
		map[string]error{"rule_pkey": record.Changed, "text_pkey": record.Changed}, func() (*shown, error) {
			r, err := m.rule(ctx, tx, k)
			if r.version == 0 {
				return nil, err
			}
			return &shown{r.shown(k), r.texts}, err
		}, func() error {
			var other *string
			if second != "" {
				other = &second
			}
			if err := record.Write(ctx, tx, in.Version, `
				INSERT INTO messages.rule (kind, first, second, second_after, text_version, change_id, version)
				VALUES ($1, $2, $3, $4, $5, $6, $7 + 1)`, `
				UPDATE messages.rule SET first = $2, second = $3, second_after = $4, text_version = $5, change_id = $6, version = version + 1
				WHERE kind = $1 AND version = $7`, kind, first, other, in.SecondAfter, version, c.ID); err != nil {
				return err
			}
			if !fresh {
				return nil
			}
			for _, t := range in.Texts {
				if _, err := tx.Exec(ctx, `
					INSERT INTO messages.text (kind, version, language, title, body, change_id) VALUES ($1, $2, $3, $4, $5, $6)`,
					kind, version, t.Language, t.Title, t.Body, c.ID); err != nil {
					return err
				}
			}
			return nil
		})
}

func QuietHours(ctx context.Context, q database.Querier) (coreapi.QuietHours, error) {
	_, _, zone, err := organisation.Languages(ctx, q)
	if err != nil {
		return coreapi.QuietHours{}, err
	}
	h := coreapi.QuietHours{From: "21:00", Until: "07:00", TimeZone: zone}
	err = q.QueryRow(ctx, `SELECT version, to_char(from_time, 'HH24:MI'), to_char(until, 'HH24:MI') FROM messages.quiet_hours`).
		Scan(&h.Version, &h.From, &h.Until)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return h, err
}

func SaveQuietHours(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.QuietHoursInput) (int, error) {
	return record.Save(ctx, tx, c, audit.Line{Record: "messages.quiet_hours"}, in.Version, map[string]error{"quiet_hours_pkey": record.Changed},
		func() (*coreapi.QuietHours, error) {
			h, err := QuietHours(ctx, tx)
			if h.Version == 0 {
				return nil, err
			}
			return &h, err
		}, func() error {
			return record.Write(ctx, tx, in.Version, `
				INSERT INTO messages.quiet_hours (from_time, until, change_id, version) VALUES ($1::text::time, $2::text::time, $3, $4 + 1)`, `
				UPDATE messages.quiet_hours SET from_time = $1::text::time, until = $2::text::time, change_id = $3, version = version + 1 WHERE version = $4`,
				in.From, in.Until, c.ID)
		})
}

// Settings gives the message program all it needs to know.
func (m *Module) Settings(ctx context.Context, q database.Querier) (inside.MessageSettings, error) {
	quiet, err := QuietHours(ctx, q)
	if err != nil {
		return inside.MessageSettings{}, err
	}
	_, main, _, err := organisation.Languages(ctx, q)
	if err != nil {
		return inside.MessageSettings{}, err
	}
	s := inside.MessageSettings{MainLanguage: main, TimeZone: quiet.TimeZone, QuietFrom: quiet.From, QuietUntil: quiet.Until}
	for _, k := range m.kinds {
		r, err := m.rule(ctx, q, k)
		if err != nil {
			return s, err
		}
		one := inside.Rule{Kind: k.Kind, Class: k.Class, First: r.first, Second: r.second, SecondAfter: r.after, TextVersion: r.textVersion}
		for _, t := range r.texts {
			one.Texts = append(one.Texts, inside.Text{Language: t.Language, Title: t.Title, Body: t.Body})
		}
		s.Rules = append(s.Rules, one)
	}
	connections, err := m.Connections(ctx, q)
	if err != nil {
		return s, err
	}
	installed, err := database.ReadInstallation(ctx, q)
	if err != nil {
		return s, err
	}
	place, err := secrets.Places(ctx, q)
	if err != nil {
		return s, err
	}
	for _, c := range connections {
		if c.Name != coreapi.ConnectionNameFiles && c.Sender != coreapi.ConnectionSenderNone {
			s.Connections = append(s.Connections, inside.Connection{Name: string(c.Name), Sender: string(c.Sender), Address: c.Address, Port: c.Port,
				Encryption: string(c.Encryption), FromName: c.FromName, FromAddress: c.FromAddress, Reports: c.Reports,
				Secret: place(string(c.Name), secretOf(installed.Institution, c.Name))})
		}
	}
	hooks, err := hooks(ctx, q)
	if err != nil {
		return s, err
	}
	for _, h := range hooks {
		if h.Active {
			s.Hooks = append(s.Hooks, inside.Hook{ID: h.Id, Name: h.Name, Address: h.Address, Events: h.Events,
				Secret: place(hookSecret(h.Id), "message-"+installed.Institution+"/"+hookSecret(h.Id))})
		}
	}
	return s, nil
}

// SendCode hands a one-time code to the message program and waits for its
// answer, a few seconds at most. Code is there only from the test sender.
func (m *Module) SendCode(ctx context.Context, i Institution, c inside.Code) (testCode string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	sent, err := inside.Ask[inside.Sent](ctx, m.message, i, "POST", "/codes", c)
	if err != nil {
		return "", errors.Join(ErrNoCode, err)
	}
	if !sent.OK {
		return "", ErrNoCode
	}
	if sent.Test && m.cfg.TestSender {
		return c.Code, nil
	}
	return "", nil
}

// ShowsCodes: this is a test copy that may give a code in its answer.
func (m *Module) ShowsCodes() bool { return m.cfg.TestSender }

var errAway = httpapi.Problem{Status: http.StatusServiceUnavailable, Code: "messages_away",
	Message: "the message program does not answer; messages wait and go out later"}

func away(err error) error {
	if errors.Is(err, inside.ErrAway) {
		return errAway
	}
	return err
}

func (m *Module) Deliveries(ctx context.Context, i Institution, p coreapi.ListDeliveriesParams) (coreapi.DeliveryList, error) {
	path := "/deliveries?"
	add := func(name, value string) { path += name + "=" + value + "&" }
	if p.Kind != nil {
		if _, known := m.find(*p.Kind); !known {
			return coreapi.DeliveryList{}, record.NotFound
		}
		add("kind", *p.Kind)
	}
	if p.Connection != nil && p.Connection.Valid() {
		add("connection", string(*p.Connection))
	}
	if p.State != nil && p.State.Valid() {
		add("state", string(*p.State))
	}
	if p.Cursor != nil {
		before, err := uuid.Parse(*p.Cursor)
		if err != nil {
			return coreapi.DeliveryList{}, httpapi.Problem{Status: http.StatusBadRequest, Code: "cursor_wrong", Message: "start again at the first page"}
		}
		add("before", before.String())
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	found, err := inside.Ask[inside.Deliveries](ctx, m.message, i, "GET", path, nil)
	if err != nil {
		return coreapi.DeliveryList{}, away(err)
	}
	list := coreapi.DeliveryList{Items: []coreapi.Delivery{}}
	for _, d := range found.Items {
		k, _ := m.find(d.Kind)
		one := coreapi.Delivery{Id: d.ID, Kind: d.Kind, Name: k.Name, To: d.To, Second: d.Second, State: coreapi.DeliveryState(d.State),
			CreatedAt: d.CreatedAt, DeliveredAt: d.Delivered, Problem: filled(d.Problem)}
		if c := coreapi.MessageChannel(d.Connection); c.Valid() {
			one.Channel = &c
		}
		if m.cfg.TestSender {
			one.TestText = filled(d.Text)
		}
		list.Items = append(list.Items, one)
	}
	if found.More {
		next := found.Items[len(found.Items)-1].ID.String()
		list.Next = &next
	}
	return list, nil
}

func filled(t string) *string {
	if t == "" {
		return nil
	}
	return &t
}

func (m *Module) Today(ctx context.Context, i Institution) (coreapi.DeliveryCount, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	c, err := inside.Ask[inside.DayCount](ctx, m.message, i, "GET", "/deliveries/today", nil)
	return coreapi.DeliveryCount{Sent: c.Sent, Delivered: c.Delivered, Second: c.Second, Failed: c.Failed}, away(err)
}

// Texts gives the text of a message in all languages that have one, for a
// module that lets somebody change it for one time.
func (m *Module) Texts(ctx context.Context, q database.Querier, kind string) ([]coreapi.MessageText, error) {
	k, known := m.find(kind)
	if !known || k.own {
		return nil, fmt.Errorf("messages: there is no %q", kind)
	}
	r, err := m.rule(ctx, q, k)
	return r.texts, err
}
