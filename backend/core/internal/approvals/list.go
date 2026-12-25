package approvals

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// group holds the actions that somebody may check in the same offices.
type group struct {
	actions []string
	where   reach.Reach
	largest *string
}

func (p person) groups() []group {
	var list []group
	for _, c := range append([]access.Checker{p.Checker}, p.forAway...) {
		for name, grants := range c.Actions() {
			for _, x := range grants {
				var largest *string
				if x.Largest != nil {
					text := x.Largest.String()
					largest = &text
				}
				n := slices.IndexFunc(list, func(g group) bool {
					return g.where.Everywhere == x.Where.Everywhere && (x.Where.Everywhere || slices.Equal(g.where.Offices, x.Where.Offices)) &&
						(largest == nil) == (g.largest == nil) && (largest == nil || *largest == *g.largest)
				})
				if n < 0 {
					list = append(list, group{where: x.Where, largest: largest})
					n = len(list) - 1
				}
				if !slices.Contains(list[n].actions, string(name)) {
					list[n].actions = append(list[n].actions, string(name))
				}
			}
		}
	}
	return list
}

type choice struct {
	words   []string
	number  *int64
	actions []string // nothing: all
	below   []uuid.UUID
}

func (m *Module) choose(ctx context.Context, q database.Querier, p coreapi.ListRequestsParams) (c choice, err error) {
	c.words = listing.Words(p.Search)
	if p.Action != nil {
		c.actions = []string{*p.Action}
	}
	if p.Kind != nil {
		c.actions = []string{}
		for _, d := range m.catalogue.Rows() {
			if (kindOf(d.Name) == *p.Kind || d.Votes && *p.Kind == coreapi.ApprovalKindCommittee) && (p.Action == nil || *p.Action == string(d.Name)) {
				c.actions = append(c.actions, string(d.Name))
			}
		}
	}
	if len(c.words) == 1 {
		if n, err := strconv.ParseInt(c.words[0], 10, 64); err == nil {
			c.number, c.words = &n, []string{}
		}
	}
	if p.Below != nil {
		c.below, err = organisation.OfficesBelow(ctx, q, *p.Below)
	}
	return c, err
}

// kindOf puts an action under one of the pages of a branch manager.
func kindOf(name action.Name) coreapi.ApprovalKind {
	switch name.Module() {
	case "clients", "groups", "collateral", "surveys":
		return coreapi.ApprovalKindClients
	case "loans":
		switch {
		case strings.HasPrefix(string(name), "loans.payout."):
			return coreapi.ApprovalKindPayouts
		case strings.HasPrefix(string(name), "loans.change."), strings.HasPrefix(string(name), "loans.loss."), name == "loans.payment.relieve", name == "loans.payment.charge":
			return coreapi.ApprovalKindTerms
		case strings.HasPrefix(string(name), "loans.payment."):
			return coreapi.ApprovalKindOther
		}
		return coreapi.ApprovalKindLoans
	}
	return coreapi.ApprovalKindOther
}

const chosen = ` AND ($1::bigint IS NULL OR r.number = $1) AND ($2::text[] IS NULL OR r.action = ANY($2)) AND ($3::uuid[] IS NULL OR r.offices && $3)
	AND NOT EXISTS (SELECT FROM unnest($4::text[]) w WHERE position(w IN lower(coalesce(r.name, '') || ' ' || r.maker_name)) = 0)`

