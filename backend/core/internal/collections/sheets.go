package collections

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/cash"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/counter"
	"binascore.local/backend/core/internal/groups"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// row is a sheet as the database has it.
type row struct {
	id, office     uuid.UUID
	group, officer *uuid.UUID
	day            day.Date
	currency       string
	loans, savings decimal.Decimal
	field          bool
	paidOut        decimal.Decimal // to clients, from what was collected
	lines          int
	came           []coreapi.CollectionCame
	note           *string
	state          coreapi.CollectionState
	reason         *string
	user           uuid.UUID
	made           time.Time
	receiver       *uuid.UUID
	received       *time.Time
	version        int
}

func (r row) total() decimal.Decimal { return r.loans.Add(r.savings).Sub(r.paidOut) }

func read(ctx context.Context, q database.Querier, rest string, args ...any) ([]row, error) {
	rows, err := q.Query(ctx, `SELECT id, office_id, group_id, officer_id, held_on, currency, loans, savings, field, paid_out, lines, came, note, state, reason, user_id, made_at, received_by, received_at, version FROM collections.sheet `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(x pgx.CollectableRow) (r row, err error) {
		return r, x.Scan(&r.id, &r.office, &r.group, &r.officer, &r.day, &r.currency, &r.loans, &r.savings, &r.field, &r.paidOut, &r.lines, &r.came, &r.note, &r.state, &r.reason, &r.user, &r.made, &r.receiver, &r.received, &r.version)
	})
}

func one(ctx context.Context, q database.Querier, id uuid.UUID, lock string) (*row, error) {
	list, err := read(ctx, q, `WHERE id = $1 `+lock, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], reach.Check(ctx, list[0].office)
}

// line is what one client gave for one loan or into one account.
type line struct {
	client        uuid.UUID
	group         *uuid.UUID
	loan, account *uuid.UUID
	due           *decimal.Decimal
	amount        decimal.Decimal
	payment       *uuid.UUID
}

func linesOf(ctx context.Context, q database.Querier, id uuid.UUID) ([]line, error) {
	rows, err := q.Query(ctx, `SELECT client_id, group_id, loan_id, account_id, due, amount, payment_id FROM collections.line WHERE sheet_id = $1 ORDER BY n`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(x pgx.CollectableRow) (l line, err error) {
		return l, x.Scan(&l.client, &l.group, &l.loan, &l.account, &l.due, &l.amount, &l.payment)
	})
}

// called names each line for a person: who gave it, and for what.
func called(ctx context.Context, q database.Querier, list []line) ([]string, error) {
	var who, lent, into []uuid.UUID
	for _, l := range list {
		who = append(who, l.client)
		if l.loan != nil {
			lent = append(lent, *l.loan)
		} else {
			into = append(into, *l.account)
		}
	}
	names, err := clients.Names(ctx, q, who)
	if err != nil {
		return nil, err
	}
	numbers, err := loans.Numbers(ctx, q, lent)
	if err != nil {
		return nil, err
	}
	saved, err := accounts.Briefs(ctx, q, into)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(list))
	for n, l := range list {
		if l.loan != nil {
			out[n] = names[l.client] + ", loan " + numbers[*l.loan]
		} else {
			out[n] = names[l.client] + ", account " + saved[*l.account].Number
		}
	}
	return out, nil
}

// kept is what the audit trail has of a sheet.
type kept struct {
	Of       string   `json:"of"`
	Day      day.Date `json:"day"`
	Currency string   `json:"currency"`
	Loans    string   `json:"for loans"`
	Savings  string   `json:"into accounts"`
	PaidOut  *string  `json:"paid out,omitempty"`
	Lines    []string `json:"lines"`
	Note     *string  `json:"note,omitempty"`
	State    string   `json:"state"`
	Reason   *string  `json:"reason,omitempty"`
	Version  int      `json:"version"`
}

// of names from whom a sheet collects.
func (r row) of(ctx context.Context, q database.Querier) (string, error) {
	if r.officer != nil {
		name, _, err := organisation.EmployeePlace(ctx, q, *r.officer)
		return "Clients of " + name, err
	}
	names, err := clients.Names(ctx, q, []uuid.UUID{*r.group})
	return names[*r.group], err
}

