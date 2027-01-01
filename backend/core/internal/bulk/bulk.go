// Package bulk sends one message to many clients, and messages that go out by
// themselves for an event or a date. Nothing leaves before two persons agreed
// to it. Everybody gets a message once: who gets it is read in the order of
// the keys, and the place where we are is saved together with the messages.
package bulk

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/groups"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/record"
)

// How the audit trail calls the records.
const (
	Record          = "bulk.message"
	RecordAutomatic = "bulk.automatic"
	recordRule      = "bulk.rule"
)

func Actions() []action.Definition {
	places := []action.Name{"organisation.office.view", "groups.group.view"}
	return []action.Definition{
		{Name: "bulk.message.view", Kind: action.View, Text: "See messages to many clients"},
		{Name: "bulk.message.send", Kind: action.Change, Text: "Send a message to many clients", Needs: places},
		{Name: "bulk.message.stop", Kind: action.Change, Check: action.Afterwards, Text: "Pause or stop a message to many clients at once"},
		{Name: "bulk.message.resume", Kind: action.Change, Text: "Go on with a message that was paused"},
		{Name: "bulk.message.test", Kind: action.Change, Check: action.Apart, Text: "Send a message to the own phone or email to try it"},
		{Name: "bulk.automatic.view", Kind: action.View, Text: "See messages that go out by themselves"},
		{Name: "bulk.automatic.save", Kind: action.Change, Text: "Add or change a message that goes out by itself"},
		{Name: "bulk.automatic.stop", Kind: action.Change, Check: action.Afterwards, Text: "Stop a message that goes out by itself at once"},
		{Name: "bulk.rule.view", Kind: action.View, Text: "See the price of an SMS and how fast messages to many go out"},
		{Name: "bulk.rule.save", Kind: action.Change, Text: "Change the price of an SMS and how fast messages to many go out"},
	}
}

const (
	notice    = "bulk.notice"
	offer     = "bulk.offer"
	automatic = "bulk.automatic"
)

// Kinds are the messages of this module. What goes out by itself stands
// before what was written to many, so a payment that is due is heard in time.
func Kinds() []messages.Kind {
	return []messages.Kind{messages.Wide(notice, "Notice to many clients", inside.BulkClass), messages.Wide(offer, "Offer to many clients", inside.BulkClass),
		messages.Wide(automatic, "Automatic message", inside.ReminderClass)}
}

type Module struct {
	Messages *messages.Module
	Message  *inside.Other // the program that sends them
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

// Rule gives the price of an SMS and the speed. Version 0 means that nobody
// set a price yet.
func Rule(ctx context.Context, q database.Querier) (coreapi.BulkRule, error) {
	r := coreapi.BulkRule{SmsPrice: "0", PerMinute: 6000}
	var price decimal.Decimal
	err := q.QueryRow(ctx, `SELECT sms_price, currency, per_minute, version FROM bulk.rule`).Scan(&price, &r.Currency, &r.PerMinute, &r.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		top, err := organisation.TopOffice(ctx, q)
		if err != nil {
			return r, err
		}
		r.Currency, err = organisation.OfficeCurrency(ctx, q, top)
		return r, err
	}
	r.SmsPrice = price.String()
	return r, err
}

func SaveRule(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.BulkRule) (int, error) {
	price, err := money.ParseDecimal(in.SmsPrice)
	if err != nil || price.IsNegative() || price.GreaterThan(decimal.NewFromInt(1000)) || price.Exponent() < -4 {
		return 0, httpapi.Wrong("sms_price", "amount_wrong", "this is not a price")
	}
	if _, err := organisation.ActiveCurrency(ctx, tx, "currency", in.Currency); err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: recordRule}, in.Version, map[string]error{"rule_pkey": record.Changed},
		func() (*coreapi.BulkRule, error) {
			r, err := Rule(ctx, tx)
			if err != nil || r.Version == 0 {
				return nil, err
			}
			return &r, nil
		}, func() error {
			return record.Write(ctx, tx, in.Version, `INSERT INTO bulk.rule (sms_price, currency, per_minute, change_id, version) VALUES ($1, $2, $3, $4, $5 + 1)`,
				`UPDATE bulk.rule SET sms_price = $1, currency = $2, per_minute = $3, change_id = $4, version = version + 1 WHERE version = $5`, price, in.Currency, in.PerMinute, c.ID)
		})
}

