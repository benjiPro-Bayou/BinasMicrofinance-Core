package recovery

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/complaints"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// shows gives late loans as the pages have them.
func shows(ctx context.Context, q database.Querier, list []*late) ([]coreapi.LateLoan, error) {
	out := make([]coreapi.LateLoan, len(list))
	var ids, who, keys []uuid.UUID
	for _, l := range list {
		ids, who, keys = append(ids, l.loan), append(who, l.client), append(keys, l.id)
	}
	all, err := loans.Shown(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	owed, err := loans.Owed(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	open, err := complaints.About(ctx, q, who, coreapi.ComplaintLoan)
	if err != nil {
		return nil, err
	}
	waiting, err := promises(ctx, q, `WHERE late_id = ANY($1) AND state = 'waiting'`, keys)
	if err != nil {
		return nil, err
	}
	shown, err := promised(ctx, q, waiting)
	if err != nil {
		return nil, err
	}
	for n, l := range list {
		x := coreapi.LateLoan{Loan: all[l.loan], Version: l.version, Step: l.step, Broken: l.broken, Complaint: open[l.client], Lost: l.lost}
		if o, there := owed[l.loan]; there && l.lost {
			sum := o.Due.StringFixed(int32(o.Currency.Decimals()))
			x.Owes = &sum
		}
		if at := slices.IndexFunc(waiting, func(p promise) bool { return p.late == l.id }); at >= 0 {
			x.Promise = &shown[at]
		}
		out[n] = x
	}
	return out, nil
}

// filter collects the conditions of a list.
type filter struct {
	sql  string
	args []any
}

func (f *filter) and(sql string, value any) {
	f.args = append(f.args, value)
	f.sql += " AND " + strings.ReplaceAll(sql, "?", "$"+strconv.Itoa(len(f.args)))
}

// offices keeps to what the person who asks may see.
func (f *filter) offices(ctx context.Context, q database.Querier, below *uuid.UUID) error {
	may := reach.List(ctx)
	if below != nil {
		list, err := organisation.OfficesBelow(ctx, q, *below)
		if err != nil {
			return err
		}
		may = reach.Both(may, append(list, *below))
	}
	if may != nil {
		f.and("office_id = ANY(?)", may)
	}
	return nil
}

func List(ctx context.Context, q database.Querier, p coreapi.ListLateLoansParams) (out coreapi.LateLoanList, err error) {
	out.Items = []coreapi.LateLoan{}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	f := filter{sql: "WHERE over_on IS NULL"}
	if err := f.offices(ctx, q, p.Below); err != nil {
		return out, err
	}
	which := coreapi.LateToDo
	if p.List != nil {
		which = *p.List
	}
	next, order := "(step_before, id) > (SELECT step_before, id FROM recovery.late WHERE id = ?)", " ORDER BY step_before, id"
	switch which {
	case coreapi.LateToDo:
		f.and("step IS NOT NULL AND step_from <= ?", today)
	case coreapi.LateLost:
		f.sql += " AND lost"
	default:
		f.sql += " AND NOT lost"
	}
	if which != coreapi.LateToDo {
		next, order = "id < ?", " ORDER BY id DESC"
	}
	if p.Step != nil {
		f.and("step = ?", *p.Step)
	}
	if p.Officer != nil {
		f.and("officer_id = ?", *p.Officer)
	}
	if p.Search != nil && strings.TrimSpace(*p.Search) != "" {
		found, who, err := loans.Found(ctx, q, *p.Search)
		if err != nil {
			return out, err
		}
		f.args = append(f.args, found, who)
		f.sql += fmt.Sprintf(" AND (loan_id = ANY($%d) OR client_id = ANY($%d))", len(f.args)-1, len(f.args))
	}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	if after != nil {
		f.and(next, *after)
	}
	limit := listing.Limit(p.Limit)
	list, err := read(ctx, q, f.sql+order+fmt.Sprintf(" LIMIT %d", limit+1), f.args...)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].id}.Text()
	}
	out.Items, err = shows(ctx, q, list)
	return out, err
}

func Numbers(ctx context.Context, q database.Querier) (out coreapi.LateLoanNumbers, err error) {
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	may := reach.List(ctx)
	if err := q.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE NOT lost), count(*) FILTER (WHERE step_from <= $2), count(*) FILTER (WHERE step_before < $2), count(*) FILTER (WHERE step = 'decision' AND step_from <= $2)
		FROM recovery.late WHERE over_on IS NULL AND ($1::uuid[] IS NULL OR office_id = ANY($1))`, may, today).Scan(&out.Late, &out.ToDo, &out.Over, &out.Decisions); err != nil {
		return out, err
	}
	_, _, date := today.Parts()
	var broken int64
	err = q.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM recovery.promise WHERE state = 'waiting' AND pay_on = $2 AND ($1::uuid[] IS NULL OR office_id = ANY($1))), count(*) FILTER (WHERE state = 'kept'), count(*) FILTER (WHERE state = 'broken')
		FROM recovery.promise WHERE state IN ('kept', 'broken') AND ended_on >= $3 AND ($1::uuid[] IS NULL OR office_id = ANY($1))`, may, today, today.Add(1-date)).Scan(&out.Promises, &out.Kept, &broken)
	out.Broken = &broken
	return out, err
}