func keeps(ctx context.Context, q database.Querier, id uuid.UUID) (*kept, error) {
	r, err := one(ctx, q, id, "")
	if err != nil || r == nil {
		return nil, err
	}
	text, err := texts(ctx, q, r.currency)
	if err != nil {
		return nil, err
	}
	list, err := linesOf(ctx, q, id)
	if err != nil {
		return nil, err
	}
	names, err := called(ctx, q, list)
	if err != nil {
		return nil, err
	}
	out := &kept{Day: r.day, Currency: r.currency, Loans: text(r.loans), Savings: text(r.savings), Lines: names, Note: r.note, State: string(r.state), Reason: r.reason, Version: r.version}
	if r.paidOut.IsPositive() {
		paid := text(r.paidOut)
		out.PaidOut = &paid
	}
	for n, l := range list {
		out.Lines[n] += ": " + text(l.amount)
	}
	out.Of, err = r.of(ctx, q)
	return out, err
}

// checked compares the lines of a form with the loans and accounts of now.
func (w whose) checked(ctx context.Context, tx pgx.Tx, in coreapi.CollectionSheetInput, currency money.Currency) ([]line, error) {
	var who []uuid.UUID
	for _, x := range in.Lines {
		who = append(who, x.ClientId)
	}
	lent, err := loans.CollectFrom(ctx, tx, who, in.Day, in.Currency)
	if err != nil {
		return nil, err
	}
	saved, err := accounts.SavingsOf(ctx, tx, who, in.Currency)
	if err != nil {
		return nil, err
	}
	step, err := cash.Step(ctx, tx, in.Currency)
	if err != nil {
		return nil, err
	}
	out := make([]line, len(in.Lines))
	have := map[uuid.UUID]bool{}
	for n, x := range in.Lines {
		field := "lines." + strconv.Itoa(n) + "."
		l := line{client: x.ClientId, loan: x.LoanId, account: x.AccountId}
		if (l.loan == nil) == (l.account == nil) {
			return nil, httpapi.Wrong(field+"loan_id", "field_missing", "choose a loan or an account")
		}
		if !w.has(l.client) {
			return nil, httpapi.Wrong(field+"client_id", "not_member", "this client was not a member on this day")
		}
		if g, there := w.member[l.client]; there {
			l.group = &g
		}
		amount, err := money.Parse(x.Amount, currency)
		switch {
		case err != nil:
			return nil, httpapi.Wrong(field+"amount", "too_many_decimals", fmt.Sprintf("at most %d digits after the point", currency.Decimals()))
		case !amount.IsPositive():
			return nil, httpapi.Wrong(field+"amount", "field_wrong", "this must be more than zero")
		case step != nil && !amount.Decimal().Mod(*step).IsZero():
			return nil, cash.NotPayable(field+"amount", in.Currency, *step)
		}
		l.amount = amount.Decimal()
		var key uuid.UUID
		if l.loan != nil {
			key = *l.loan
			at := slices.IndexFunc(lent, func(t loans.ToCollect) bool { return t.ID == key && t.Client == l.client })
			if at < 0 {
				return nil, httpapi.Wrong(field+"loan_id", "not_found", "this client has no such loan that runs")
			}
			l.due = &lent[at].Due
			_, err := loans.CanPay(reach.Without(ctx), tx, key, x.Amount, step)
			var why httpapi.Problem
			if errors.As(err, &why) {
				why.Field = field + "amount"
				return nil, why
			} else if err != nil {
				return nil, err
			}
		} else {
			key = *l.account
			if !slices.ContainsFunc(saved, func(b accounts.Brief) bool { return b.ID == key && b.Client == l.client }) {
				return nil, httpapi.Wrong(field+"account_id", "not_found", "this client has no such savings account in use")
			}
		}
		if have[key] {
			return nil, httpapi.Wrong(field+"amount", "twice", "this loan or account stands here twice")
		}
		have[key], out[n] = true, l
	}
	return out, nil
}

