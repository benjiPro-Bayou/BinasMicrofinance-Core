package bulk

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
)

// Institution is where a message goes out.
type Institution = *program.Institution

// most is how many clients one step hands over, so each step is short.
const most = 500

// person is the next who gets a message. The key is what the message is
// about: a client, a loan or a deposit.
type person struct {
	key, client uuid.UUID
	values      map[string]string
}

// HandOver gives the next clients their message, as many as the speed allows.
// It says whether there is more to do. One server does it at a time.
func (m *Module) HandOver(ctx context.Context, i Institution) (more bool, err error) {
	keys, err := i.Keys(ctx)
	if err != nil {
		return false, err
	}
	err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		var since int // milliseconds
		err := tx.QueryRow(ctx, `SELECT (extract(epoch FROM clock_timestamp() - at) * 1000)::bigint FROM bulk.pace FOR UPDATE SKIP LOCKED`).Scan(&since)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		rule, err := Rule(ctx, tx)
		if err != nil {
			return err
		}
		// After a rest nothing is made up for: at most three seconds count.
		limit := min(min(since, 3000)*rule.PerMinute/60000, most)
		if limit < 1 {
			return nil
		}
		list, err := read(ctx, tx, `WHERE state IN ('waiting', 'sending') AND start_at <= clock_timestamp() ORDER BY handed_at NULLS FIRST, id LIMIT 1 FOR UPDATE SKIP LOCKED`)
		if err != nil || len(list) == 0 {
			return err
		}
		more = true
		if _, err := tx.Exec(ctx, `UPDATE bulk.pace SET at = clock_timestamp()`); err != nil {
			return err
		}
		return m.step(ctx, tx, keys, list[0], limit)
	})
	return more, err
}

func (m *Module) step(ctx context.Context, tx pgx.Tx, keys *personal.Keys, x message, limit int) error {
	kind, rule, err := kindOf(ctx, tx, x)
	if err != nil {
		return err
	}
	list, yes, err := next(ctx, tx, x, rule, limit)
	if err != nil {
		return err
	}
	_, main, _, err := organisation.Languages(ctx, tx)
	if err != nil {
		return err
	}
	sms, email := false, false
	for _, w := range x.Content.Ways {
		sms, email = sms || w == coreapi.BulkSms, email || w == coreapi.BulkEmail
	}
	after, reached := x.after, 0
	for _, p := range list {
		after = p.key
		if !yes[p.client] {
			continue // no client any more, or an offer without a yes
		}
		phone, mail, language, err := clients.Contact(ctx, tx, keys, p.client)
		if err != nil {
			return err
		}
		to := messages.To{}
		if sms {
			to.Phone = phone
		}
		if email {
			to.Email = mail
		}
		if err := m.Messages.SendOne(ctx, tx, keys, messages.One{Bulk: x.Id, Client: p.client, Kind: kind, To: to, Words: messages.Said(x.Content.Texts, language, main, p.values)}); err != nil {
			return err
		}
		reached++
	}
	state := coreapi.BulkSending
	if len(list) < limit {
		state = coreapi.BulkDone
	}
	_, err = tx.Exec(ctx, `UPDATE bulk.message SET state = $2, after = $3, reached = reached + $4, handed_at = clock_timestamp(), ended_at = CASE WHEN $2 = 'done' THEN clock_timestamp() END, counted_at = CASE WHEN $2 = 'done' THEN NULL ELSE counted_at END WHERE id = $1`,
		x.Id, state, after, reached)
	return err
}

// event is what an automatic message is about.
type event struct {
	when coreapi.AutomaticWhen
	on   day.Date
}

func kindOf(ctx context.Context, q database.Querier, x message) (string, *event, error) {
	if x.automatic == nil {
		if x.Content.Purpose == coreapi.BulkOffer {
			return offer, nil, nil
		}
		return notice, nil, nil
	}
	var e event
	err := q.QueryRow(ctx, `SELECT x.content->>'when', m.event_on FROM bulk.message m JOIN bulk.automatic x ON x.id = m.automatic_id WHERE m.id = $1`, x.Id).Scan(&e.when, &e.on)
	return automatic, &e, err
}

