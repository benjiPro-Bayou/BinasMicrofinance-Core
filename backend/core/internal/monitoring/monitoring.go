// Package monitoring looks at the payments of clients for the compliance
// office. Rules find what is unusual, an alert has an owner and a decision, and
// a case holds what was found out. Nobody else may hear that a case exists:
// the views of alerts and cases are secret in the catalogue of actions, so the
// audit trail and the counts of requests leave them out.
package monitoring

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
)

// The names of the records in the audit trail.
const (
	AlertRecord = "monitoring.alert"
	CaseRecord  = "monitoring.case"
	LargeRecord = "monitoring.large"
	HeldRecord  = "monitoring.payment"
	ruleRecord  = "monitoring.rule"
)

// Who decides alerts and cases can own them.
const (
	decidesAlerts action.Name = "monitoring.alert.decide"
	decidesCases  action.Name = "monitoring.case.decide"
	decidesHeld   action.Name = "monitoring.payment.decide"
	savesLarge    action.Name = "monitoring.large.save"
)

const (
	yours    = "monitoring.yours"
	late     = "monitoring.late"
	lateCash = "monitoring.late_cash"
	waiting  = "monitoring.waiting"
	letGo    = "monitoring.let_go"
	notDone  = "monitoring.refused"
)

func Actions() []action.Definition {
	see := []action.Name{"clients.client.view", "organisation.office.view"}
	both := append([]action.Name{"monitoring.alert.view", "monitoring.case.view"}, see...)
	return []action.Definition{
		{Name: "monitoring.rule.view", Kind: action.View, Text: "See the rules that look at payments"},
		{Name: "monitoring.rule.save", Kind: action.Change, Text: "Change the rules that look at payments"},
		{Name: "monitoring.alert.view", Kind: action.View, Secret: true, Text: "See what the rules found in payments", Needs: see},
		{Name: "monitoring.alert.pass", Kind: action.Change, Text: "Give an alert to somebody else", Needs: both},
		{Name: decidesAlerts, Kind: action.Change, Text: "Decide about an alert, or make a case of it", Needs: both},
		{Name: "monitoring.case.view", Kind: action.View, Secret: true, Text: "See the cases of the compliance office", Needs: both},
		{Name: "monitoring.case.open", Kind: action.Change, Text: "Open a case without an alert", Needs: both},
		{Name: "monitoring.case.note", Kind: action.Change, Check: action.Afterwards, Text: "Add notes and papers to a case", Needs: both},
		{Name: "monitoring.case.pass", Kind: action.Change, Text: "Give a case to somebody else", Needs: both},
		{Name: decidesCases, Kind: action.Change, Text: "Decide about a case, and write the report for the authority", Needs: both},
		{Name: "monitoring.case.receipt", Kind: action.Change, Text: "Write down that the authority has a report about a case", Needs: both},
		{Name: "monitoring.payment.view", Kind: action.View, Secret: true, Text: "See payments that wait because a rule calls them risky", Needs: see},
		{Name: decidesHeld, Kind: action.Change, Text: "Let a risky payment go, or refuse it", Needs: append([]action.Name{"monitoring.payment.view"}, see...)},
		{Name: "monitoring.large.view", Kind: action.View, Secret: true, Text: "See days with large cash", Needs: see},
		{Name: "monitoring.large.file", Kind: action.View, Text: "Take out the file about large cash, with all numbers of the client", Needs: append([]action.Name{"monitoring.large.view"}, see...)},
		{Name: savesLarge, Kind: action.Change, Text: "Write the facts about large cash and make the file", Needs: append([]action.Name{"monitoring.large.view"}, see...)},
		{Name: "monitoring.large.receipt", Kind: action.Change, Text: "Write down that the authority has a file about large cash", Needs: append([]action.Name{"monitoring.large.view"}, see...)},
	}
}