// came checks who came. A group that has its list already keeps that one.
func (w whose) came(ctx context.Context, q database.Querier, in coreapi.CollectionSheetInput) error {
	count := map[uuid.UUID]map[uuid.UUID]bool{}
	for n, x := range in.Came {
		field := "came." + strconv.Itoa(n) + "."
		if g, there := w.member[x.ClientId]; !there || g != x.GroupId {
			return httpapi.Wrong(field+"client_id", "not_member", "this client was not a member on this day")
		}
		if !x.Came.Valid() {
			return httpapi.Wrong(field+"came", "field_wrong", "choose how this member came")
		}
		if count[x.GroupId] == nil {
			count[x.GroupId] = map[uuid.UUID]bool{}
			if _, there, err := groups.Came(ctx, q, x.GroupId, in.Day); err != nil {
				return err
			} else if there {
				return problem("meeting_there", "somebody wrote down already who came; read the sheet again")
			}
		}
		if count[x.GroupId][x.ClientId] {
			return httpapi.Wrong(field+"client_id", "twice", "this member stands here twice")
		}
		count[x.GroupId][x.ClientId] = true
	}
	for client, g := range w.member {
		if count[g] != nil && !count[g][client] {
			names, err := clients.Names(ctx, q, []uuid.UUID{client})
			if err != nil {
				return err
			}
			return httpapi.Wrong("came", "member_missing", "say how "+names[client]+" came")
		}
	}
	return nil
}

// Save writes a sheet, or writes one again that no teller took yet.
func Save(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.CollectionSheetInput) (int, error) {
	return write(ctx, tx, c, id, in, false, decimal.Zero)
}

// FromField writes the sheet of an officer from what the field app collected.
// out was paid to clients from it. Without a sheet that is still open for the
// day, a new one begins. It gives the sheet.
func FromField(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.CollectionSheetInput, out decimal.Decimal) (id uuid.UUID, err error) {
	err = tx.QueryRow(ctx, `SELECT id, version, held_on FROM collections.sheet WHERE officer_id = $1 AND currency = $2 AND field AND state IN ('open', 'returned') FOR UPDATE`, in.OfficerId, in.Currency).
		Scan(&id, &in.Version, &in.Day)
	if errors.Is(err, pgx.ErrNoRows) {
		in.Version = 0
		id, err = uuid.NewV7()
	}
	if err != nil {
		return id, err
	}
	in.Day = c.BusinessDate
	_, err = write(ctx, tx, c, id, in, true, out)
	return id, err
}

