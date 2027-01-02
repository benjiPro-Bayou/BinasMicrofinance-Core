// Package delivery brings messages to people. It takes them from the core,
// sends them in three lines, asks whether they arrived, and uses the second
// way when the first one fails.
package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	_ "time/tzdata" // the servers have no time zones of their own

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/message/internal/texts"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/outside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
)

// Service is the delivery for one institution.
type Service struct {
	in   *program.Institution
	core *inside.Other
	cfg  config.Config
	http *http.Client
	log  *slog.Logger

	settings atomic.Pointer[inside.MessageSettings]
	coreAway atomic.Bool

	countMu sync.Mutex
	count   inside.DayCount
	counted time.Time
}

func New(in *program.Institution, core *inside.Other, cfg config.Config, log *slog.Logger) *Service {
	return &Service{in: in, core: core, cfg: cfg, log: log.With("institution", in.Code), http: outside.Client(cfg.Reachable, 10*time.Second)}
}

// now gives the newest settings. Before the first ones came, nothing is set up.
func (s *Service) now() *inside.MessageSettings {
	if p := s.settings.Load(); p != nil {
		return p
	}
	return &inside.MessageSettings{}
}

// Settings gives the newest settings, for the other modules.
func (s *Service) Settings() *inside.MessageSettings { return s.now() }

// Refresh reads the settings of the core. While the core is away the last
// ones stay, also after a restart.
func (s *Service) Refresh(ctx context.Context) error {
	ask, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	fresh, err := inside.Ask[inside.MessageSettings](ask, s.core, s.in, "GET", "/message-settings", nil)
	if err == nil {
		s.settings.Store(&fresh)
		content, err := json.Marshal(fresh)
		if err != nil {
			return err
		}
		_, err = s.in.Pool.Exec(ctx, `
			INSERT INTO delivery.settings (content) VALUES ($1)
			ON CONFLICT (only_row) DO UPDATE SET content = excluded.content, read_at = clock_timestamp()
			WHERE delivery.settings.content <> excluded.content`, content)
		return err
	}
	if s.settings.Load() == nil {
		var saved inside.MessageSettings
		found := s.in.Pool.QueryRow(ctx, `SELECT content FROM delivery.settings`).Scan(&saved)
		if found == nil {
			s.settings.Store(&saved)
		} else if !errors.Is(found, pgx.ErrNoRows) {
			return found
		}
	}
	return s.away(err)
}

// ready makes sure that the settings are there before any work. Without them
// every message would look like one without a text or a way, and would be
// given up for good. While nothing is known yet, the messages wait.
func (s *Service) ready(ctx context.Context) (bool, error) {
	if s.settings.Load() == nil {
		if err := s.Refresh(ctx); err != nil {
			return false, err
		}
	}
	return s.settings.Load() != nil, nil
}

// away: the core can be down for a while. That is no fault of this program,
// so it is noted once and the work goes on.
func (s *Service) away(err error) error {
	was := s.coreAway.Swap(errors.Is(err, inside.ErrAway))
	if errors.Is(err, inside.ErrAway) {
		if !was {
			s.log.Warn("the core does not answer; messages that are here still go out", "error", err.Error())
		}
		return nil
	}
	return err
}

func (s *Service) rule(kind string) (inside.Rule, bool) {
	rules := s.now().Rules
	i := slices.IndexFunc(rules, func(r inside.Rule) bool { return r.Kind == kind })
	if i < 0 {
		return inside.Rule{}, false
	}
	return rules[i], true
}

func (s *Service) connection(name string) inside.Connection {
	for _, c := range s.now().Connections {
		if c.Name == name {
			return c
		}
	}
	return inside.Connection{}
}

// person is what is closed in the database.
type person struct {
	Phone  string            `json:"phone,omitempty"`
	Email  string            `json:"email,omitempty"`
	Values map[string]string `json:"values,omitempty"`
}

// at gives the phone or the address for a connection.
func (p person) at(connection string) string {
	if connection == inside.Email {
		return p.Email
	}
	return p.Phone
}

const place = "delivery.message"

func (s *Service) seal(ctx context.Context, id uuid.UUID, p person) ([]byte, error) {
	keys, err := s.in.Keys(ctx)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	return keys.Seal(place, id.String(), personal.New(string(b)))
}

