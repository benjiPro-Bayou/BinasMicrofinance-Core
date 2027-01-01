package devices

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// registration is a client on a phone, with what the phone is.
type registration struct {
	coreapi.PhoneRegistration
	client, office uuid.UUID
	number         string
	key, hint      []byte
	system         string
	systemVersion  string
	appVersion     string
	firstAt        time.Time
	erased         bool
	files          []uuid.UUID
	lowerUntil     *day.Date
	checkedBy      *coreapi.PhoneChecked
	note           *string
	decidedBy      *uuid.UUID
}

func last4(number string) string { return number[len(number)-4:] }

func read(ctx context.Context, q database.Querier, rest string, args ...any) ([]registration, error) {
	rows, err := q.Query(ctx, `
		SELECT r.id, r.phone_id, r.client_id, r.office_id, r.kind, r.state, r.proof, r.files, r.crowded, r.visit, r.started_at, r.active_at, r.ended_at, r.lower_until, r.reason, r.checked_by, r.note, r.decided_by, r.version,
			p.number, p.public_key, p.hint, coalesce(p.model, ''), coalesce(p.system, ''), coalesce(p.system_version, ''), coalesce(p.app_version, ''), p.changed_system, p.changed_app, p.first_at, p.last_at, p.erased_at IS NOT NULL
		FROM devices.registration r JOIN devices.phone p ON p.id = r.phone_id `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (r registration, err error) {
		err = row.Scan(&r.Id, &r.PhoneId, &r.client, &r.office, &r.Kind, &r.State, &r.Proof, &r.files, &r.Crowded, &r.Visit, &r.StartedAt, &r.ActiveAt, &r.EndedAt, &r.lowerUntil, &r.Reason, &r.checkedBy, &r.note, &r.decidedBy, &r.Version,
			&r.number, &r.key, &r.hint, &r.Model, &r.system, &r.systemVersion, &r.appVersion, &r.ChangedSystem, &r.ChangedApp, &r.firstAt, &r.LastAt, &r.erased)
		if err == nil {
			r.Last4 = last4(r.number)
		}
		return r, err
	})
}