func write(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.CollectionSheetInput, field bool, out decimal.Decimal) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	if in.Note != nil && strings.TrimSpace(*in.Note) == "" {
		in.Note = nil
	}
	if err := record.Texts(map[string]*string{"note": in.Note}); err != nil {
		return 0, err
	}
	if c.BusinessDate.Before(in.Day) || in.Day.Before(c.BusinessDate.Add(-mostDays)) {
		return 0, httpapi.Wrong("day", "field_wrong", "a sheet is for today or one of the 7 days before")
	}
	was, err := one(ctx, tx, id, `FOR UPDATE`)
	if err != nil {
		return 0, err
	}
	if was != nil {
		switch {
		case was.state != coreapi.CollectionOpen && was.state != coreapi.CollectionReturned:
			return 0, errOver
		case was.field != field:
			return 0, errField
		case !same(was.group, in.GroupId) || !same(was.officer, in.OfficerId):
			return 0, httpapi.Wrong("group_id", "field_wrong", "a sheet stays with its group or loan officer")
		}
	}
	currency, err := organisation.ActiveCurrency(ctx, tx, "currency", in.Currency)
	if err != nil {
		return 0, err
	}
	w, err := find(ctx, tx, in.GroupId, in.OfficerId, in.Day)
	if err != nil {
		return 0, err
	}
	list, err := w.checked(ctx, tx, in, currency)
	if err != nil {
		return 0, err
	}
	if err := w.came(ctx, tx, in); err != nil {
		return 0, err
	}
	lent, saved := decimal.Zero, decimal.Zero
	for _, l := range list {
		if l.loan != nil {
			lent = lent.Add(l.amount)
		} else {
			saved = saved.Add(l.amount)
		}
	}
	rules := map[string]error{"sheet_pkey": record.Changed, "sheet_group": errThere, "sheet_officer": errThere}
	return record.Save(ctx, tx, c, audit.Line{Record: Record, ID: id, Office: w.office}, in.Version, rules, func() (*kept, error) { return keeps(ctx, tx, id) }, func() error {
		if err := record.Write(ctx, tx, in.Version, `
			INSERT INTO collections.sheet (id, office_id, group_id, officer_id, held_on, currency, loans, savings, lines, came, note, user_id, change_id, field, paid_out, state, version)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, 'open', $16::integer + 1)`, `
			UPDATE collections.sheet SET held_on = $5, currency = $6, loans = $7, savings = $8, lines = $9, came = $10, note = $11, user_id = $12, change_id = $13, paid_out = $15, state = 'open', reason = NULL, version = version + 1
			WHERE id = $1 AND office_id = $2 AND group_id IS NOT DISTINCT FROM $3 AND officer_id IS NOT DISTINCT FROM $4 AND field = $14 AND version = $16`,
			id, w.office, in.GroupId, in.OfficerId, in.Day, in.Currency, lent, saved, len(list), in.Came, in.Note, c.Actor.ID, c.ID, field, out); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM collections.line WHERE sheet_id = $1`, id); err != nil {
			return err
		}
		_, err := tx.CopyFrom(ctx, pgx.Identifier{"collections", "line"}, []string{"sheet_id", "n", "client_id", "group_id", "loan_id", "account_id", "due", "amount"}, pgx.CopyFromSlice(len(list), func(n int) ([]any, error) {
			l := list[n]
			return []any{id, n, l.client, l.group, l.loan, l.account, l.due, l.amount}, nil
		}))
		return err
	})
}

func same(a, b *uuid.UUID) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// held reads a sheet that somebody wants to bring to its end.
func held(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int, states ...coreapi.CollectionState) (*row, error) {
	r, err := one(ctx, tx, id, `FOR UPDATE`)
	switch {
	case err != nil:
		return nil, err
	case r == nil:
		return nil, record.NotFound
	case !slices.Contains(states, r.state):
		return nil, errOver
	case r.version != version:
		return nil, record.Changed
	}
	return r, nil
}

// goes brings a sheet into another state.
func (m *Module) goes(ctx context.Context, tx pgx.Tx, c change.Record, r *row, state coreapi.CollectionState, reason *string) (int, error) {
	if reason != nil {
		if err := record.Texts(map[string]*string{"reason": reason}); err != nil {
			return 0, err
		}
	}
	version, err := record.Save(ctx, tx, c, audit.Line{Record: Record, ID: r.id, Office: r.office}, r.version, nil, func() (*kept, error) { return keeps(ctx, tx, r.id) }, func() error {
		var by *uuid.UUID
		if state == coreapi.CollectionReceived {
			by = &c.Actor.ID
		}
		done, err := tx.Exec(ctx, `UPDATE collections.sheet SET state = $2, reason = $3, received_by = $4, received_at = CASE WHEN $4::uuid IS NOT NULL THEN clock_timestamp() END, change_id = $5, version = version + 1 WHERE id = $1 AND version = $6`,
			r.id, state, reason, by, c.ID, r.version)
		if err == nil && done.RowsAffected() == 0 {
			err = record.ErrVersion
		}
		return err
	})
	if err == nil && r.field && m.Went != nil {
		err = m.Went(ctx, tx, c, r.id, state)
	}
	return version, err
}

func (m *Module) End(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.CollectionReason) (int, error) {
	r, err := held(ctx, tx, id, in.Version, coreapi.CollectionOpen, coreapi.CollectionReturned)
	if err != nil {
		return 0, err
	}
	return m.goes(ctx, tx, c, r, coreapi.CollectionEnded, &in.Reason)
}

func (m *Module) Return(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.CollectionReason) (int, error) {
	r, err := held(ctx, tx, id, in.Version, coreapi.CollectionOpen)
	switch {
	case err != nil:
		return 0, err
	case r.user == c.Actor.ID:
		return 0, errOwn
	}
	return m.goes(ctx, tx, c, r, coreapi.CollectionReturned, &in.Reason)
}

// Receive books a sheet when its cash is counted: every line with its own
// receipt, and who came to the meeting.
func (m *Module) Receive(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.CollectionCash) (int, error) {
	r, err := held(ctx, tx, id, in.Version, coreapi.CollectionOpen)
	switch {
	case err != nil:
		return 0, err
	case r.user == c.Actor.ID:
		return 0, errOwn
	}
	counted, err := money.ParseDecimal(in.Cash)
	if err != nil {
		return 0, httpapi.Wrong("cash", "field_wrong", "this is no amount")
	}
	if !counted.Equal(r.total()) {
		return 0, errCash
	}
	version, err := m.goes(ctx, tx, c, r, coreapi.CollectionReceived, nil)
	if err != nil {
		return 0, err
	}
	list, err := linesOf(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	names, err := called(ctx, tx, list)
	if err != nil {
		return 0, err
	}
	writer, err := access.Names(ctx, tx, []uuid.UUID{r.user})
	if err != nil {
		return 0, err
	}
	take := make([]counter.Collected, len(list))
	for n, l := range list {
		take[n] = counter.Collected{Client: l.client, Loan: l.loan, Into: l.account, Amount: l.amount.String(), Called: names[n]}
	}
	paid, err := m.Counter.TakeSheet(ctx, tx, c, writer[r.user], "Collection sheet of "+r.day.String(), take, counter.PaidOut{Sheet: r.id, Office: r.office, Currency: r.currency, Amount: r.paidOut})
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE collections.line l SET payment_id = p.id FROM unnest($2::uuid[]) WITH ORDINALITY p(id, n) WHERE l.sheet_id = $1 AND l.n = p.n - 1`, id, paid); err != nil {
		return 0, err
	}
	return version, m.meetings(ctx, tx, c, r)
}