// toCheck gives the oldest requests that somebody can answer, after a number.
func (m *Module) toCheck(ctx context.Context, i *program.Institution, keys *personal.Keys, p person, c choice, after *uuid.UUID, limit int) (found []request, next *uuid.UUID, err error) {
	const at = 100
	groups := p.groups()
	for range 20 { // so that a person with thousands of others' requests waits not long
		var page []request
		more := false
		for _, g := range groups {
			list, err := m.requests(ctx, i.Pool, `r.state = 'waiting' AND r.maker_id <> $5 AND r.action = ANY($6)
				AND ($7 OR NOT r.whole AND r.offices <@ $8::uuid[]) AND ($9::uuid IS NULL OR r.id > $9)
				AND ($11::numeric IS NULL OR r.amount IS NULL OR r.amount <= $11)
				AND NOT EXISTS (SELECT FROM approvals.step s WHERE s.request_id = r.id AND s.user_id = $5 AND s.what IN ('approved', 'against', 'abstained'))`+chosen+`
				ORDER BY r.id LIMIT $10`, c.number, c.actions, c.below, c.words, p.ID, g.actions, g.where.Everywhere, slices.Concat([]uuid.UUID{}, g.where.Offices), after, at, g.largest)
			if err != nil {
				return nil, nil, err
			}
			more = more || len(list) == at
			page = append(page, list...)
		}
		slices.SortFunc(page, func(a, b request) int { return strings.Compare(a.Id.String(), b.Id.String()) })
		page = slices.CompactFunc(page, func(a, b request) bool { return a.Id == b.Id })
		// Behind the first hundred another group may still have an older one.
		if more && len(page) > at {
			page = page[:at]
		}
		for _, r := range page {
			maker, err := m.access.Checker(ctx, i.Pool, keys, r.maker, nil)
			if err != nil {
				return nil, nil, err
			}
			_, _, err = m.may(ctx, i.Pool, keys, r, p, maker)
			if _, no := isProblem(err); no {
				after = &r.Id
				continue
			}
			if err != nil {
				return nil, nil, err
			}
			if len(found) == limit {
				return found, after, nil
			}
			found = append(found, r)
			after = &r.Id
		}
		if !more {
			return found, nil, nil
		}
	}
	return found, after, nil
}

func (m *Module) List(ctx context.Context, i *program.Institution, p coreapi.ListRequestsParams) (coreapi.ApprovalList, error) {
	out := coreapi.ApprovalList{Items: []coreapi.Approval{}}
	keys, me, err := institutionKeys(ctx, i)
	if err != nil {
		return out, err
	}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	c, err := m.choose(ctx, i.Pool, p)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	var list []request
	if p.List == coreapi.ListRequestsParamsListToCheck {
		who, err := m.person(ctx, i.Pool, keys, me.ID, &me)
		if err != nil {
			return out, err
		}
		var next *uuid.UUID
		if list, next, err = m.toCheck(ctx, i, keys, who, c, after, limit); err != nil {
			return out, err
		}
		if next != nil {
			out.Next = listing.Cursor{ID: *next}.Text()
		}
	} else {
		where := `r.maker_id = $5`
		if p.List == coreapi.ListRequestsParamsListDone {
			where = `r.id IN (SELECT s.request_id FROM approvals.step s WHERE s.user_id = $5 AND s.what IN ('approved', 'rejected', 'sent_back', 'against', 'abstained'))`
		}
		if list, err = m.requests(ctx, i.Pool, where+` AND ($6::uuid IS NULL OR r.id < $6)`+chosen+` ORDER BY r.id DESC LIMIT $7`,
			c.number, c.actions, c.below, c.words, me.ID, after, limit+1); err != nil {
			return out, err
		}
		if len(list) > limit {
			list = list[:limit]
			out.Next = listing.Cursor{ID: list[limit-1].Id}.Text()
		}
	}
	for _, r := range list {
		out.Items = append(out.Items, r.Approval)
	}
	return out, nil
}