// reach turns what somebody chose into offices and clients.
func reach(ctx context.Context, q database.Querier, in coreapi.BulkContent) (r clients.Reach, err error) {
	r.Offers = in.Purpose == coreapi.BulkOffer
	nobody := []uuid.UUID{uuid.Nil}
	switch in.To {
	case coreapi.BulkOffices:
		r.Offices = nobody
		for _, top := range in.Offices {
			below, err := organisation.OfficesBelow(ctx, q, top)
			if err != nil {
				return r, err
			}
			r.Offices = append(append(r.Offices, top), below...)
		}
	case coreapi.BulkGroups:
		// A center has groups, and a group has persons.
		members, err := groups.Members(ctx, q, in.Groups...)
		if err != nil {
			return r, err
		}
		more, err := groups.Members(ctx, q, members...)
		if err != nil {
			return r, err
		}
		r.Only = append(append(nobody, members...), more...)
	}
	return r, nil
}

func check(ctx context.Context, q database.Querier, in *coreapi.BulkContent, fields []string) error {
	if err := record.Texts(map[string]*string{"name": &in.Name}); err != nil {
		return err
	}
	if !in.Purpose.Valid() || !in.To.Valid() {
		return httpapi.Wrong("to", "not_in_list", "this is not one of the choices")
	}
	for n, w := range in.Ways {
		if !w.Valid() || slices.Contains(in.Ways[:n], w) {
			return httpapi.Wrong("ways", "way_wrong", "choose SMS, email or both")
		}
	}
	if in.To != coreapi.BulkOffices {
		in.Offices = []uuid.UUID{}
	} else if names, err := organisation.OfficeNames(ctx, q, in.Offices); err != nil {
		return err
	} else if len(in.Offices) == 0 || len(names) != len(in.Offices) {
		return httpapi.Wrong("offices", "field_missing", "choose the offices, each once")
	}
	if in.To != coreapi.BulkGroups {
		in.Groups = []uuid.UUID{}
	} else if found, err := clients.Shorts(ctx, q, in.Groups); err != nil {
		return err
	} else if len(in.Groups) == 0 || len(found) != len(in.Groups) {
		return httpapi.Wrong("groups", "field_missing", "choose the groups, each once")
	} else {
		for _, g := range found {
			if g.Kind != coreapi.ClientGroupKind && g.Kind != coreapi.ClientCenterKind {
				return httpapi.Wrong("groups", "field_wrong", "this is not a group")
			}
		}
	}
	return messages.CheckWords(ctx, q, in.Texts, fields)
}

// Count says how many people a message reaches and what it costs at most.
func Count(ctx context.Context, q database.Querier, in coreapi.BulkContent) (out coreapi.BulkCount, err error) {
	if err := check(ctx, q, &in, nil); err != nil {
		return out, err
	}
	r, err := reach(ctx, q, in)
	if err != nil {
		return out, err
	}
	list, err := clients.CountReached(ctx, q, r)
	if err != nil {
		return out, err
	}
	rule, err := Rule(ctx, q)
	if err != nil {
		return out, err
	}
	sms := slices.Contains(in.Ways, coreapi.BulkSms)
	if sms && rule.Version == 0 {
		return out, problem("sms_price_missing", "nobody has set the price of an SMS yet, so the cost cannot be shown")
	}
	_, main, _, err := organisation.Languages(ctx, q)
	if err != nil {
		return out, err
	}
	for _, c := range list {
		out.People += c.People
		out.Phones += c.Phones
		out.Emails += c.Emails
		if sms {
			out.Sms += c.Phones * inside.Parts(messages.Said(in.Texts, c.Language, main, nil).Body)
		}
	}
	price, err := money.ParseDecimal(rule.SmsPrice)
	if err != nil {
		return out, err
	}
	currency, err := organisation.Currency(ctx, q, rule.Currency)
	if err != nil {
		return out, err
	}
	out.Cost, out.Currency = price.Mul(decimal.NewFromInt(int64(out.Sms))).StringFixed(int32(currency.Decimals())), rule.Currency
	return out, nil
}