// meetings writes down who came, for groups without a list.
func (m *Module) meetings(ctx context.Context, tx pgx.Tx, c change.Record, r *row) error {
	came := map[uuid.UUID][]coreapi.CollectionCame{}
	var order []uuid.UUID
	for _, x := range r.came {
		if came[x.GroupId] == nil {
			order = append(order, x.GroupId)
		}
		came[x.GroupId] = append(came[x.GroupId], x)
	}
	for _, g := range order {
		_, there, err := groups.Came(ctx, tx, g, r.day)
		if err != nil {
			return err
		}
		if there {
			continue
		}
		var in coreapi.GroupMeetingInput
		for _, x := range came[g] {
			in.Members = append(in.Members, struct {
				Came coreapi.Attendance `json:"came"`
				Id   uuid.UUID          `json:"id"`
			}{x.Came, x.ClientId})
		}
		if _, err := m.Groups.SaveMeeting(ctx, tx, c, g, r.day, in); err != nil {
			return err
		}
	}
	return nil
}

func shows(ctx context.Context, q database.Querier, list []row) ([]coreapi.CollectionSheet, error) {
	var offices, people, officers, bases []uuid.UUID
	for _, r := range list {
		offices, people = append(offices, r.office), append(people, r.user)
		if r.receiver != nil {
			people = append(people, *r.receiver)
		}
		if r.officer != nil {
			officers = append(officers, *r.officer)
		} else {
			bases = append(bases, *r.group)
		}
	}
	at, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	users, err := access.Names(ctx, q, people)
	if err != nil {
		return nil, err
	}
	groupNames, err := clients.Names(ctx, q, bases)
	if err != nil {
		return nil, err
	}
	staff, err := organisation.EmployeesNamed(ctx, q, officers)
	if err != nil {
		return nil, err
	}
	out := make([]coreapi.CollectionSheet, len(list))
	for n, r := range list {
		text, err := texts(ctx, q, r.currency)
		if err != nil {
			return nil, err
		}
		x := coreapi.CollectionSheet{Id: r.id, Office: coreapi.Named{Id: r.office, Name: at[r.office]}, Day: r.day, Currency: r.currency, Loans: text(r.loans), Savings: text(r.savings), Total: text(r.total()), Lines: r.lines,
			State: r.state, Version: r.version, By: coreapi.Named{Id: r.user, Name: users[r.user]}, MadeAt: r.made, ReceivedAt: r.received, Reason: r.reason}
		if r.receiver != nil {
			name := users[*r.receiver]
			x.ReceivedBy = &name
		}
		if r.field {
			paid := text(r.paidOut)
			x.FromField, x.PaidOut = &r.field, &paid
		}
		if r.officer != nil {
			if at := slices.IndexFunc(staff, func(s coreapi.Named) bool { return s.Id == *r.officer }); at >= 0 {
				x.Officer = &staff[at]
			}
		} else {
			x.Group = &coreapi.Named{Id: *r.group, Name: groupNames[*r.group]}
		}
		out[n] = x
	}
	return out, nil
}