func (m *Module) Numbers(ctx context.Context, i *program.Institution) (coreapi.ApprovalNumbers, error) {
	var out coreapi.ApprovalNumbers
	keys, me, err := institutionKeys(ctx, i)
	if err != nil {
		return out, err
	}
	who, err := m.person(ctx, i.Pool, keys, me.ID, &me)
	if err != nil {
		return out, err
	}
	list, _, err := m.toCheck(ctx, i, keys, who, choice{words: []string{}}, nil, 100)
	if err != nil {
		return out, err
	}
	if out.ToCheck = len(list); len(list) > 0 {
		out.Oldest = &list[0].AskedAt
	}
	for _, r := range list {
		switch kindOf(r.name) {
		case coreapi.ApprovalKindClients:
			out.Clients++
		case coreapi.ApprovalKindLoans:
			out.Loans++
			if r.Votes != nil {
				out.Committee++
			}
		case coreapi.ApprovalKindPayouts:
			out.Payouts++
		case coreapi.ApprovalKindTerms:
			out.Terms++
		default:
			out.Other++
		}
	}
	return out, i.Pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE state = 'waiting' AND NOT afterwards), count(*) FILTER (WHERE state = 'sent_back') FROM approvals.request WHERE maker_id = $1`, me.ID).
		Scan(&out.Waiting, &out.SentBack)
}

// Read gives one request to its maker, to those who may check it, and to
// those who answered it.
func (m *Module) Read(ctx context.Context, i *program.Institution, id uuid.UUID) (coreapi.ApprovalFull, error) {
	out := coreapi.ApprovalFull{Lines: []coreapi.ApprovalLine{}, History: []coreapi.ApprovalEvent{}, Who: []string{}}
	keys, me, err := institutionKeys(ctx, i)
	if err != nil {
		return out, err
	}
	r, known, err := m.one(ctx, i.Pool, id)
	if err != nil {
		return out, err
	}
	if !known {
		return out, record.NotFound
	}
	out.Request, out.Note, out.EndsAt, out.Corrects = r.Approval, r.note, r.endsAt, r.corrects
	p, err := m.person(ctx, i.Pool, keys, me.ID, &me)
	if err != nil {
		return out, err
	}
	mine := r.maker == me.ID
	sees := mine || slices.ContainsFunc(append([]access.Checker{p.Checker}, p.forAway...), func(c access.Checker) bool { return c.Covers(r.name, r.offices, r.whole, r.amount()) })
	rows, err := i.Pool.Query(ctx, `SELECT what, at, user_id, for_id, reason FROM approvals.step WHERE request_id = $1 ORDER BY id`, id)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	type who struct{ by, away *uuid.UUID }
	var people []who
	var all []uuid.UUID
	for rows.Next() {
		var e coreapi.ApprovalEvent
		var w who
		var reason string
		if err := rows.Scan(&e.What, &e.At, &w.by, &w.away, &reason); err != nil {
			return out, err
		}
		if reason != "" {
			e.Reason = &reason
		}
		for _, u := range []*uuid.UUID{w.by, w.away} {
			if u != nil {
				all = append(all, *u)
				sees = sees || *u == me.ID
			}
		}
		people, out.History = append(people, w), append(out.History, e)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	if !sees {
		return out, record.NotFound
	}
	names, err := access.Names(ctx, i.Pool, all)
	if err != nil {
		return out, err
	}
	name := func(u *uuid.UUID) *string {
		if u == nil {
			return nil
		}
		n := names[*u]
		return &n
	}
	for n, w := range people {
		out.History[n].By, out.History[n].For = name(w.by), name(w.away)
	}
	if r.origin != "" {
		out.Origin = &r.origin
	}
	places, err := organisation.OfficeNames(ctx, i.Pool, r.offices)
	if err != nil {
		return out, err
	}
	for _, l := range r.lines {
		values, err := l.entry().Differences()
		if err != nil {
			return out, err
		}
		x := coreapi.ApprovalLine{Record: l.Record, RecordId: l.ID, Name: l.Name, Values: []coreapi.AuditValue{}}
		if l.Office != nil {
			x.Office = &coreapi.Named{Id: *l.Office, Name: places[*l.Office]}
		}
		for _, v := range values {
			x.Values = append(x.Values, coreapi.AuditValue{Field: v.Field, Old: v.Old, New: v.New})
		}
		out.Lines = append(out.Lines, x)
	}
	if err := papers(ctx, i.Pool, r.lines, &out); err != nil {
		return out, err
	}
	if err := nameThem(ctx, i.Pool, r.who); err != nil {
		return out, err
	}
	for _, w := range r.who {
		switch {
		case w.Kind == coreapi.ApprovalWhoKindHigher:
			out.Who = append(out.Who, "Somebody at a higher office")
		case w.Name != nil && *w.Name != "":
			out.Who = append(out.Who, *w.Name)
		default:
			out.Who = append(out.Who, "Somebody with the right to check")
		}
	}
	if mine {
		out.MayTakeBack = !r.Afterwards && (r.State == coreapi.ApprovalStateWaiting || r.State == coreapi.ApprovalStateSentBack)
		if out.MayCorrect = r.State == coreapi.ApprovalStateSentBack; out.MayCorrect {
			if err := m.sent(ctx, keys, r, &out); err != nil {
				return out, err
			}
		}
	}
	// The trail keeps no picture, and new terms of a loan are worked out from what
	// was asked, but the checker must see both.
	if (r.name == "organisation.theme.save" || r.name == "loans.change.make") && out.Content == nil {
		if err := m.sent(ctx, keys, r, &out); err != nil {
			return out, err
		}
	}
	if err := i.Pool.QueryRow(ctx, `SELECT (SELECT id FROM approvals.request WHERE corrects_id = $1 LIMIT 1)`, id).Scan(&out.CorrectedBy); err != nil {
		return out, err
	}
	if r.State != coreapi.ApprovalStateWaiting {
		return out, nil
	}
	maker, err := m.access.Checker(ctx, i.Pool, keys, r.maker, nil)
	if err != nil {
		return out, err
	}
	_, _, err = m.may(ctx, i.Pool, keys, r, p, maker)
	if no, is := isProblem(err); is {
		out.WhyNot = &no.Code
		return out, nil
	}
	out.MayAnswer = err == nil
	return out, err
}

var key = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// papers lists the photos and papers that the request brings.
func papers(ctx context.Context, q database.Querier, lines []line, out *coreapi.ApprovalFull) error {
	var ids []uuid.UUID
	for _, l := range lines {
		for _, found := range key.FindAll(l.New, -1) {
			if id := uuid.MustParse(string(found)); !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	known, err := files.Facts(ctx, q, ids)
	if err != nil || len(known) == 0 {
		return err
	}
	list := []coreapi.File{}
	for _, id := range ids {
		if f, is := known[id]; is {
			list = append(list, f)
		}
	}
	out.Files = &list
	return nil
}

// sent gives the maker the form as it was, to correct it.
func (m *Module) sent(ctx context.Context, keys *personal.Keys, r request, out *coreapi.ApprovalFull) error {
	text, err := keys.Open(ctx, contentPlace, r.Id.String(), r.content)
	if err != nil {
		return err
	}
	head, body, _ := strings.Cut(text.Reveal(), "\n")
	if body == "" {
		return nil
	}
	_, address, _ := strings.Cut(head, " ")
	out.Address = &address
	content := map[string]any{}
	out.Content = &content
	return json.Unmarshal([]byte(body), &content)
}

// Waiting gives the open request about each of these records. What somebody only
// looks at afterwards has happened already, so it does not count.
func Waiting(ctx context.Context, q database.Querier, recordType string, ids []uuid.UUID) (map[uuid.UUID]coreapi.Waits, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT ON (record_id) record_id, id, number FROM approvals.request
		WHERE record_type = $1 AND record_id = ANY($2) AND state = 'waiting' AND NOT afterwards ORDER BY record_id, id`, recordType, ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]coreapi.Waits{}
	var record uuid.UUID
	var w coreapi.Waits
	_, err = pgx.ForEachRow(rows, []any{&record, &w.RequestId, &w.Number}, func() error {
		out[record] = w
		return nil
	})
	return out, err
}

