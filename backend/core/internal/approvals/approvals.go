// Package approvals keeps what waits for a second person. A request is first
// tried and undone, so its maker hears at once what is wrong, and the checker
// sees exactly what it would change. The last yes runs the same request again
// with all its checks, in one transaction with the answer.
package approvals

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

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
)

const (
	sendAction     action.Name = "approvals.request.send"
	answerAction   action.Name = "approvals.request.answer"
	takeBackAction action.Name = "approvals.request.take_back"
)

func Actions() []action.Definition {
	return []action.Definition{
		// Everybody has requests. What somebody may check comes from the level
		// "check" of each action in the role matrix.
		{Name: "approvals.request.view", Kind: action.Own, Text: "See the own requests and those to check"},
		{Name: sendAction, Kind: action.Own, Text: "Ask a second person"},
		{Name: answerAction, Kind: action.Own, Text: "Answer a request"},
		{Name: takeBackAction, Kind: action.Own, Text: "Take the own request back"},
		{Name: "approvals.draft.view", Kind: action.Own, Text: "See the own forms that were not sent yet"},
		{Name: "approvals.draft.save", Kind: action.Own, Text: "Keep an own form to send it later"},
		{Name: "approvals.rule.view", Kind: action.View, Text: "See who checks what"},
		{Name: "approvals.rule.save", Kind: action.Change, Text: "Change who checks what", Needs: []action.Name{"organisation.office.view", "access.matrix.view", "access.user.view"}},
		{Name: "approvals.times.view", Kind: action.View, Text: "See how long a request waits"},
		{Name: "approvals.times.save", Kind: action.Change, Text: "Change how long a request waits"},
		{Name: "approvals.stand_in.view", Kind: action.View, Text: "See who checks for whom"},
		{Name: "approvals.stand_in.save", Kind: action.Change, Text: "Let somebody check for a person who is away", Needs: []action.Name{"access.user.view"}},
		{Name: "approvals.report.view", Kind: action.View, Text: "See the report about makers and checkers"},
	}
}

const (
	reminder  = "approvals.reminder"
	raised    = "approvals.raised"
	answered  = "approvals.answered"
	over      = "approvals.over"
	unchecked = "approvals.unchecked"
)

func Messages() []messages.Kind {
	number := messages.Field{Name: "number", Text: "Number of the request", Sample: "5126"}
	what := messages.Field{Name: "action", Text: "What it is about", Sample: "Give a user roles"}
	kind := func(kind, name, title, body string, more ...messages.Field) messages.Kind {
		return messages.Kind{Kind: kind, Name: name, Group: "Maker and checker", Class: inside.SecurityClass, Fields: append([]messages.Field{number, what}, more...),
			First: []string{inside.Email}, Title: title, Body: body}
	}
	stop := kind(unchecked, "A stop was not checked in time", "Nobody checked a stop", "Request [number] ([action]) was done at once and nobody checked it in time. Please look at it under To check.")
	stop.Second, stop.SecondAfter = inside.SMS, 60
	return []messages.Kind{
		kind(reminder, "A request waits", "A request waits for you", "Request [number] ([action]) still waits. Please look at it under To check."),
		kind(raised, "A request goes to a higher office", "A request needs you", "Nobody answered request [number] ([action]) in time. You may answer it now under To check."),
		kind(answered, "A request was answered", "Your request was answered", "Your request [number] ([action]): [answer].",
			messages.Field{Name: "answer", Text: "Approved, rejected or sent back", Sample: "approved"}),
		kind(over, "A request ended without an answer", "Your request ended", "Nobody answered your request [number] ([action]) in time, so nothing was changed. You can send it again."),
		stop,
	}
}