func (s *Service) open(ctx context.Context, id uuid.UUID, sealed []byte) (p person, err error) {
	keys, err := s.in.Keys(ctx)
	if err != nil {
		return p, err
	}
	t, err := keys.Open(ctx, place, id.String(), sealed)
	if err != nil {
		return p, err
	}
	return p, json.Unmarshal([]byte(t.Reveal()), &p)
}

func lineOf(c inside.Class) int {
	switch c {
	case inside.CodeClass, inside.SecurityClass:
		return 1
	case inside.BulkClass:
		return 3
	}
	return 2
}

// notBefore moves a reminder out of the quiet hours. All other messages go at
// any time.
func notBefore(settings *inside.MessageSettings, c inside.Class, at time.Time) time.Time {
	if c != inside.ReminderClass && c != inside.BulkClass {
		return at
	}
	zone, err := time.LoadLocation(settings.TimeZone)
	if err != nil {
		zone = time.UTC
	}
	local := at.In(zone)
	clock, from, until := local.Format("15:04"), settings.QuietFrom, settings.QuietUntil
	if from == until {
		return at
	}
	quiet := clock >= from && clock < until
	if from > until { // over midnight
		quiet = clock >= from || clock < until
	}
	end, err := time.Parse("15:04", until)
	if !quiet || err != nil {
		return at
	}
	day := local.Day()
	if from > until && clock >= from {
		day++
	}
	return time.Date(local.Year(), local.Month(), day, end.Hour(), end.Minute(), 0, 0, zone)
}

// addMessage saves a message. It gives false when it is here already.
func addMessage(ctx context.Context, tx pgx.Tx, id uuid.UUID, kind string, class inside.Class, language string, sealed []byte, secondAt *time.Time) (bool, error) {
	second := "none"
	if secondAt != nil {
		second = "open"
	}
	done, err := tx.Exec(ctx, `
		INSERT INTO delivery.message (id, kind, class, language, sealed, second_at, second_state)
		VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT DO NOTHING`, id, kind, class, language, sealed, secondAt, second)
	return done.RowsAffected() == 1, err
}

// addSending saves one way of a message and gives its number.
func addSending(ctx context.Context, q database.Querier, message uuid.UUID, kind string, class inside.Class, connection, to string, second bool, at time.Time, bulk *uuid.UUID) (id uuid.UUID, err error) {
	err = q.QueryRow(ctx, `
		INSERT INTO delivery.sending (message_id, kind, line, connection, second, shown_to, state, next_at, bulk_id)
		VALUES ($1, $2, $3, $4, $5, $6, 'waiting', $7, $8) RETURNING id`,
		message, kind, lineOf(class), connection, second, personal.Hide(to, 3), at, bulk).Scan(&id)
	return id, err
}