// WaitingNamed gives the open request about each record of a kind that has a
// name and no number.
func WaitingNamed(ctx context.Context, q database.Querier, recordType string) (map[string]coreapi.Waits, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT ON (name) name, id, number FROM approvals.request
		WHERE record_type = $1 AND record_id IS NULL AND name IS NOT NULL AND state = 'waiting' ORDER BY name, id`, recordType)
	if err != nil {
		return nil, err
	}
	out := map[string]coreapi.Waits{}
	var name string
	var w coreapi.Waits
	_, err = pgx.ForEachRow(rows, []any{&name, &w.RequestId, &w.Number}, func() error {
		out[name] = w
		return nil
	})
	return out, err
}

// Queue is what waits for a checker in one office.
type Queue struct {
	Requests int64
	Oldest   *time.Time
}

// Queues counts what waits for a checker, for each of these offices.
func Queues(ctx context.Context, q database.Querier, offices []uuid.UUID) (map[uuid.UUID]Queue, error) {
	rows, err := q.Query(ctx, `SELECT office_id, count(*), min(asked_at) FROM approvals.request WHERE state = 'waiting' AND office_id = ANY($1) GROUP BY 1`, offices)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]Queue{}
	var id uuid.UUID
	var one Queue
	_, err = pgx.ForEachRow(rows, []any{&id, &one.Requests, &one.Oldest}, func() error { out[id] = one; return nil })
	return out, err
}