type Module struct {
	access    *access.Module
	catalogue *action.Catalogue
	// Answered hears the last answer to something that was done at once. done
	// is the change that did it.
	Answered func(ctx context.Context, tx pgx.Tx, c change.Record, done uuid.UUID, yes bool) error
	// Officer gives the member of staff whose client a record is about. That
	// person does not vote on it.
	Officer func(ctx context.Context, q database.Querier, record string, id uuid.UUID) (uuid.UUID, error)
	// Hidden gives the member of staff whom a record is about, such as in a
	// complaint. That person never sees it on the list to check.
	Hidden func(ctx context.Context, q database.Querier, record string, id uuid.UUID) (uuid.UUID, error)
}

func New(a *access.Module, c *action.Catalogue) *Module { return &Module{access: a, catalogue: c} }

func problem(status int, code, message string) httpapi.Problem {
	return httpapi.Problem{Status: status, Code: code, Message: message}
}

var (
	errOwn       = problem(http.StatusConflict, "own_request", "nobody answers the own request")
	errSubject   = problem(http.StatusConflict, "about_you", "this request is about you, so somebody else answers it")
	errNoRight   = problem(http.StatusForbidden, "not_allowed", "this needs another right")
	errTwice     = problem(http.StatusConflict, "answered_already", "you answered this already")
	errOver      = problem(http.StatusConflict, "request_over", "this request has its answer already")
	errNobody    = problem(http.StatusConflict, "nobody_checks", "nobody else has the right to check this; give it to somebody first")
	errOwnClient = problem(http.StatusConflict, "own_client", "this is about a client of yours, so others vote")
	errVotes     = problem(http.StatusConflict, "votes_only", "here everybody votes: yes, no or no opinion")
	errNoVotes   = problem(http.StatusConflict, "no_votes", "this has no votes; approve it, reject it or send it back")
	errMaker     = problem(http.StatusForbidden, "not_yours", "only the maker can do this")
	errNotAfter  = problem(http.StatusConflict, "done_already", "this was done at once; it can be confirmed or rejected, not sent back")
)

// request is one row, with who agreed so far.
type request struct {
	coreapi.Approval
	name       action.Name
	maker      uuid.UUID
	origin     string
	main       *uuid.UUID
	offices    []uuid.UUID
	whole      bool
	note       string
	content    []byte
	lines      []line
	who        []coreapi.ApprovalWho
	thenHigher bool
	corrects   *uuid.UUID
	endsAt     *time.Time
	votes      []vote      // who agreed
	voted      []uuid.UUID // everybody who voted, for or against or without an opinion
	against    int
	sum        *string // the amount for the rules, also when nobody can value it yet
}

func (r request) amount() decimal.Decimal {
	if r.sum == nil {
		return decimal.Zero
	}
	return decimal.RequireFromString(*r.sum) // the database holds only numbers there
}

type vote struct {
	user uuid.UUID
	away uuid.UUID
}

// line is what the request does to one record.
type line struct {
	Record string     `json:"record"`
	ID     *uuid.UUID `json:"id,omitempty"`
	Office *uuid.UUID `json:"office,omitempty"`
	Name   *string    `json:"name,omitempty"`
	Old    rawJSON    `json:"old,omitempty"`
	New    rawJSON    `json:"new,omitempty"`
}

type rawJSON = json.RawMessage