// List gives the sheets, the newest first.
func List(ctx context.Context, q database.Querier, me uuid.UUID, p coreapi.ListCollectionSheetsParams) (out coreapi.CollectionSheetList, err error) {
	out.Items = []coreapi.CollectionSheet{}
	where, args := "WHERE true", []any{}
	and := func(sql string, value any) {
		args = append(args, value)
		where += " AND " + strings.ReplaceAll(sql, "?", "$"+strconv.Itoa(len(args)))
	}
	may := reach.List(ctx)
	if p.Below != nil {
		list, err := organisation.OfficesBelow(ctx, q, *p.Below)
		if err != nil {
			return out, err
		}
		may = reach.Both(may, append(list, *p.Below))
	}
	if may != nil {
		and("office_id = ANY(?)", may)
	}
	if p.State != nil {
		and("state = ?", *p.State)
	}
	if p.Mine != nil && *p.Mine {
		and("user_id = ?", me)
	}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	if after != nil {
		and("id < ?", *after)
	}
	limit := listing.Limit(p.Limit)
	list, err := read(ctx, q, where+fmt.Sprintf(" ORDER BY id DESC LIMIT %d", limit+1), args...)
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

// Get gives one sheet with what each client gave.
func Get(ctx context.Context, q database.Querier, me, id uuid.UUID) (out coreapi.CollectionSheetFull, err error) {
	r, err := one(ctx, q, id, "")
	if err != nil {
		return out, err
	}
	if r == nil {
		return out, record.NotFound
	}
	top, err := shows(ctx, q, []row{*r})
	if err != nil {
		return out, err
	}
	out.Sheet, out.Note, out.Own = top[0], r.note, r.user == me
	text, err := texts(ctx, q, r.currency)
	if err != nil {
		return out, err
	}
	list, err := linesOf(ctx, q, id)
	if err != nil {
		return out, err
	}
	var who, lent, into []uuid.UUID
	member := map[uuid.UUID]uuid.UUID{}
	for _, l := range list {
		who = append(who, l.client)
		if l.group != nil {
			member[l.client] = *l.group
		}
		if l.loan != nil {
			lent = append(lent, *l.loan)
		} else {
			into = append(into, *l.account)
		}
	}
	for _, x := range r.came {
		who, member[x.ClientId] = append(who, x.ClientId), x.GroupId
	}
	loan, err := loans.Shown(ctx, q, lent)
	if err != nil {
		return out, err
	}
	account, err := accounts.Briefs(ctx, q, into)
	if err != nil {
		return out, err
	}
	s := newSheet(who)
	for _, l := range list {
		x, paid := s.of(l.client), text(l.amount)
		if l.loan != nil {
			a := loan[*l.loan]
			x.Loans = append(x.Loans, coreapi.CollectionLoan{Id: *l.loan, Number: a.Number, Due: text(*l.due), LateDays: a.LateDays, Balance: a.Balance, Paid: &paid, Payment: l.payment})
		} else {
			b := account[*l.account]
			x.Savings = append(x.Savings, coreapi.CollectionSaving{Id: b.ID, Number: b.Number, Product: b.Product, Paid: &paid, Payment: l.payment})
		}
	}
	for _, x := range r.came {
		s.of(x.ClientId).Came = &x.Came
	}
	out.Clients, err = s.named(ctx, q, member, func(*coreapi.CollectionClient) bool { return true })
	return out, err
}