// Messages name no client and no case: others see on their screens and in the
// list of deliveries that a message went out.
func Messages() []messages.Kind {
	amount := messages.Field{Name: "amount", Text: "Currency and amount", Sample: "ETB 45,000.00"}
	kind := func(kind, name, title, body string, fields ...messages.Field) messages.Kind {
		return messages.Kind{Kind: kind, Name: name, Group: "Compliance", Class: inside.SecurityClass, Fields: fields, First: []string{inside.Email}, Title: title, Body: body}
	}
	return []messages.Kind{
		kind(yours, "Something new under Compliance", "Something new for you", "Something new waits for you under Compliance in the office portal."),
		kind(late, "Something is late under Compliance", "Something of yours is late", "Something under Compliance in the office portal should be done by now."),
		kind(lateCash, "A report about large cash is late", "A report about large cash is late", "The authority should have a report about large cash by now. Look under Compliance in the office portal."),
		kind(waiting, "A payment waits for compliance", "A payment waits for you", "A payment waits for an answer under Compliance in the office portal. After 4 hours it is refused."),
		kind(letGo, "A payment that waited can be done", "The payment can be done now", "The payment of [amount] that waited can be done now. Do it again today, with the client.", amount),
		kind(notDone, "A payment that waited was refused", "The payment was refused", "Head office refused the payment of [amount]. Do not pay it.", amount),
	}
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var (
	errDecided   = problem("alert_decided", "this alert was decided already")
	errClosed    = problem("case_closed", "this case is over")
	errReporting = problem("case_reporting", "the authority gets a report about this case; write down its receipt first")
	errNotYours  = problem("not_your_case", "only the one who has it decides; it can be given to you")
	errOwner     = httpapi.Wrong("owner_id", "owner_cannot_decide", "this person has no right to decide about it")
)

type Module struct {
	// Staff sends a message to users.
	Staff func(ctx context.Context, tx pgx.Tx, k *personal.Keys, users []uuid.UUID, kind string, values map[string]string) error
	// Made tells who asked for changes and who approved them.
	Made func(ctx context.Context, q database.Querier, changes []uuid.UUID) (map[uuid.UUID]coreapi.LimitMade, error)
}

// Join makes alerts and cases go along when a client moves or two records are
// joined.
func (m *Module) Join(c *clients.Module, a *accounts.Module) {
	a.Checks = append(a.Checks, m.Before)
	limits := a.Refused
	a.Refused = func(ctx context.Context, tx pgx.Tx, why error) (bool, error) {
		if held, err := KeepHold(ctx, tx, why, nil); held || err != nil {
			return false, err // the next night tries it again
		}
		return limits(ctx, tx, why)
	}
	c.Joined = append(c.Joined, func(ctx context.Context, tx pgx.Tx, _ change.Record, from, to uuid.UUID) error {
		for _, sql := range []string{
			`UPDATE monitoring.alert SET client_id = $2 WHERE client_id = $1`,
			`UPDATE monitoring.inquiry SET client_id = $2 WHERE client_id = $1`,
			`UPDATE monitoring.held SET client_id = $2 WHERE client_id = $1`,
			`UPDATE monitoring.large l SET client_id = $2 WHERE client_id = $1 AND NOT EXISTS (SELECT FROM monitoring.large o WHERE o.client_id = $2 AND o.currency = l.currency AND o.on_day = l.on_day)`,
			`WITH old AS (DELETE FROM monitoring.day WHERE client_id = $1 RETURNING *)
				INSERT INTO monitoring.day AS d SELECT $2::uuid, currency, on_day, money_in, money_out, cash_in, cash_out, lent, payments FROM old ` + adds,
		} {
			if _, err := tx.Exec(ctx, sql, from, to); err != nil {
				return err
			}
		}
		return nil
	})
	c.Moved = append(c.Moved, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, _ change.Record, client uuid.UUID, w clients.Way) error {
		for _, table := range []string{"alert", "inquiry", "large"} {
			if _, err := tx.Exec(ctx, `UPDATE monitoring.`+table+` SET office_id = $2 WHERE client_id = $1`, client, w.To); err != nil {
				return err
			}
		}
		return nil
	})
}

// mayOwn says whether a user can decide in an office.
func mayOwn(ctx context.Context, q database.Querier, name action.Name, owner, office uuid.UUID) error {
	users, err := access.WhoMakes(ctx, q, name, office)
	if err != nil {
		return err
	}
	for _, u := range users {
		if u == owner {
			return nil
		}
	}
	return errOwner
}