func (m *Module) requests(ctx context.Context, q database.Querier, where string, args ...any) ([]request, error) {
	rows, err := q.Query(ctx, `
		SELECT r.id, r.number, r.action, r.maker_id, r.origin, r.asked_at, r.office_id, r.offices, r.whole, r.record_type, r.record_id, r.name, r.amount::text,
			r.note, r.content, r.lines, r.who, r.then_higher, r.afterwards, r.corrects_id, r.state, r.closed_at, r.raised_at IS NOT NULL, r.ends_at,
			ARRAY(SELECT s.user_id FROM approvals.step s WHERE s.request_id = r.id AND s.what = 'approved' ORDER BY s.id),
			ARRAY(SELECT coalesce(s.for_id, '00000000-0000-0000-0000-000000000000') FROM approvals.step s WHERE s.request_id = r.id AND s.what = 'approved' ORDER BY s.id),
			ARRAY(SELECT s.user_id FROM approvals.step s WHERE s.request_id = r.id AND s.what = 'against' ORDER BY s.id),
			ARRAY(SELECT s.user_id FROM approvals.step s WHERE s.request_id = r.id AND s.what = 'abstained' ORDER BY s.id)
		FROM approvals.request r WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	against, without := map[uuid.UUID][]uuid.UUID{}, map[uuid.UUID][]uuid.UUID{}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (r request, err error) {
		var users, away, no, open []uuid.UUID
		err = row.Scan(&r.Id, &r.Number, &r.name, &r.maker, &r.origin, &r.AskedAt, &r.main, &r.offices, &r.whole, &r.Record, &r.RecordId, &r.Approval.Name, &r.sum,
			&r.note, &r.content, &r.lines, &r.who, &r.thenHigher, &r.Afterwards, &r.corrects, &r.State, &r.ClosedAt, &r.Raised, &r.endsAt, &users, &away, &no, &open)
		against[r.Id], without[r.Id], r.against, r.voted = no, open, len(no), slices.Concat(users, no, open)
		for n := range users {
			r.votes = append(r.votes, vote{users[n], away[n]})
		}
		if amount := r.amount(); !amount.IsZero() && amount.LessThan(change.Unvalued) {
			r.Amount = r.sum
		}
		return r, err
	})
	if err != nil {
		return nil, err
	}
	var people, offices []uuid.UUID
	for _, r := range list {
		people = append(people, r.maker)
		people = append(people, r.voted...)
		if r.main != nil {
			offices = append(offices, *r.main)
		}
	}
	names, err := access.Names(ctx, q, people)
	if err != nil {
		return nil, err
	}
	places, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	for n := range list {
		r := &list[n]
		d, _ := m.catalogue.Find(r.name)
		r.Action, r.ActionText, r.Money, r.Maker, r.Checkers, r.Yes = string(r.name), m.access.TextOf(r.name), d.Kind == action.Money, names[r.maker], len(r.who), []string{}
		for _, v := range r.votes {
			r.Yes = append(r.Yes, names[v.user])
		}
		if d.Votes {
			r.Votes = &coreapi.ApprovalVotes{No: []string{}, Abstained: []string{}}
			for _, u := range against[r.Id] {
				r.Votes.No = append(r.Votes.No, names[u])
			}
			for _, u := range without[r.Id] {
				r.Votes.Abstained = append(r.Votes.Abstained, names[u])
			}
		}
		if r.main != nil {
			r.Office = &coreapi.Named{Id: *r.main, Name: places[*r.main]}
		}
	}
	return list, nil
}

func (m *Module) one(ctx context.Context, q database.Querier, id uuid.UUID) (request, bool, error) {
	list, err := m.requests(ctx, q, `r.id = $1`, id)
	if err != nil || len(list) == 0 {
		return request{}, false, err
	}
	return list[0], true, nil
}

// person is somebody who may answer: with the own rights, or with those of
// people who are away.
type person struct {
	access.Checker
	forAway []access.Checker
}

func (m *Module) person(ctx context.Context, q database.Querier, keys *personal.Keys, user uuid.UUID, now *access.Me) (person, error) {
	own, err := m.access.Checker(ctx, q, keys, user, now)
	if err != nil {
		return person{}, err
	}
	today, _, err := access.Clock(ctx, q)
	if err != nil {
		return person{}, err
	}
	rows, err := q.Query(ctx, `
		SELECT DISTINCT away_id FROM approvals.stand_in WHERE user_id = $1 AND status = 'active' AND $2::date BETWEEN starts_on AND ends_on ORDER BY away_id`, user, today)
	if err != nil {
		return person{}, err
	}
	away, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return person{}, err
	}
	p := person{Checker: own}
	for _, a := range away {
		c, err := m.access.Checker(ctx, q, keys, a, now)
		if err != nil {
			return person{}, err
		}
		p.forAway = append(p.forAway, c)
	}
	return p, nil
}

// higher says whether somebody sits above the office of a request. Above head
// office there is nobody, so there it is another person of head office.
func (m *Module) higher(ctx context.Context, q database.Querier, r request, c access.Checker) (bool, error) {
	top, err := organisation.TopOffice(ctx, q)
	if err != nil || r.main == nil || *r.main == top {
		return c.Office == top, err
	}
	above, err := organisation.OfficesAbove(ctx, q, *r.main)
	return slices.Contains(above, c.Office), err
}

// places gives the open places that a person can fill, as somebody.
func (m *Module) places(ctx context.Context, q database.Querier, r request, c access.Checker) ([]bool, error) {
	fits := make([]bool, len(r.who))
	if !c.Covers(r.name, r.offices, r.whole, r.amount()) {
		return fits, nil
	}
	higher, err := m.higher(ctx, q, r, c)
	if err != nil {
		return nil, err
	}
	for n, w := range r.who {
		switch w.Kind {
		case coreapi.ApprovalWhoKindRight:
			fits[n] = true
		case coreapi.ApprovalWhoKindHigher:
			fits[n] = higher
		case coreapi.ApprovalWhoKindRole:
			fits[n] = w.Id != nil && slices.Contains(c.Roles, *w.Id)
		case coreapi.ApprovalWhoKindUser:
			fits[n] = w.Id != nil && *w.Id == c.ID
		}
		fits[n] = fits[n] || r.Raised && r.thenHigher && higher
	}
	return fits, nil
}

// filled finds a different place for each person.
func filled(people [][]bool, taken []bool) bool {
	if len(people) == 0 {
		return true
	}
	for n, fits := range people[0] {
		if fits && !taken[n] {
			taken[n] = true
			if filled(people[1:], taken) {
				return true
			}
			taken[n] = false
		}
	}
	return false
}

// valid gives the places of those who agreed and still have the right. A yes
// of somebody who lost it does not count any more.
func (m *Module) valid(ctx context.Context, q database.Querier, keys *personal.Keys, r request) (places [][]bool, err error) {
	for _, v := range r.votes {
		p, err := m.person(ctx, q, keys, v.user, nil)
		if err != nil {
			return nil, err
		}
		c, still := p.Checker, v.away == uuid.Nil
		for _, a := range p.forAway {
			if a.ID == v.away {
				c, still = a, true
			}
		}
		if !still {
			continue
		}
		fits, err := m.places(ctx, q, r, c)
		if err != nil {
			return nil, err
		}
		if slices.Contains(fits, true) {
			places = append(places, fits)
		}
	}
	return places, nil
}

// about says whether a request changes what a user is or may do.
func (r request) about(user uuid.UUID) bool {
	return slices.ContainsFunc(r.lines, func(l line) bool {
		var standIn struct {
			User struct{ ID uuid.UUID }
		}
		return l.Record == "access.user_account" && l.ID != nil && *l.ID == user ||
			l.Record == "approvals.stand_in" && json.Unmarshal(l.New, &standIn) == nil && standIn.User.ID == user
	})
}

// may says whether somebody can answer, for whom, and whether everybody
// needed has then agreed. err is a Problem with the reason why not.
func (m *Module) may(ctx context.Context, q database.Querier, keys *personal.Keys, r request, p person, maker access.Checker) (away uuid.UUID, complete bool, err error) {
	switch {
	case p.Same(maker):
		return away, false, errOwn
	case slices.Contains(r.voted, p.ID):
		return away, false, errTwice
	case r.about(p.ID):
		return away, false, errSubject
	}
	var officer, hidden uuid.UUID
	if r.RecordId != nil && m.Hidden != nil {
		if hidden, err = m.Hidden(ctx, q, r.Record, *r.RecordId); err != nil {
			return away, false, err
		}
	}
	if p.Is(hidden) {
		return away, false, errSubject
	}
	if r.Votes != nil && r.RecordId != nil && m.Officer != nil {
		if officer, err = m.Officer(ctx, q, r.Record, *r.RecordId); err != nil {
			return away, false, err
		}
	}
	if p.Is(officer) {
		return away, false, errOwnClient
	}
	have, err := m.valid(ctx, q, keys, r)
	if err != nil {
		return away, false, err
	}
	for _, c := range append([]access.Checker{p.Checker}, p.forAway...) {
		if c.Same(maker) || r.about(c.ID) || c.Is(officer) || c.Is(hidden) {
			continue // who is away could not answer this either
		}
		fits, err := m.places(ctx, q, r, c)
		if err != nil {
			return away, false, err
		}
		all := append(slices.Clone(have), fits)
		if slices.Contains(fits, true) && filled(all, make([]bool, len(r.who))) {
			if c.ID != p.ID {
				away = c.ID
			}
			return away, len(all) == len(r.who), nil
		}
	}
	return away, false, errNoRight
}

func isProblem(err error) (httpapi.Problem, bool) {
	var p httpapi.Problem
	return p, errors.As(err, &p)
}

func (l line) entry() audit.Entry { return audit.Entry{Old: l.Old, New: l.New} }

func institutionKeys(ctx context.Context, i *program.Institution) (*personal.Keys, access.Me, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, me, err
	}
	keys, err := i.Keys(ctx)
	return keys, me, err
}

// Behind gives the request behind a line of the audit trail, and who agreed.
func Behind(ctx context.Context, q database.Querier, auditLine uuid.UUID) (*uuid.UUID, *[]string, error) {
	var request uuid.UUID
	var users []uuid.UUID
	err := q.QueryRow(ctx, `
		SELECT r.id, ARRAY(SELECT s.user_id FROM approvals.step s WHERE s.request_id = r.id AND s.what = 'approved' ORDER BY s.id)
		FROM platform.audit_line l JOIN approvals.request r ON r.change_id = l.change_id WHERE l.id = $1`, auditLine).Scan(&request, &users)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	names, err := access.Names(ctx, q, users)
	list := []string{}
	for _, u := range users {
		list = append(list, names[u])
	}
	return &request, &list, err
}

// Made tells who asked for changes and who approved them.
func Made(ctx context.Context, q database.Querier, changes []uuid.UUID) (map[uuid.UUID]coreapi.LimitMade, error) {
	rows, err := q.Query(ctx, `
		SELECT c.id, c.actor_id, r.id, r.number, ARRAY(SELECT s.user_id FROM approvals.step s WHERE s.request_id = r.id AND s.what = 'approved' ORDER BY s.id)
		FROM platform.change c LEFT JOIN approvals.request r ON r.change_id = c.id WHERE c.id = ANY($1)`, changes)
	if err != nil {
		return nil, err
	}
	type made struct {
		id, maker uuid.UUID
		request   *uuid.UUID
		number    *int64
		yes       []uuid.UUID
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (m made, err error) {
		return m, r.Scan(&m.id, &m.maker, &m.request, &m.number, &m.yes)
	})
	if err != nil {
		return nil, err
	}
	var users []uuid.UUID
	for _, m := range list {
		users = append(append(users, m.maker), m.yes...)
	}
	names, err := access.Names(ctx, q, users)
	out := map[uuid.UUID]coreapi.LimitMade{}
	for _, m := range list {
		x := coreapi.LimitMade{AskedBy: names[m.maker], ApprovedBy: []string{}, RequestId: m.request, Number: m.number}
		for _, u := range m.yes {
			x.ApprovedBy = append(x.ApprovedBy, names[u])
		}
		out[m.id] = x
	}
	return out, err
}