func one(ctx context.Context, q database.Querier, id uuid.UUID, lock string) (*registration, error) {
	list, err := read(ctx, q, `WHERE r.id = $1 `+lock, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// line is what the audit trail keeps. The number of the phone is not whole.
func line(ctx context.Context, q database.Querier, id uuid.UUID) (*map[string]any, error) {
	r, err := one(ctx, q, id, "")
	if err != nil || r == nil {
		return nil, err
	}
	names, err := clients.Names(ctx, q, []uuid.UUID{r.client})
	if err != nil {
		return nil, err
	}
	v := map[string]any{"name": strings.TrimSpace(r.Model+" "+r.Last4) + ", " + names[r.client], "client": r.client, "phone": r.PhoneId, "state": r.State, "kind": r.Kind}
	for key, value := range map[string]*string{"proof": (*string)(r.Proof), "reason": (*string)(r.Reason), "checked_by": (*string)(r.checkedBy), "note": r.note} {
		if value != nil {
			v[key] = *value
		}
	}
	if r.lowerUntil != nil {
		v["lower_until"] = *r.lowerUntil
	}
	if r.Visit {
		v["visit"] = true
	}
	if len(r.files) > 0 {
		v["files"] = len(r.files)
	}
	return &v, nil
}

// save writes what a change does to a registration, with its audit line.
func save(ctx context.Context, tx pgx.Tx, c change.Record, r registration, set string, args ...any) (int, error) {
	return record.Save(ctx, tx, c, audit.Line{Record: Registration, ID: r.Id, Office: r.office}, r.Version, nil, func() (*map[string]any, error) { return line(ctx, tx, r.Id) }, func() error {
		done, err := tx.Exec(ctx, `UPDATE devices.registration SET `+set+`, change_id = $2, version = version + 1 WHERE id = $1 AND version = $3`, append([]any{r.Id, c.ID, r.Version}, args...)...)
		if err == nil && done.RowsAffected() == 0 {
			err = record.ErrVersion
		}
		return err
	})
}

// end takes a phone out of use. Everybody signed in on it is out at once,
// because each request looks at the registration.
func end(ctx context.Context, tx pgx.Tx, c change.Record, r registration, state coreapi.PhoneState, why coreapi.PhoneEnd, note *string) error {
	_, err := save(ctx, tx, c, r, `state = $4, reason = $5, note = $6, ended_at = clock_timestamp()`, state, why, note)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE devices.session SET ended_at = clock_timestamp() WHERE registration_id = $1 AND ended_at IS NULL`, r.Id)
	if err == nil {
		_, err = tx.Exec(ctx, `UPDATE devices.attempt SET step = 'refused' WHERE registration_id = $1 AND step <> 'done'`, r.Id)
	}
	return err
}

// hold keeps two things about the phones of one client from running together.
func hold(ctx context.Context, tx pgx.Tx, client uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7310024, hashtext($1::text))`, client.String())
	return err
}

// others counts the clients who use a phone now, without one of them.
func others(ctx context.Context, q database.Querier, phone, client uuid.UUID) (n int, err error) {
	return n, q.QueryRow(ctx, `SELECT count(DISTINCT client_id) FROM devices.registration WHERE phone_id = $1 AND client_id <> $2 AND state = 'active'`, phone, client).Scan(&n)
}

// letIn opens a phone for a client, and ends every other phone of the client.
// A phone with many clients waits for staff, who can let it in all the same.
func (m *Module) letIn(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, r registration, by *uuid.UUID, note *string, papers []uuid.UUID) (in bool, err error) {
	rule, err := Rule(ctx, tx)
	if err != nil {
		return false, err
	}
	all, err := clients.Shorts(ctx, tx, []uuid.UUID{r.client})
	if err != nil {
		return false, err
	}
	if all[r.client].Status != coreapi.ClientActive {
		if by != nil {
			return false, errClosed
		}
		return false, noClosed
	}
	if by == nil {
		n, err := others(ctx, tx, r.PhoneId, r.client)
		if err != nil {
			return false, err
		}
		if n >= rule.Clients {
			if _, err := save(ctx, tx, c, r, `crowded = true, state = 'waiting'`); err != nil {
				return false, err
			}
			return false, m.alert(ctx, tx, k, coreapi.AlertManyClients, coreapi.HappenedWaits, r)
		}
	}
	rest, err := read(ctx, tx, `WHERE r.client_id = $1 AND r.id <> $2 AND r.state IN ('started', 'waiting', 'active') AND (r.kind = 'web') = $3 ORDER BY r.id FOR UPDATE OF r`, r.client, r.Id, r.web())
	if err != nil {
		return false, err
	}
	for _, old := range rest {
		state := coreapi.PhoneRefused
		if old.State == coreapi.PhoneActive {
			state = coreapi.PhoneRemoved
		}
		if err := end(ctx, tx, c, old, state, coreapi.EndReplaced, nil); err != nil {
			return false, err
		}
	}
	var lower *day.Date
	var had bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM devices.registration WHERE client_id = $1 AND id <> $2 AND active_at IS NOT NULL)`, r.client, r.Id).Scan(&had); err != nil {
		return false, err
	}
	if (had || r.ActiveAt != nil) && rule.LowerDays > 0 {
		last := c.BusinessDate.Add(rule.LowerDays - 1)
		lower = &last
	}
	if _, err := save(ctx, tx, c, r, `state = 'active', active_at = clock_timestamp(), ended_at = NULL, reason = NULL, crowded = false, visit = false, lower_until = $4, decided_by = $5, note = $6, files = files || $7`,
		lower, by, note, slices.Clip(append([]uuid.UUID{}, papers...))); err != nil {
		return false, err
	}
	// What a client chose while joining counts from now on.
	if _, err := tx.Exec(ctx, `
		INSERT INTO devices.access AS s (client_id, username, password, pin)
		SELECT client_id, username, password, pin FROM devices.attempt WHERE registration_id = $1 AND kind IN ('join', 'web_join') AND step = 'waiting'
		ON CONFLICT (client_id) DO UPDATE SET username = excluded.username, password = excluded.password, pin = coalesce(excluded.pin, s.pin),
			password_wrong = 0, password_until = NULL, pin_wrong = 0, pin_until = NULL, pin_locks = 0, set_at = now()`, r.Id); err != nil {
		if database.Constraint(err) == "access_username" {
			return false, problem("phone_username", "somebody else took this user name meanwhile; the client has to join again")
		}
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE devices.access s SET pin = a.pin, set_at = now() FROM devices.attempt a WHERE a.registration_id = $1 AND a.kind = 'new_phone' AND a.pin IS NOT NULL AND s.client_id = a.client_id AND s.pin IS NULL`, r.Id); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE devices.attempt SET step = 'done', password = NULL, pin = NULL WHERE registration_id = $1`, r.Id); err != nil {
		return false, err
	}
	words := ""
	if lower != nil {
		words = "Until " + lower.Words() + " at most " + *rule.Currency + " " + rule.DayMost + " can leave in one day."
	}
	about, fields := opened, map[string]string{"model": r.Model, "lower": words}
	if r.web() {
		about, fields = webOpened, map[string]string{"lower": words}
	}
	_, err = m.Tell(ctx, tx, k, r.client, about, func(string) map[string]string { return fields })
	return true, err
}

var alertWords = map[coreapi.PhoneAlertKind]string{coreapi.AlertManyClients: "Many clients on one phone", coreapi.AlertChangedSystem: "Changed system", coreapi.AlertChangedApp: "Changed app",
	coreapi.AlertStoppedByClient: "The client stopped a new phone", coreapi.AlertPinLocked: "PIN locked three times"}

// alert tells the staff, once until somebody looked at it.
func (m *Module) alert(ctx context.Context, tx pgx.Tx, k *personal.Keys, kind coreapi.PhoneAlertKind, happened coreapi.PhoneAlertHappened, r registration) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	done, err := tx.Exec(ctx, `INSERT INTO devices.alert (id, kind, phone_id, registration_id, client_id, office_id, happened) VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT DO NOTHING`, id, kind, r.PhoneId, r.Id, r.client, r.office, happened)
	if err != nil || done.RowsAffected() == 0 {
		return err
	}
	return m.Those(ctx, tx, k, looksAtAlerts, nil, alertMade, map[string]string{"last4": r.Last4, "what": alertWords[kind]})
}

// lower is the limit that counts for a phone today, if there is one.
func lower(r registration, rule coreapi.PhoneRule, today day.Date) (yes bool, until *day.Date) {
	if r.ChangedSystem && rule.ChangedSystem == coreapi.SystemLower {
		return true, nil
	}
	if r.lowerUntil != nil && !r.lowerUntil.Before(today) {
		return true, r.lowerUntil
	}
	return false, nil
}

// checkPayment holds the lower limit of a new phone or of one with a changed
// system, for everything that left from the app on this day together.
func checkPayment(ctx context.Context, tx pgx.Tx, c change.Record, p accounts.Payment) (accounts.After, error) {
	if p.Channel != coreapi.ChannelApp && p.Channel != coreapi.ChannelWeb || !p.Amount.IsNegative() || p.To == p.Client || p.Kind != coreapi.MoveWithdrawal && p.Kind != coreapi.MoveTransfer {
		return nil, nil
	}
	if err := hold(ctx, tx, p.Client); err != nil {
		return nil, err
	}
	list, err := read(ctx, tx, `WHERE r.client_id = $1 AND r.state = 'active' AND (r.kind = 'web') = $2`, p.Client, p.Channel == coreapi.ChannelWeb)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	rule, err := Rule(ctx, tx)
	if err != nil {
		return nil, err
	}
	yes, until := lower(list[0], rule, c.BusinessDate)
	if !yes {
		return nil, nil
	}
	words := ""
	if until != nil {
		words = " until " + until.Words()
	}
	no := errLower(rule.DayMost, *rule.Currency, words)
	if p.Currency != *rule.Currency { // nobody can add that up with the rest
		return nil, no
	}
	taken, err := accounts.TakenBy(ctx, tx, p.Client, p.Currency, c.BusinessDate)
	if err != nil {
		return nil, err
	}
	sum := p.Amount.Neg()
	for _, t := range taken {
		if t.Channel == p.Channel && t.Day == c.BusinessDate {
			sum = sum.Add(t.Amount)
		}
	}
	if sum.GreaterThan(decimal.RequireFromString(rule.DayMost)) {
		return nil, no
	}
	return nil, nil
}

// use is a line about what was done with a phone.
type use struct {
	phone        uuid.UUID
	registration *uuid.UUID
	client       *uuid.UUID
	what         coreapi.PhoneUseWhat
	result       coreapi.PhoneUseResult
	text, origin string
	change       *uuid.UUID
}

func (r registration) used(what coreapi.PhoneUseWhat, result coreapi.PhoneUseResult, origin string) use {
	return use{phone: r.PhoneId, registration: &r.Id, client: &r.client, what: what, result: result, origin: origin}
}

func note(ctx context.Context, q database.Querier, u use) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	var phone *uuid.UUID
	if u.phone != uuid.Nil {
		phone = &u.phone
	}
	if len(u.origin) > 100 {
		u.origin = u.origin[:100]
	}
	_, err = q.Exec(ctx, `INSERT INTO devices.use (id, phone_id, registration_id, client_id, what, result, text, origin, change_id) VALUES ($1, $2, $3, $4, $5, $6, nullif($7, ''), nullif($8, ''), $9)`,
		id, phone, u.registration, u.client, u.what, u.result, u.text, u.origin, u.change)
	return err
}

// Made says which phone made a change, and with a payment how much. What the
// app does for a client calls it in the same transaction.
func Made(ctx context.Context, tx pgx.Tx, c change.Record, registration uuid.UUID, text string, amount *decimal.Decimal, currency *string) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	what := coreapi.UseChange
	if amount != nil {
		what = coreapi.UsePayment
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO devices.use (id, phone_id, registration_id, client_id, what, result, text, amount, currency, change_id)
		SELECT $1, phone_id, id, client_id, $3, 'done', nullif($4, ''), $5, $6, $7 FROM devices.registration WHERE id = $2`, id, registration, what, text, amount, currency, c.ID)
	return err
}