// People gives who can look at the alerts and cases of an office.
func People(ctx context.Context, q database.Querier, office uuid.UUID) ([]coreapi.Named, error) {
	if err := reach.Check(ctx, office); err != nil {
		return nil, err
	}
	users, err := access.WhoMakes(ctx, q, decidesCases, office)
	if err != nil {
		return nil, err
	}
	return access.Near(ctx, q, users, []uuid.UUID{office}, 100)
}

// chosen builds the condition of a list. What it holds always lies in the
// offices of the one who asks.
type chosen struct {
	sql  string
	args []any
}

func choose(ctx context.Context) *chosen {
	return &chosen{sql: `WHERE ($1::uuid[] IS NULL OR x.office_id = ANY($1))`, args: []any{reach.List(ctx)}}
}

func (w *chosen) and(sql string, value any) {
	w.args = append(w.args, value)
	w.sql += " AND " + strings.ReplaceAll(sql, "?", "$"+strconv.Itoa(len(w.args)))
}

// about narrows a list to one client, some offices, or what somebody typed.
func (w *chosen) about(ctx context.Context, q database.Querier, letter string, client, office *uuid.UUID, search *string) error {
	if client != nil {
		w.and(`x.client_id = ?`, *client)
	}
	if office != nil {
		below, err := organisation.OfficesBelow(ctx, q, *office)
		if err != nil {
			return err
		}
		w.and(`x.office_id = ANY(?)`, below)
	}
	if search == nil || strings.TrimSpace(*search) == "" {
		return nil
	}
	words := strings.ToUpper(strings.TrimSpace(*search))
	if number, err := strconv.ParseInt(strings.TrimPrefix(words, letter+"-"), 10, 64); err == nil && letter != "" {
		w.and(`x.number = ?`, number)
		return nil
	}
	found, err := clients.Named(ctx, q, *search, 100)
	if err == nil {
		w.and(`x.client_id = ANY(?)`, found)
	}
	return err
}

// page reads one more than the page holds, to know whether there is a next one.
func page[T any](list []T, limit int, id func(T) uuid.UUID) ([]T, *string) {
	if len(list) <= limit {
		return list, nil
	}
	return list[:limit], listing.Cursor{ID: id(list[limit-1])}.Text()
}

func named(names map[uuid.UUID]string, id uuid.UUID) coreapi.Named {
	return coreapi.Named{Id: id, Name: names[id]}
}

func owner(names map[uuid.UUID]string, id *uuid.UUID) *coreapi.Named {
	if id == nil {
		return nil
	}
	n := named(names, *id)
	return &n
}

func value[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}

func alertNumber(n int64) string { return fmt.Sprintf("A-%d", n) }
func caseNumber(n int64) string  { return fmt.Sprintf("K-%d", n) }

// Numbers counts what waits.
func Numbers(ctx context.Context, q database.Querier) (out coreapi.MonitoringNumbers, err error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	_, _, n := today.Parts()
	err = q.QueryRow(ctx, `
		SELECT a.*, c.*, r.*, h.*, l.* FROM
			(SELECT count(*), count(*) FILTER (WHERE owner_id = $2), count(*) FILTER (WHERE due_on < $3) FROM monitoring.alert WHERE state = 'open' AND ($1::uuid[] IS NULL OR office_id = ANY($1))) a,
			(SELECT count(*), count(*) FILTER (WHERE owner_id = $2), count(*) FILTER (WHERE due_on < $3) FROM monitoring.inquiry WHERE state <> 'closed' AND ($1::uuid[] IS NULL OR office_id = ANY($1))) c,
			(SELECT count(*) FROM monitoring.inquiry WHERE sent_on >= $4 AND ($1::uuid[] IS NULL OR office_id = ANY($1))) r,
			(SELECT count(*) FROM monitoring.held WHERE state = 'waiting' AND held_at > clock_timestamp() - interval '4 hours' AND ($1::uuid[] IS NULL OR office_id = ANY($1))) h,
			(SELECT count(*), count(*) FILTER (WHERE due_on < $3) FROM monitoring.large WHERE state IN ('open', 'ready') AND ($1::uuid[] IS NULL OR office_id = ANY($1))) l`,
		reach.List(ctx), me.ID, today, today.Add(1-n)).Scan(&out.Alerts, &out.AlertsMine, &out.AlertsLate, &out.Cases, &out.CasesMine, &out.CasesLate, &out.Reported, &out.Payments, &out.Large, &out.LargeLate)
	return out, err
}