// Take brings new messages over from the core. The messages and the place in
// the list are saved together, so none is lost and none is taken twice.
func (s *Service) Take(ctx context.Context) error {
	if ready, err := s.ready(ctx); !ready {
		return err
	}
	for {
		var from inside.Place
		if err := s.in.Pool.QueryRow(ctx, `SELECT transaction_number::text::bigint, position FROM delivery.place`).
			Scan(&from.Transaction, &from.Position); err != nil {
			return err
		}
		ask, cancel := context.WithTimeout(ctx, 10*time.Second)
		list, err := inside.Ask[[]inside.Message](ask, s.core, s.in, "GET", "/messages?after="+url.QueryEscape(from.Text()), nil)
		cancel()
		if err != nil {
			return s.away(err)
		}
		s.coreAway.Store(false)
		if len(list) == 0 {
			return nil
		}
		for _, m := range list {
			if _, known := s.rule(m.Kind); !known { // a new kind came with a new release of the core
				if err := s.Refresh(ctx); err != nil {
					return err
				}
				break
			}
		}
		if err := pgx.BeginFunc(ctx, s.in.Pool, func(tx pgx.Tx) error {
			last := list[len(list)-1].Place
			// The second server may have been faster.
			moved, err := tx.Exec(ctx, `
				UPDATE delivery.place SET transaction_number = $1, position = $2
				WHERE transaction_number = $3 AND position = $4`, last.Transaction, last.Position, from.Transaction, from.Position)
			if err != nil || moved.RowsAffected() == 0 {
				return err
			}
			for _, m := range list {
				if err := s.plan(ctx, tx, m); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
}

// plan decides which ways a message takes.
func (s *Service) plan(ctx context.Context, tx pgx.Tx, m inside.Message) error {
	r, known := s.rule(m.Kind)
	if !known {
		r = inside.Rule{Kind: m.Kind, Class: inside.PaymentClass}
	}
	who := person{Phone: m.Phone, Email: m.Email, Values: m.Values}
	sealed, err := s.seal(ctx, m.ID, who)
	if err != nil {
		return err
	}
	start := notBefore(s.now(), r.Class, time.Now())
	var ways []string
	for _, c := range r.First {
		if who.at(c) != "" {
			ways = append(ways, c)
		}
	}
	var secondAt *time.Time
	if r.Second != "" && who.at(r.Second) != "" {
		if at := start.Add(time.Duration(r.SecondAfter) * time.Second); len(ways) > 0 {
			secondAt = &at
		} else {
			ways = []string{r.Second}
		}
	}
	added, err := addMessage(ctx, tx, m.ID, m.Kind, r.Class, m.Language, sealed, secondAt)
	if err != nil || !added {
		return err
	}
	if len(ways) == 0 {
		id, err := addSending(ctx, tx, m.ID, m.Kind, r.Class, "none", "", false, start, m.Bulk)
		if err != nil {
			return err
		}
		return s.fail(ctx, tx, m.ID, id, noAddress)
	}
	for _, c := range ways {
		if _, err := addSending(ctx, tx, m.ID, m.Kind, r.Class, c, who.at(c), false, start, m.Bulk); err != nil {
			return err
		}
	}
	return nil
}

// fail ends one way. When no other way of this message is left, the second
// one is used at once.
func (s *Service) fail(ctx context.Context, q database.Querier, message, sending uuid.UUID, problem string) error {
	if _, err := q.Exec(ctx, `
		UPDATE delivery.sending SET state = 'failed', next_at = NULL, problem = $2 WHERE id = $1`, sending, problem); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `
		UPDATE delivery.message m SET second_at = clock_timestamp()
		WHERE id = $1 AND second_state = 'open'
		  AND NOT EXISTS (SELECT FROM delivery.sending s WHERE s.message_id = m.id AND s.state <> 'failed')`, message)
	return err
}

// Waits between the tries of a message that a company did not take.
var again = []time.Duration{10 * time.Second, 30 * time.Second, 2 * time.Minute, 10 * time.Minute, 30 * time.Minute}

// Waits before we ask whether a message arrived; after the last one we stop
// and it stays "sent".
var askAfter = []time.Duration{3 * time.Second, 3 * time.Second, 5 * time.Second, 10 * time.Second, 20 * time.Second, time.Minute,
	5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour, 16 * time.Hour}

type job struct {
	ID, Message uuid.UUID
	Connection  string
	Tries       int
	Class       inside.Class
	Language    string
	Sealed      []byte
	Bulk        *uuid.UUID
	Taken       bool // before, and nobody wrote down what became of it
}

// SendLine sends what waits in one line, several at the same time. What it
// takes is set aside for a minute; if this server stops, another one goes on.
func (s *Service) SendLine(ctx context.Context, line, workers int) error {
	if ready, err := s.ready(ctx); !ready {
		return err
	}
	if stopped := s.now().Stopped; len(stopped) > 0 {
		if _, err := s.in.Pool.Exec(ctx, `UPDATE delivery.sending SET state = 'failed', next_at = NULL, problem = $3 WHERE bulk_id = ANY($1) AND state = 'waiting' AND NOT taken AND line = $2`, stopped, line, stoppedByUs); err != nil {
			return err
		}
	}
	for {
		rows, err := s.in.Pool.Query(ctx, `
			UPDATE delivery.sending t SET next_at = clock_timestamp() + interval '1 minute', tries = tries + 1, taken = t.bulk_id IS NOT NULL
			FROM (SELECT id, taken FROM delivery.sending WHERE state = 'waiting' AND line = $1 AND next_at <= clock_timestamp()
			        AND (bulk_id IS NULL OR bulk_id <> ALL($3::uuid[]))
			      ORDER BY next_at LIMIT $2 FOR UPDATE SKIP LOCKED) due, delivery.message m
			WHERE t.id = due.id AND m.id = t.message_id
			RETURNING t.id, t.message_id, t.connection, t.tries, m.class, m.language, m.sealed, t.bulk_id, due.taken`, line, workers, append([]uuid.UUID{}, s.now().Held...))
		if err != nil {
			return err
		}
		jobs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[job])
		if err != nil {
			return err
		}
		var running sync.WaitGroup
		problems := make([]error, len(jobs))
		for n, j := range jobs {
			running.Go(func() { problems[n] = s.send(ctx, j) })
		}
		running.Wait()
		if err := errors.Join(problems...); err != nil || len(jobs) < workers {
			return err
		}
	}
}

func (s *Service) send(ctx context.Context, j job) error {
	if j.Class == inside.CodeClass {
		// The server stopped in the middle. The code was only in its memory, so
		// a new one goes the second way.
		return s.fail(ctx, s.in.Pool, j.Message, j.ID, interrupted)
	}
	if j.Taken {
		// The server stopped while it gave this one of many away. The company
		// may have it, so it is not given a second time.
		return s.fail(ctx, s.in.Pool, j.Message, j.ID, interrupted)
	}
	who, err := s.open(ctx, j.Message, j.Sealed)
	if err != nil {
		return err
	}
	kind := ""
	if err := s.in.Pool.QueryRow(ctx, `SELECT kind FROM delivery.message WHERE id = $1`, j.Message).Scan(&kind); err != nil {
		return err
	}
	r, _ := s.rule(kind)
	text, known := texts.Choose(r, j.Language, s.now().MainLanguage)
	if !known {
		return s.fail(ctx, s.in.Pool, j.Message, j.ID, noText)
	}
	l := letter{id: j.ID, to: who.at(j.Connection)}
	if l.title, err = texts.Fill(text.Title, who.Values); err == nil {
		l.body, err = texts.Fill(text.Body, who.Values)
	}
	if err != nil {
		return s.fail(ctx, s.in.Pool, j.Message, j.ID, noText)
	}
	err = s.hand(ctx, j.ID, j.Connection, r.TextVersion, l, true)
	var no refused
	switch {
	case err == nil:
		return nil
	case errors.As(err, &no) || j.Tries > len(again) || j.Bulk != nil && !notTaken(err):
		return s.fail(context.WithoutCancel(ctx), s.in.Pool, j.Message, j.ID, problemOf(err))
	}
	if ctx.Err() != nil && j.Bulk == nil {
		return nil // stopping; the next server takes it after a minute
	}
	_, err = s.in.Pool.Exec(context.WithoutCancel(ctx), `UPDATE delivery.sending SET next_at = $2, problem = $3, taken = false WHERE id = $1 AND state = 'waiting'`,
		j.ID, notBefore(s.now(), j.Class, time.Now().Add(again[j.Tries-1])), problemOf(err))
	return err
}

// hand gives a finished text to the company and notes that it was taken.
func (s *Service) hand(ctx context.Context, sending uuid.UUID, connection string, version int, l letter, keepTest bool) error {
	out, c, err := s.sender(ctx, connection)
	if err != nil {
		return before{err}
	}
	reference, err := out.send(ctx, l)
	if err != nil {
		return err
	}
	var ask *time.Time
	if c.Reports && reference != "" {
		at := time.Now().Add(askAfter[0])
		ask = &at
	}
	var text *string
	if keepTest && c.Sender == "test" {
		text = &l.body
	}
	// The message is out. This must be written also when the program stops now.
	_, err = s.in.Pool.Exec(context.WithoutCancel(ctx), `
		UPDATE delivery.sending SET state = 'sent', sent_at = clock_timestamp(), next_at = $2, tries = 0,
			reference = $3, text_version = $4, problem = '', test_text = $5 WHERE id = $1`, sending, ask, reference, version, text)
	return err
}

// AskArrived asks the companies what became of the messages they took.
func (s *Service) AskArrived(ctx context.Context) error {
	if ready, err := s.ready(ctx); !ready {
		return err
	}
	for {
		rows, err := s.in.Pool.Query(ctx, `
			UPDATE delivery.sending t SET next_at = clock_timestamp() + interval '1 minute', tries = tries + 1
			FROM (SELECT id FROM delivery.sending WHERE state = 'sent' AND next_at <= clock_timestamp()
			      ORDER BY next_at LIMIT 20 FOR UPDATE SKIP LOCKED) due
			WHERE t.id = due.id RETURNING t.id, t.message_id, t.connection, t.reference, t.tries`)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[asked])
		if err != nil {
			return err
		}
		var running sync.WaitGroup
		problems := make([]error, len(list))
		for n, a := range list {
			running.Go(func() { _, problems[n] = s.ask(ctx, a) })
		}
		running.Wait()
		if err := errors.Join(problems...); err != nil || len(list) < 20 {
			return err
		}
	}
}

type asked struct {
	ID, Message uuid.UUID
	Connection  string
	Reference   string
	Tries       int
}

// ask notes what the company says. No answer leaves the message "sent".
func (s *Service) ask(ctx context.Context, a asked) (state, error) {
	now := sent
	if out, _, err := s.sender(ctx, a.Connection); err == nil {
		short, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if found, err := out.arrived(short, a.Reference); err == nil {
			now = found
		}
	}
	switch now {
	case delivered:
		_, err := s.in.Pool.Exec(ctx, `
			UPDATE delivery.sending SET state = 'delivered', delivered_at = clock_timestamp(), next_at = NULL WHERE id = $1 AND state = 'sent'`, a.ID)
		return now, err
	case failed:
		return now, s.fail(ctx, s.in.Pool, a.Message, a.ID, notArrived)
	}
	var next *time.Time
	if a.Tries < len(askAfter) {
		at := time.Now().Add(askAfter[max(a.Tries, 0)])
		next = &at
	}
	_, err := s.in.Pool.Exec(ctx, `UPDATE delivery.sending SET next_at = $2 WHERE id = $1 AND state = 'sent'`, a.ID, next)
	return now, err
}

type open struct {
	ID       uuid.UUID
	Kind     string
	Class    inside.Class
	Language string
	Sealed   []byte
}

// UseSecond looks at the messages whose time for the first way is over.
func (s *Service) UseSecond(ctx context.Context) error {
	if ready, err := s.ready(ctx); !ready {
		return err
	}
	rows, err := s.in.Pool.Query(ctx, `
		UPDATE delivery.message m SET second_at = clock_timestamp() + interval '10 seconds'
		FROM (SELECT id FROM delivery.message WHERE second_state = 'open' AND second_at <= clock_timestamp()
		      ORDER BY second_at LIMIT 50 FOR UPDATE SKIP LOCKED) due
		WHERE m.id = due.id RETURNING m.id, m.kind, m.class, m.language, m.sealed`)
	if err != nil {
		return err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[open])
	if err != nil {
		return err
	}
	var running sync.WaitGroup
	problems := make([]error, len(list))
	for n, m := range list {
		running.Go(func() { problems[n] = s.second(ctx, m) })
	}
	running.Wait()
	return errors.Join(problems...)
}

func (s *Service) second(ctx context.Context, m open) error {
	needed, err := s.secondNeeded(ctx, m)
	if err != nil {
		return err
	}
	r, _ := s.rule(m.Kind)
	if !needed || r.Second == "" {
		_, err := s.decide(ctx, s.in.Pool, m.ID, "not_needed")
		return err
	}
	who, err := s.open(ctx, m.ID, m.Sealed)
	if err != nil {
		return err
	}
	if m.Class == inside.CodeClass {
		return s.secondCode(ctx, m, r, who)
	}
	return pgx.BeginFunc(ctx, s.in.Pool, func(tx pgx.Tx) error {
		if first, err := s.decide(ctx, tx, m.ID, "used"); err != nil || !first {
			return err
		}
		_, err := addSending(ctx, tx, m.ID, m.Kind, m.Class, r.Second, who.at(r.Second), true, time.Now(), nil)
		return err
	})
}

func (s *Service) decide(ctx context.Context, q database.Querier, message uuid.UUID, how string) (bool, error) {
	done, err := q.Exec(ctx, `UPDATE delivery.message SET second_state = $2, second_at = NULL WHERE id = $1 AND second_state = 'open'`, message, how)
	return done.RowsAffected() == 1, err
}

// secondNeeded: not when the message arrived, and not when a company took it
// that never reports, because then nobody can know and everybody would get
// every message twice.
func (s *Service) secondNeeded(ctx context.Context, m open) (bool, error) {
	rows, err := s.in.Pool.Query(ctx, `
		SELECT id, message_id, connection, coalesce(reference, ''), tries, state FROM delivery.sending WHERE message_id = $1`, m.ID)
	if err != nil {
		return false, err
	}
	type way struct {
		asked
		State state
	}
	ways, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (w way, err error) {
		return w, row.Scan(&w.ID, &w.Message, &w.Connection, &w.Reference, &w.Tries, &w.State)
	})
	if err != nil {
		return false, err
	}
	for _, w := range ways {
		if w.State == sent {
			if !s.connection(w.Connection).Reports {
				return false, nil
			}
			if w.State, err = s.ask(ctx, w.asked); err != nil { // the newest answer counts
				return false, err
			}
		}
		if w.State == delivered {
			return false, nil
		}
	}
	return true, nil
}