// message is one row.
type message struct {
	coreapi.BulkMessage
	automatic *uuid.UUID
	after     uuid.UUID
}

const columns = `id, automatic_id, content, state, reason, people, sms, cost, currency, start_at, ended_at, reached, results, counted_at, version, after`

func read(ctx context.Context, q database.Querier, rest string, args ...any) ([]message, error) {
	rows, err := q.Query(ctx, `SELECT `+columns+` FROM bulk.message `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (m message, err error) {
		var content, results []byte
		var cost decimal.Decimal
		if err = r.Scan(&m.Id, &m.automatic, &content, &m.State, &m.Reason, &m.People, &m.Sms, &cost, &m.Currency, &m.StartAt, &m.EndedAt, &m.Reached, &results, &m.CountedAt, &m.Version, &m.after); err != nil {
			return m, err
		}
		m.Cost = cost.String()
		return m, errors.Join(json.Unmarshal(content, &m.Content), json.Unmarshal(results, &m.Results))
	})
}

func one(ctx context.Context, q database.Querier, id uuid.UUID) (*message, error) {
	list, err := read(ctx, q, `WHERE id = $1`, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// List gives the newest messages that somebody wrote.
func List(ctx context.Context, q database.Querier) ([]coreapi.BulkMessage, error) {
	list, err := read(ctx, q, `WHERE automatic_id IS NULL ORDER BY id DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	out := make([]coreapi.BulkMessage, len(list))
	for n, m := range list {
		currency, err := organisation.Currency(ctx, q, m.Currency)
		if err != nil {
			return nil, err
		}
		cost, err := money.ParseDecimal(m.Cost)
		if err != nil {
			return nil, err
		}
		m.Cost = cost.StringFixed(int32(currency.Decimals()))
		if m.Content.To == coreapi.BulkOffices {
			names, err := organisation.OfficeNames(ctx, q, m.Content.Offices)
			if err != nil {
				return nil, err
			}
			list := []string{}
			for _, id := range m.Content.Offices {
				list = append(list, names[id])
			}
			m.OfficeNames = &list
		}
		if m.Content.To == coreapi.BulkGroups {
			names, err := clients.Shorts(ctx, q, m.Content.Groups)
			if err != nil {
				return nil, err
			}
			list := []string{}
			for _, id := range m.Content.Groups {
				list = append(list, names[id].Name)
			}
			m.GroupNames = &list
		}
		out[n] = m.BulkMessage
	}
	return out, nil
}

// Names gives the names of messages for the audit trail.
func Names(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	rows, err := q.Query(ctx, `SELECT id, content->>'name' FROM bulk.message WHERE id = ANY($1) UNION ALL SELECT id, content->>'name' FROM bulk.automatic WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]string{}
	var id uuid.UUID
	var name string
	_, err = pgx.ForEachRow(rows, []any{&id, &name}, func() error { out[id] = name; return nil })
	return out, err
}

// grew says whether more would be sent than the two persons saw.
func grew(now, seen int) bool { return now > seen+seen/20 }

// Send starts a message. It runs when it is asked for and again with the yes
// of the second person, so both saw a count that still holds.
func Send(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.BulkMessageInput) (int, error) {
	if err := record.NewID(id, 0); err != nil {
		return 0, err
	}
	now, err := Count(ctx, tx, in.Content)
	if err != nil {
		return 0, err
	}
	if err := check(ctx, tx, &in.Content, nil); err != nil {
		return 0, err
	}
	seen, err := money.ParseDecimal(in.Cost)
	if err != nil {
		return 0, httpapi.Wrong("cost", "amount_wrong", "this is not an amount")
	}
	cost, err := money.ParseDecimal(now.Cost)
	if err != nil {
		return 0, err
	}
	if now.People == 0 {
		return 0, problem("bulk_nobody", "no client would get this message")
	}
	if in.Currency != now.Currency || grew(now.People, in.People) || grew(now.Sms, in.Sms) || cost.GreaterThan(seen.Mul(decimal.RequireFromString("1.05"))) {
		return 0, problem("bulk_grew", "more people or a higher cost than was shown; count again")
	}
	if in.StartAt != nil && in.StartAt.After(time.Now().AddDate(0, 3, 0)) {
		return 0, httpapi.Wrong("start_at", "day_wrong", "choose a time in the next three months")
	}
	content, err := json.Marshal(in.Content)
	if err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: Record, ID: id}, 0, map[string]error{"message_pkey": record.Changed},
		func() (*message, error) { return one(ctx, tx, id) }, func() error {
			_, err := tx.Exec(ctx, `INSERT INTO bulk.message (id, content, state, people, sms, cost, currency, start_at, change_id, version) VALUES ($1, $2, 'waiting', $3, $4, $5, $6, coalesce($7, clock_timestamp()), $8, 1)`,
				id, content, now.People, now.Sms, cost, now.Currency, in.StartAt, c.ID)
			return err
		})
}

