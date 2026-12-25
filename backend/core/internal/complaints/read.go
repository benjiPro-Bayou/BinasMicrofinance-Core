package complaints

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

func read(ctx context.Context, q database.Querier, rest string, args ...any) ([]complaint, error) {
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `
		SELECT c.id, c.number, c.client_id, c.office_id, c.came, c.about, c.person_id, c.way, c.said, c.files, c.owner_id, c.taken_on, c.taken_at, c.due_on, c.state, c.result, c.answer, c.lesson,
			c.money_back::numeric, c.currency, c.account_id, c.answered_on, c.version
		FROM complaints.complaint c `+rest, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (c complaint, err error) {
		return c, r.Scan(&c.Id, &c.number, &c.client, &c.office, &c.Came, &c.About, &c.person, &c.Way, &c.said, &c.files, &c.owner, &c.takenOn, &c.TakenAt, &c.DueOn, &c.State, &c.Result, &c.answer, &c.lesson,
			&c.back, &c.currency, &c.account, &c.AnsweredOn, &c.Version)
	})
	if err != nil {
		return nil, err
	}
	var who, offices, owners, people []uuid.UUID
	for _, c := range list {
		who, offices, owners = append(who, c.client), append(offices, c.office), append(owners, c.owner)
		if c.person != nil {
			people = append(people, *c.person)
		}
	}
	names, err := clients.Names(ctx, q, who)
	if err != nil {
		return nil, err
	}
	places, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	users, err := access.Names(ctx, q, owners)
	if err != nil {
		return nil, err
	}
	staff, err := organisation.EmployeesNamed(ctx, q, people)
	if err != nil {
		return nil, err
	}
	for n := range list {
		c := &list[n]
		c.on, c.Number = today, text(c.number)
		c.Client = coreapi.Named{Id: c.client, Name: names[c.client]}
		c.Office = coreapi.Named{Id: c.office, Name: places[c.office]}
		c.Owner = coreapi.Named{Id: c.owner, Name: users[c.owner]}
		c.Late = !c.over() && c.DueOn.Before(today) || c.over() && c.DueOn.Before(*c.AnsweredOn)
		for _, s := range staff {
			if c.person != nil && s.Id == *c.person {
				c.Person = &s
			}
		}
	}
	return list, nil
}

// seen is the condition for what the person who asks may see: the own offices,
// and nothing about themselves.
func seen(ctx context.Context, q database.Querier) (sql string, args []any, me access.Me, err error) {
	if me, err = access.Asks(ctx); err != nil {
		return "", nil, me, err
	}
	self, err := access.Employee(ctx, q, me.ID)
	return `WHERE ($1::uuid[] IS NULL OR c.office_id = ANY($1)) AND c.person_id IS DISTINCT FROM $2::uuid`, []any{reach.List(ctx), self}, me, err
}