// promise is one with what the database keeps beside it.
type promise struct {
	coreapi.Promise
	late, client     uuid.UUID
	event            uuid.UUID // the contact in which it was made
	sum              decimal.Decimal
	got              *decimal.Decimal
	remind, reminded bool
}

func promises(ctx context.Context, q database.Querier, rest string, args ...any) ([]promise, error) {
	rows, err := q.Query(ctx, `SELECT id, late_id, event_id, loan_id, client_id, currency, amount, paid, made_on, pay_on, remind, reminded, state FROM recovery.promise `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (p promise, err error) {
		return p, r.Scan(&p.Id, &p.late, &p.event, &p.Loan, &p.client, &p.Currency, &p.sum, &p.got, &p.MadeOn, &p.PayOn, &p.remind, &p.reminded, &p.State)
	})
}

// promised gives promises with the names that belong to them.
func promised(ctx context.Context, q database.Querier, list []promise) ([]coreapi.Promise, error) {
	out := make([]coreapi.Promise, len(list))
	var ids, who []uuid.UUID
	for _, p := range list {
		ids, who = append(ids, p.Loan), append(who, p.client)
	}
	names, err := clients.Names(ctx, q, who)
	if err != nil {
		return nil, err
	}
	numbers, err := loans.Numbers(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	for n, p := range list {
		c, err := organisation.Currency(ctx, q, p.Currency)
		if err != nil {
			return nil, err
		}
		text := func(d decimal.Decimal) string { return d.StringFixed(int32(c.Decimals())) }
		p.Client, p.Number, p.Amount = coreapi.Named{Id: p.client, Name: names[p.client]}, numbers[p.Loan], text(p.sum)
		if p.got != nil {
			got := text(*p.got)
			p.Paid = &got
		}
		out[n] = p.Promise
	}
	return out, nil
}

func Promises(ctx context.Context, q database.Querier, p coreapi.ListPromisesParams) (out coreapi.PromiseList, err error) {
	out.Items = []coreapi.Promise{}
	f := filter{sql: "WHERE true"}
	if err := f.offices(ctx, q, p.Below); err != nil {
		return out, err
	}
	next, order := "(pay_on, id) < (SELECT pay_on, id FROM recovery.promise WHERE id = ?)", " ORDER BY pay_on DESC, id DESC"
	if p.State != nil {
		if f.and("state = ?", *p.State); *p.State == coreapi.PromiseWaits {
			next, order = "(pay_on, id) > (SELECT pay_on, id FROM recovery.promise WHERE id = ?)", " ORDER BY pay_on, id"
		}
	}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	if after != nil {
		f.and(next, *after)
	}
	limit := listing.Limit(p.Limit)
	list, err := promises(ctx, q, f.sql+order+fmt.Sprintf(" LIMIT %d", limit+1), f.args...)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].Id}.Text()
	}
	out.Items, err = promised(ctx, q, list)
	return out, err
}

// row is one line of the history as the database has it.
type row struct {
	coreapi.LateEvent
	id, loan uuid.UUID
	user, to *uuid.UUID
	files    []uuid.UUID
}

func history(ctx context.Context, q database.Querier, rest string, args ...any) ([]row, map[uuid.UUID]string, map[uuid.UUID]string, error) {
	rows, err := q.Query(ctx, `
		SELECT id, loan_id, what, on_day, at, user_id, how, to_char(at_time, 'HH24:MI'), outside, who, reason, letter, way, to_id, title, decision, until, words, files FROM recovery.event `+rest, args...)
	if err != nil {
		return nil, nil, nil, err
	}
	var users, clientsOf []uuid.UUID
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x row, err error) {
		var outside bool
		err = r.Scan(&x.id, &x.loan, &x.What, &x.On, &x.At, &x.user, &x.How, &x.Time, &outside, &x.Who, &x.Reason, &x.Letter, &x.Way, &x.to, &x.Title, &x.Decision, &x.Until, &x.Text, &x.files)
		if outside {
			x.Outside = &outside
		}
		if x.user != nil {
			users = append(users, *x.user)
		}
		if x.to != nil {
			clientsOf = append(clientsOf, *x.to)
		}
		return x, err
	})
	if err != nil {
		return nil, nil, nil, err
	}
	by, err := access.Names(ctx, q, users)
	if err != nil {
		return nil, nil, nil, err
	}
	to, err := clients.Names(ctx, q, clientsOf)
	return list, by, to, err
}