// held locks a message that somebody wrote.
func held(ctx context.Context, tx pgx.Tx, id uuid.UUID) (*message, error) {
	if _, err := tx.Exec(ctx, `SELECT FROM bulk.message WHERE id = $1 FOR UPDATE`, id); err != nil {
		return nil, err
	}
	m, err := one(ctx, tx, id)
	if err == nil && (m == nil || m.automatic != nil) {
		err = record.NotFound
	}
	return m, err
}

// Hold pauses a message or ends it for good. It counts within seconds, also
// for what waits at the program that sends.
func Hold(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.BulkHold) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	m, err := held(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if m.State == coreapi.BulkStopped || m.State == coreapi.BulkPaused && !in.Stop {
		return 0, problem("bulk_over", "this message is paused or over already")
	}
	to := coreapi.BulkPaused
	if in.Stop {
		to = coreapi.BulkStopped
	}
	return record.Save(ctx, tx, c, audit.Line{Record: Record, ID: id}, in.Version, nil, func() (*message, error) { return one(ctx, tx, id) }, func() error {
		_, err := tx.Exec(ctx, `UPDATE bulk.message SET state = $2, reason = $3, ended_at = CASE WHEN $2 = 'stopped' THEN clock_timestamp() END, change_id = $4, version = version + 1 WHERE id = $1`, id, to, in.Reason, c.ID)
		return err
	})
}

// Resume goes on where the message was paused.
func Resume(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.BulkResume) (int, error) {
	m, err := held(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if m.State != coreapi.BulkPaused {
		return 0, problem("bulk_not_paused", "this message is not paused")
	}
	return record.Save(ctx, tx, c, audit.Line{Record: Record, ID: id}, in.Version, nil, func() (*message, error) { return one(ctx, tx, id) }, func() error {
		_, err := tx.Exec(ctx, `UPDATE bulk.message SET state = 'waiting', reason = NULL, change_id = $2, version = version + 1 WHERE id = $1`, id, c.ID)
		return err
	})
}

// Held gives the messages that the sending program must hold back, and those
// that ended for good.
func Held(ctx context.Context, q database.Querier) (paused, stopped []uuid.UUID, err error) {
	rows, err := q.Query(ctx, `SELECT id, state FROM bulk.message WHERE state IN ('paused', 'stopped') AND (ended_at IS NULL OR ended_at > now() - interval '30 days')`)
	if err != nil {
		return nil, nil, err
	}
	var id uuid.UUID
	var state coreapi.BulkState
	_, err = pgx.ForEachRow(rows, []any{&id, &state}, func() error {
		if state == coreapi.BulkPaused {
			paused = append(paused, id)
		} else {
			stopped = append(stopped, id)
		}
		return nil
	})
	return paused, stopped, err
}