// place is how the audit trail calls where a change came from.
func (r registration) place() string {
	if r.web() {
		return "online banking"
	}
	return "phone " + r.Last4
}

// clientChange starts a change that a client makes. The trail names the phone.
func clientChange(ctx context.Context, tx pgx.Tx, r registration, name action.Name) (change.Record, error) {
	date, err := organisation.HoldBusinessDate(ctx, tx)
	if err != nil {
		return change.Record{}, err
	}
	return change.Direct(ctx, tx, name, change.Actor{Kind: change.Client, ID: r.client, Origin: r.place()}, date, change.OwnAccount)
}

// byClient does the same and writes it into the history of the phone.
func byClient(ctx context.Context, tx pgx.Tx, r registration, name action.Name, what coreapi.PhoneUseWhat, text string) (change.Record, error) {
	c, err := clientChange(ctx, tx, r, name)
	if err != nil {
		return c, err
	}
	u := r.used(what, coreapi.UseDone, "")
	u.text, u.change = text, &c.ID
	return c, note(ctx, tx, u)
}

// answered runs work in a transaction and gives back a no that the work has
// written down.
func answered(ctx context.Context, pool *pgxpool.Pool, work func(tx pgx.Tx) (no error, err error)) error {
	var refused error
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) (err error) {
		refused, err = work(tx)
		return err
	})
	return errors.Join(err, refused)
}