// List gives complaints: those that wait by their last day, the answered ones
// with the last first.
func List(ctx context.Context, q database.Querier, p coreapi.ListComplaintsParams) (out coreapi.ComplaintList, err error) {
	out.Items = []coreapi.Complaint{}
	where, args, me, err := seen(ctx, q)
	if err != nil {
		return out, err
	}
	and := func(sql string, value any) {
		args = append(args, value)
		where += " AND " + strings.ReplaceAll(sql, "?", "$"+strconv.Itoa(len(args)))
	}
	which := coreapi.ComplaintsOpen
	if p.List != nil {
		which = *p.List
	}
	order, next := `(c.due_on, c.id) > (SELECT due_on, id FROM complaints.complaint WHERE id = ?)`, ` ORDER BY c.due_on, c.id`
	switch which {
	case coreapi.ComplaintsAnswered:
		where += ` AND c.state = 'answered'`
		order, next = `(c.answered_on, c.id) < (SELECT answered_on, id FROM complaints.complaint WHERE id = ?)`, ` ORDER BY c.answered_on DESC, c.id DESC`
	case coreapi.ComplaintsMine:
		and(`c.state = 'open' AND c.owner_id = ?`, me.ID)
	case coreapi.ComplaintsLate:
		today, err := organisation.BusinessDate(ctx, q)
		if err != nil {
			return out, err
		}
		and(`c.state = 'open' AND c.due_on < ?`, today)
	default:
		where += ` AND c.state = 'open'`
	}
	if p.About != nil {
		and(`c.about = ?`, *p.About)
	}
	if p.Client != nil {
		and(`c.client_id = ?`, *p.Client)
	}
	if p.Office != nil {
		below, err := organisation.OfficesBelow(ctx, q, *p.Office)
		if err != nil {
			return out, err
		}
		and(`c.office_id = ANY(?)`, below)
	}
	if p.Search != nil && strings.TrimSpace(*p.Search) != "" {
		words := strings.ToUpper(strings.TrimSpace(*p.Search))
		if number, err := strconv.ParseInt(strings.TrimPrefix(words, "C-"), 10, 64); err == nil {
			and(`c.number = ?`, number)
		} else if found, err := clients.Named(ctx, q, *p.Search, 100); err != nil {
			return out, err
		} else {
			and(`c.client_id = ANY(?)`, found)
		}
	}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	if after != nil {
		and(order, *after)
	}
	limit := listing.Limit(p.Limit)
	list, err := read(ctx, q, where+next+fmt.Sprintf(` LIMIT %d`, limit+1), args...)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].Id}.Text()
	}
	for _, c := range list {
		out.Items = append(out.Items, c.Complaint)
	}
	return out, nil
}