// next gives who comes after the place where we are, and who of them may get
// the message. A permission counts at this moment, not when it was planned.
func next(ctx context.Context, q database.Querier, x message, e *event, limit int) (list []person, yes map[uuid.UUID]bool, err error) {
	offers := x.Content.Purpose == coreapi.BulkOffer
	var ids []uuid.UUID
	switch {
	case e != nil && e.when == coreapi.BeforePayment:
		due, err := loans.UpcomingOn(ctx, q, e.on, x.after, limit)
		if err != nil {
			return nil, nil, err
		}
		for _, l := range due {
			list, ids = append(list, person{l.Loan, l.Client, map[string]string{"amount": l.Amount, "date": e.on.String(), "loan": end(l.Number)}}), append(ids, l.Client)
		}
	case e != nil && e.when == coreapi.BeforeDepositEnd:
		ending, err := accounts.DepositsEnding(ctx, q, e.on, x.after, limit)
		if err != nil {
			return nil, nil, err
		}
		for _, d := range ending {
			list, ids = append(list, person{d.Account, d.Client, map[string]string{"date": e.on.String(), "account": end(d.Number)}}), append(ids, d.Client)
		}
	default:
		r, err := reach(ctx, q, x.Content)
		if err != nil {
			return nil, nil, err
		}
		if e != nil && e.when == coreapi.AfterJoining {
			r.Joined = &e.on
		}
		if e != nil && e.when == coreapi.Birthday {
			r.Born = &e.on
		}
		found, err := clients.Reached(ctx, q, r, x.after, limit)
		yes = map[uuid.UUID]bool{}
		for _, id := range found {
			list, yes[id] = append(list, person{key: id, client: id}), true
		}
		return list, yes, err
	}
	yes, err = clients.SaidYes(ctx, q, ids, offers)
	return list, yes, err
}

// end: others may read a message, so it does not show a whole number.
func end(number string) string { return number[max(len(number)-4, 0):] }

// CountResults asks what became of the messages that are not old yet: often
// at first, then less and less.
func (m *Module) CountResults(ctx context.Context, i Institution) error {
	rows, err := i.Pool.Query(ctx, `SELECT id FROM bulk.message WHERE handed_at IS NOT NULL AND (state IN ('waiting', 'sending', 'paused') OR ended_at > now() - interval '14 days')
		AND (counted_at IS NULL OR counted_at < now() - greatest(interval '10 seconds', (now() - coalesce(ended_at, now())) / 50)) ORDER BY counted_at NULLS FIRST LIMIT 20`)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil || len(ids) == 0 {
		return err
	}
	short, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	counts, err := inside.Ask[[]inside.BulkCount](short, m.Message, i, "POST", "/bulk-counts", ids)
	if errors.Is(err, inside.ErrAway) {
		return nil // the last numbers stay
	}
	if err != nil {
		return err
	}
	there, opened, err := messages.InApp(ctx, i.Pool, ids)
	if err != nil {
		return err
	}
	for _, id := range ids {
		results := []coreapi.BulkResult{{Way: coreapi.ResultApp, Sent: there[id], Arrived: there[id], Opened: opened[id]}}
		for _, way := range []coreapi.BulkResultWay{coreapi.ResultSms, coreapi.ResultEmail} {
			r, any := coreapi.BulkResult{Way: way}, false
			for _, c := range counts {
				if c.Bulk != id || c.Connection != string(way) {
					continue
				}
				any = true
				switch c.State {
				case "waiting":
					r.Waiting += c.Count
				case "failed":
					r.Failed += c.Count
				case "delivered":
					r.Arrived += c.Count
					r.Sent += c.Count
				default:
					r.Sent += c.Count
				}
			}
			if any {
				results = append(results, r)
			}
		}
		b, err := json.Marshal(results)
		if err != nil {
			return err
		}
		if _, err := i.Pool.Exec(ctx, `UPDATE bulk.message SET results = $2, counted_at = clock_timestamp() WHERE id = $1`, id, b); err != nil {
			return err
		}
	}
	return nil
}

// Test sends a message to who asks and to nobody else.
func Test(in coreapi.BulkTest) (coreapi.ConnectionName, coreapi.ConnectionTest, error) {
	texts := []coreapi.MessageText{in.Text}
	if !in.Way.Valid() {
		return "", coreapi.ConnectionTest{}, httpapi.Wrong("way", "way_wrong", "choose SMS or email")
	}
	if texts[0].Title == "" {
		texts[0].Title = "-"
	}
	name := coreapi.ConnectionNameSms
	if in.Way == coreapi.BulkEmail {
		name = coreapi.ConnectionNameEmail
	}
	return name, coreapi.ConnectionTest{Title: texts[0].Title, Text: texts[0].Body}, nil
}