func Letters(ctx context.Context, q database.Querier, p coreapi.ListLateLettersParams) (out coreapi.LateLetterList, err error) {
	out.Items = []coreapi.LateLetter{}
	f := filter{sql: "WHERE what = 'letter'"}
	if err := f.offices(ctx, q, p.Below); err != nil {
		return out, err
	}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	if after != nil {
		f.and("id < ?", *after)
	}
	limit := listing.Limit(p.Limit)
	list, by, to, err := history(ctx, q, f.sql+fmt.Sprintf(" ORDER BY id DESC LIMIT %d", limit+1), f.args...)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].id}.Text()
	}
	var ids []uuid.UUID
	for _, x := range list {
		ids = append(ids, x.loan)
	}
	all, err := loans.Shown(ctx, q, ids)
	for _, x := range list {
		out.Items = append(out.Items, coreapi.LateLetter{Id: x.id, Loan: x.loan, Number: all[x.loan].Number, Client: all[x.loan].Client, To: coreapi.Named{Id: *x.to, Name: to[*x.to]}, Letter: *x.Letter, Way: *x.Way, On: x.On, By: by[*x.user]})
	}
	return out, err
}

// Get gives one late loan with everything that was done, also when it is paid.
func Get(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.LateLoanFull, err error) {
	list, err := read(ctx, q, `WHERE loan_id = $1 ORDER BY id DESC LIMIT 1`, id)
	if err != nil {
		return out, err
	}
	owed, err := loans.Owed(ctx, q, []uuid.UUID{id})
	if err != nil {
		return out, err
	}
	o, still := owed[id]
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	rule, err := Rule(ctx, q)
	if err != nil {
		return out, err
	}
	if len(list) == 0 || list[0].over != nil && still {
		if !still {
			return out, record.NotFound
		}
		// It is late since this morning, and the night has not seen it.
		l, err := begin(o, today)
		if err != nil {
			return out, err
		}
		l.plans(rule, o, today, nil)
		list = []*late{l}
	}
	l := list[0]
	if reach.Check(ctx, l.office) != nil {
		return out, record.NotFound
	}
	all, err := shows(ctx, q, []*late{l})
	if err != nil {
		return out, err
	}
	out = coreapi.LateLoanFull{Late: all[0], Day: today, From: rule.From, Until: rule.Until, History: []coreapi.LateEvent{}}
	if out.Guarantors, err = loans.Guarantors(ctx, q, o); err != nil {
		return out, err
	}
	if out.Court, err = court(ctx, q, id); err != nil {
		return out, err
	}
	if out.MayTake, err = l.mayTake(ctx, q); err != nil {
		return out, err
	}
	if out.Securities, err = securities(ctx, q, id, all[0].Loan.Currency); err != nil {
		return out, err
	}
	kept, err := promises(ctx, q, `WHERE loan_id = $1 ORDER BY id DESC LIMIT 200`, id)
	if err != nil {
		return out, err
	}
	if out.Promises, err = promised(ctx, q, kept); err != nil {
		return out, err
	}
	told, by, to, err := history(ctx, q, `WHERE loan_id = $1 ORDER BY id DESC LIMIT 500`, id)
	if err != nil {
		return out, err
	}
	var papers []uuid.UUID
	for _, x := range told {
		papers = append(papers, x.files...)
	}
	facts, err := files.Facts(ctx, q, papers)
	if err != nil {
		return out, err
	}
	for _, x := range told {
		if x.user != nil {
			name := by[*x.user]
			x.By = &name
		}
		if x.to != nil {
			x.To = &coreapi.Named{Id: *x.to, Name: to[*x.to]}
		}
		if at := slices.IndexFunc(kept, func(p promise) bool { return p.event == x.id }); at >= 0 {
			x.Amount, x.PayOn = &out.Promises[at].Amount, &out.Promises[at].PayOn
		}
		if len(x.files) > 0 {
			var list []coreapi.File
			for _, f := range x.files {
				list = append(list, facts[f])
			}
			x.Files = &list
		}
		if x.What == coreapi.LateLetterSent && !x.On.Before(l.began) {
			out.Letters++
		}
		out.History = append(out.History, x.LateEvent)
	}
	return out, nil
}

// HasFile says whether a paper belongs to a late loan that the person sees.
func HasFile(ctx context.Context, q database.Querier, id, file uuid.UUID) (bool, error) {
	list, err := read(ctx, q, `WHERE loan_id = $1 ORDER BY id DESC LIMIT 1`, id)
	if err != nil {
		return false, err
	}
	if len(list) == 0 || reach.Check(ctx, list[0].office) != nil {
		return false, record.NotFound
	}
	return files.Belongs(ctx, q, Record, id, file)
}