// Numbers counts what the lists hold.
func Numbers(ctx context.Context, q database.Querier) (out coreapi.ComplaintNumbers, err error) {
	where, args, me, err := seen(ctx, q)
	if err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	_, _, date := today.Parts()
	first := today.Add(1 - date)
	err = q.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE c.state = 'open'), count(*) FILTER (WHERE c.state = 'open' AND c.owner_id = $3), count(*) FILTER (WHERE c.state = 'open' AND c.due_on < $4),
			count(*) FILTER (WHERE c.state = 'answered'), round(avg(c.answered_on - c.taken_on) FILTER (WHERE c.state = 'answered'))::bigint
		FROM complaints.complaint c `+where+` AND (c.state = 'open' OR c.answered_on >= $5)`, append(args, me.ID, today, first)...).Scan(&out.Open, &out.Mine, &out.Late, &out.Answered, &out.Days)
	return out, err
}

// see gives a complaint to somebody who may see it.
func see(ctx context.Context, q database.Querier, id uuid.UUID) (*complaint, access.Me, error) {
	where, args, me, err := seen(ctx, q)
	if err != nil {
		return nil, me, err
	}
	list, err := read(ctx, q, where+` AND c.id = $3`, append(args, id)...)
	if err != nil {
		return nil, me, err
	}
	if len(list) == 0 {
		return nil, me, record.NotFound
	}
	return &list[0], me, nil
}

func Get(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.ComplaintFull, err error) {
	c, me, err := see(ctx, q, id)
	if err != nil {
		return out, err
	}
	out = coreapi.ComplaintFull{Complaint: c.Complaint, Said: c.said, Files: []coreapi.File{}, Answer: c.answer, Lesson: c.lesson, Currency: c.currency, History: []coreapi.ComplaintEvent{}, MayAnswer: !c.over() && c.owner == me.ID}
	facts, err := files.Facts(ctx, q, c.files)
	if err != nil {
		return out, err
	}
	for _, f := range c.files {
		out.Files = append(out.Files, facts[f])
	}
	if c.back != nil {
		found, err := accounts.Briefs(ctx, q, []uuid.UUID{*c.account})
		if err != nil {
			return out, err
		}
		b := found[*c.account]
		sum := c.back.StringFixed(b.Places)
		out.MoneyBack, out.Account = &sum, &b.Number
	}
	rows, err := q.Query(ctx, `SELECT what, at, user_id, to_id, note FROM complaints.event WHERE complaint_id = $1 ORDER BY id DESC`, id)
	if err != nil {
		return out, err
	}
	type event struct {
		coreapi.ComplaintEvent
		user uuid.UUID
		to   *uuid.UUID
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (e event, err error) {
		return e, r.Scan(&e.What, &e.At, &e.user, &e.to, &e.Note)
	})
	if err != nil {
		return out, err
	}
	var users []uuid.UUID
	for _, e := range list {
		if users = append(users, e.user); e.to != nil {
			users = append(users, *e.to)
		}
	}
	names, err := access.Names(ctx, q, users)
	for _, e := range list {
		if e.By = names[e.user]; e.to != nil {
			to := names[*e.to]
			e.To = &to
		}
		out.History = append(out.History, e.ComplaintEvent)
	}
	return out, err
}

// HasFile says whether a paper belongs to a complaint that this person sees.
func HasFile(ctx context.Context, q database.Querier, id, file uuid.UUID) (bool, error) {
	if _, _, err := see(ctx, q, id); err != nil {
		return false, err
	}
	return files.Belongs(ctx, q, Record, id, file)
}

// People gives who can answer the complaints of an office, those who work
// there first, without the person whom it is about.
func People(ctx context.Context, q database.Querier, office uuid.UUID, about *uuid.UUID) ([]coreapi.Named, error) {
	if err := reach.Check(ctx, office); err != nil {
		return nil, err
	}
	users, err := access.WhoMakes(ctx, q, answers, office)
	if err != nil {
		return nil, err
	}
	above, err := organisation.OfficesAbove(ctx, q, office)
	if err != nil {
		return nil, err
	}
	near := []uuid.UUID{office}
	for n := len(above) - 1; n >= 0; n-- {
		near = append(near, above[n])
	}
	list, err := access.Near(ctx, q, users, near, 100)
	if err != nil || about == nil {
		return list, err
	}
	out := []coreapi.Named{}
	for _, u := range list {
		who, err := access.Employee(ctx, q, u.Id)
		if err != nil {
			return nil, err
		}
		if who != *about {
			out = append(out, u)
		}
	}
	return out, nil
}

// Late tells who has a complaint, and who else answers there, that its last
// day is over. Each complaint is told once.
func (m *Module) Late(ctx context.Context, tx pgx.Tx, k *personal.Keys) (more bool, err error) {
	today, err := organisation.BusinessDate(ctx, tx)
	if err != nil {
		return false, err
	}
	list, err := read(ctx, tx, `WHERE c.state = 'open' AND NOT c.late_told AND c.due_on < $1 ORDER BY c.due_on, c.id LIMIT 20 FOR UPDATE OF c SKIP LOCKED`, today)
	if err != nil {
		return false, err
	}
	for _, c := range list {
		values := map[string]string{"number": c.Number, "until": c.DueOn.String(), "owner": c.Owner.Name}
		if err := m.Staff(ctx, tx, k, []uuid.UUID{c.owner}, late, values); err != nil {
			return false, err
		}
		if err := m.Those(ctx, tx, k, "complaints.complaint.pass", []uuid.UUID{c.office}, late, values); err != nil {
			return false, err
		}
		if _, err := tx.Exec(ctx, `UPDATE complaints.complaint SET late_told = true WHERE id = $1`, c.Id); err != nil {
			return false, err
		}
	}
	return len(list) == 20, nil
}

// About says which of some clients have an open complaint about something.
func About(ctx context.Context, q database.Querier, who []uuid.UUID, about coreapi.ComplaintAbout) (map[uuid.UUID]bool, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT client_id FROM complaints.complaint WHERE client_id = ANY($1) AND about = $2 AND state = 'open'`, who, about)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]bool{}
	var id uuid.UUID
	_, err = pgx.ForEachRow(rows, []any{&id}, func() error { out[id] = true; return nil })
	return out, err
}
