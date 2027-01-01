package limits

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

type officeLimit struct {
	id                         uuid.UUID
	offices                    []uuid.UUID
	kind                       coreapi.LimitKind
	currency                   string
	each, clientDay, officeDay *decimal.Decimal
	transfers                  bool
	channels                   []string
	hours                      coreapi.LimitHours
	temporary                  bool
	reason                     coreapi.LimitReason
	note                       *string
	starts                     time.Time
	ends                       *time.Time
	review                     *day.Date
	endReason                  *string
	version                    int
	change                     uuid.UUID
	ended                      *uuid.UUID
	state                      coreapi.LimitState
	nearest                    string // the office through which it counts for a payment
}

// state says in SQL whether something with a start and an end counts now.
func state(ends string) string {
	return `CASE WHEN ` + ends + ` <= clock_timestamp() THEN 'ended' WHEN starts_at > clock_timestamp() THEN 'waiting' ELSE 'active' END`
}

func officeLimits(ctx context.Context, q database.Querier, rest string, args ...any) ([]officeLimit, error) {
	rows, err := q.Query(ctx, `SELECT id, offices, kind, currency, each, client_day, office_day, transfers, channels, hours, temporary, reason, note, starts_at, ends_at, review_on, end_reason, version, change_id, end_id, `+state("ends_at")+` FROM limits.office_limit `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (l officeLimit, err error) {
		return l, r.Scan(&l.id, &l.offices, &l.kind, &l.currency, &l.each, &l.clientDay, &l.officeDay, &l.transfers, &l.channels, &l.hours, &l.temporary, &l.reason, &l.note, &l.starts, &l.ends, &l.review, &l.endReason, &l.version, &l.change, &l.ended, &l.state)
	})
}

// whole is the branch whose sum of the day counts. The limit of a district is
// one for each branch below it.
func (l officeLimit) whole(w want) uuid.UUID {
	if l.kind == coreapi.LimitCashAt {
		return w.office
	}
	return w.home
}

const now = `starts_at <= clock_timestamp() AND (ends_at IS NULL OR ends_at > clock_timestamp())`

// counting gives the limits of offices that count for a payment.
func (m *Module) counting(ctx context.Context, q database.Querier, w want, home, paid []uuid.UUID) ([]officeLimit, error) {
	list, err := officeLimits(ctx, q, `WHERE `+now+` AND currency = $1 AND (kind = 'clients_of' AND offices && $2 OR kind = 'cash_at' AND $3 AND offices && $4) ORDER BY id`, w.currency, home, w.cash, paid)
	if err != nil {
		return nil, err
	}
	var out []officeLimit
	works := map[uuid.UUID]bool{}
	names := map[uuid.UUID]string{}
	if len(list) > 0 {
		if names, err = organisation.OfficeNames(ctx, q, slices.Concat(home, paid)); err != nil {
			return nil, err
		}
	}
	for _, l := range list {
		if !l.transfers && !w.cash || l.channels != nil && !slices.Contains(l.channels, string(w.channel)) {
			continue
		}
		if l.hours == coreapi.HoursOutside {
			at := l.whole(w)
			open, known := works[at]
			if !known {
				if open, err = m.Works(ctx, q, at); err != nil {
					return nil, err
				}
				works[at] = open
			}
			if open {
				continue
			}
		}
		way := home
		if l.kind == coreapi.LimitCashAt {
			way = paid
		}
		for _, id := range way {
			if slices.Contains(l.offices, id) {
				l.nearest = names[id]
				break
			}
		}
		out = append(out, l)
	}
	return out, nil
}

// amounts gives the three amounts with their names in the form.
func (l officeLimit) amounts() [3]*decimal.Decimal {
	return [3]*decimal.Decimal{l.each, l.clientDay, l.officeDay}
}

var amountFields = [3]string{"each", "client_day", "office_day"}

func (l officeLimit) told(m moneys) string {
	var out []string
	for n, words := range [3]string{"at once", "for one client in a day", "for a whole branch in a day"} {
		if d := l.amounts()[n]; d != nil {
			out = append(out, m.full(*d)+" "+words)
		}
	}
	return strings.Join(out, ", ")
}

// covers says whether this limit, when it is not higher, makes another one
// useless: it counts at least the same payments.
func (l officeLimit) covers(o officeLimit) bool {
	if l.kind != o.kind || l.currency != o.currency || o.transfers && !l.transfers || l.hours == coreapi.HoursOutside && o.hours != l.hours {
		return false
	}
	return l.channels == nil || o.channels != nil && !slices.ContainsFunc(o.channels, func(c string) bool { return !slices.Contains(l.channels, c) })
}

// moments checks the start and the end of a limit or a block.
func moments(now time.Time, startsNow bool, starts *time.Time) (time.Time, error) {
	if startsNow {
		return now, nil
	}
	if starts == nil {
		return now, httpapi.Wrong("starts_at", "field_missing", "say when it starts")
	}
	if starts.Before(now) {
		return now, nil // it waited for its approval so long
	}
	return *starts, nil
}

func (m *Module) limitForm(ctx context.Context, tx pgx.Tx, in coreapi.OfficeLimitInput) (l officeLimit, money moneys, names map[uuid.UUID]string, err error) {
	if names, err = places(ctx, tx, in.Offices); err != nil {
		return l, money, nil, err
	}
	if _, err := organisation.ActiveCurrency(ctx, tx, "currency", in.Currency); err != nil {
		return l, money, nil, err
	}
	if money, err = moneyIn(ctx, tx, in.Currency); err != nil {
		return l, money, nil, err
	}
	l = officeLimit{offices: in.Offices, kind: in.Kind, currency: in.Currency, transfers: in.Transfers, hours: in.Hours, temporary: in.Temporary, reason: in.Reason, note: in.Note, version: 1}
	for n, field := range []struct {
		text *string
		to   **decimal.Decimal
	}{{in.Each, &l.each}, {in.ClientDay, &l.clientDay}, {in.OfficeDay, &l.officeDay}} {
		if *field.to, err = money.read(amountFields[n], field.text); err != nil {
			return l, money, nil, err
		}
	}
	var last *decimal.Decimal
	for n, d := range l.amounts() {
		if d == nil {
			continue
		}
		if last != nil && d.LessThan(*last) {
			return l, money, nil, httpapi.Wrong(amountFields[n], "order_wrong", "this is less than the amount above it")
		}
		last = d
	}
	if last == nil {
		return l, money, nil, httpapi.Wrong("each", "field_missing", "give at least one amount")
	}
	if l.kind == coreapi.LimitCashAt && l.transfers {
		return l, money, nil, httpapi.Wrong("transfers", "field_wrong", "a branch pays out only cash")
	}
	if in.Channels != nil {
		for _, c := range *in.Channels {
			l.channels = append(l.channels, string(c))
		}
	}
	if err := words("note", &l.note); err != nil {
		return l, money, nil, err
	}
	if err := explained(l.reason == coreapi.ReasonOther, l.note); err != nil {
		return l, money, nil, err
	}
	at, err := clock(ctx, tx)
	if err != nil {
		return l, money, nil, err
	}
	if l.starts, err = moments(at, in.StartsNow, in.StartsAt); err != nil {
		return l, money, nil, err
	}
	if l.temporary {
		if in.EndsAt == nil {
			return l, money, nil, httpapi.Wrong("ends_at", "field_missing", "a temporary limit has an end")
		}
		if !in.EndsAt.After(l.starts) {
			return l, money, nil, httpapi.Wrong("ends_at", "date_order", "the end comes after the start")
		}
		l.ends = in.EndsAt
		return l, money, names, nil
	}
	if in.ReviewOn == nil {
		return l, money, nil, httpapi.Wrong("review_on", "field_missing", "say when somebody looks at this limit again")
	}
	today, err := organisation.BusinessDate(ctx, tx)
	if err == nil && !today.Before(*in.ReviewOn) {
		err = httpapi.Wrong("review_on", "date_past", "this day has passed")
	}
	l.review = in.ReviewOn
	return l, money, names, err
}

// standing gives the limits without an end that count for an office through
// itself or one above it, the nearest first.
func standing(ctx context.Context, q database.Querier, office uuid.UUID, l officeLimit, but *uuid.UUID) (own, above []officeLimit, err error) {
	way, err := around(ctx, q, office)
	if err != nil {
		return nil, nil, err
	}
	list, err := officeLimits(ctx, q, `WHERE NOT temporary AND ends_at IS NULL AND kind = $1 AND currency = $2 AND offices && $3 AND id IS DISTINCT FROM $4`, l.kind, l.currency, way, but)
	if err != nil || len(list) == 0 {
		return nil, nil, err
	}
	names, err := organisation.OfficeNames(ctx, q, way)
	if err != nil {
		return nil, nil, err
	}
	for n, id := range way {
		for _, x := range list {
			if !slices.Contains(x.offices, id) {
				continue
			}
			x.nearest = names[id]
			if n == 0 {
				own = append(own, x)
			} else {
				above = append(above, x)
			}
		}
	}
	return own, above, nil
}

// fits compares a new limit with those above it and with the National Bank.
func (l officeLimit) fits(ctx context.Context, q database.Querier, m moneys, names map[uuid.UUID]string, replaces *uuid.UUID) error {
	for _, office := range l.offices {
		own, above, err := standing(ctx, q, office, l, replaces)
		if err != nil {
			return err
		}
		for _, x := range own {
			if !l.temporary && x.covers(l) && l.covers(x) {
				return problem("has_limit", names[office]+" has such a limit already; change that one")
			}
		}
		for _, x := range above {
			for n, d := range l.amounts() {
				if most := x.amounts()[n]; d != nil && most != nil && x.covers(l) && d.GreaterThan(*most) {
					return httpapi.Wrong(amountFields[n], "above_higher_office", "the limit of "+x.nearest+" is "+m.full(*most)+"; a lower office can only be stricter")
				}
			}
		}
		if !l.temporary {
			continue
		}
		for _, x := range slices.Concat(own, above) {
			for n, d := range l.amounts() {
				if most := x.amounts()[n]; d != nil && most != nil && x.covers(l) && !d.LessThan(*most) {
					return httpapi.Wrong(amountFields[n], "not_lower", "a temporary limit is lower than the standing one of "+m.full(*most))
				}
			}
		}
	}
	if l.transfers {
		return nil // the National Bank counts only cash
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return err
	}
	bank, err := nationalOn(ctx, q, l.currency, today)
	if err != nil || bank == nil {
		return err
	}
	for n, d := range [2]*decimal.Decimal{l.each, l.clientDay} {
		if most := decimal.Min(bank.personDay, bank.companyDay); d != nil && d.GreaterThan(most) {
			return httpapi.Wrong(amountFields[n], "above_national", "the limit of the National Bank is "+m.full(most)+" in a day")
		}
	}
	return nil
}

func (l officeLimit) kept(m moneys, names map[uuid.UUID]string, at func(time.Time) string) map[string]any {
	out := map[string]any{"name": listed(names, l.offices), "kind": map[coreapi.LimitKind]string{coreapi.LimitCashAt: "cash at the branch", coreapi.LimitClientsOf: "clients of the branch"}[l.kind], "currency": l.currency, "reason": reasonWords[l.reason], "from": at(l.starts)}
	for n, d := range l.amounts() {
		if d != nil {
			out[[3]string{"one withdrawal", "one client in a day", "whole branch in a day"}[n]] = m.text(*d)
		}
	}
	if l.transfers {
		out["transfers and bills too"] = true
	}
	if l.channels != nil {
		out["channels"] = strings.Join(l.channels, ", ")
	}
	if l.hours == coreapi.HoursOutside {
		out["hours"] = "outside working hours"
	}
	if l.note != nil {
		out["note"] = *l.note
	}
	if l.temporary {
		out["until"] = at(*l.ends)
	} else {
		out["look at it again on"] = l.review
	}
	return out
}

var reasonWords = map[coreapi.LimitReason]string{coreapi.ReasonSecurity: "Security problem in the area", coreapi.ReasonLittleCash: "Branch has little cash", coreapi.ReasonFraud: "Suspected fraud",
	coreapi.ReasonAuthority: "Request of an authority", coreapi.ReasonSystem: "System problem", coreapi.ReasonOther: "Other"}

// SaveLimit sets a limit. A changed limit is a new one that replaces the old
// one, so the list keeps what counted when.
func (m *Module) SaveLimit(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, id uuid.UUID, in coreapi.OfficeLimitInput) (int, error) {
	if err := record.NewID(id, 0); err != nil {
		return 0, err
	}
	l, money, names, err := m.limitForm(ctx, tx, in)
	if err != nil {
		return 0, err
	}
	l.id = id
	at, err := clockOf(ctx, tx)
	if err != nil {
		return 0, err
	}
	old := map[string]any{}
	if in.ReplacesId != nil {
		before, err := heldLimit(ctx, tx, *in.ReplacesId)
		if err != nil {
			return 0, err
		}
		if before.kind != l.kind || before.currency != l.currency || before.temporary != l.temporary || before.state == coreapi.LimitEnded {
			return 0, httpapi.Wrong("replaces_id", "field_wrong", "this limit cannot take the place of the other one")
		}
		was, err := organisation.OfficeNames(ctx, tx, before.offices)
		if err != nil {
			return 0, err
		}
		old = before.kept(money, was, at)
		if _, err := tx.Exec(ctx, `UPDATE limits.office_limit SET ends_at = greatest($2, starts_at), end_reason = 'A new limit took its place', end_id = $3, version = version + 1 WHERE id = $1`, before.id, l.starts, c.ID); err != nil {
			return 0, err
		}
	}
	if err := l.fits(ctx, tx, money, names, in.ReplacesId); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO limits.office_limit (id, offices, kind, currency, each, client_day, office_day, transfers, channels, hours, temporary, reason, note, starts_at, ends_at, review_on, replaces_id, version, change_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, 1, $18)`,
		id, l.offices, l.kind, l.currency, l.each, l.clientDay, l.officeDay, l.transfers, l.channels, l.hours, l.temporary, l.reason, l.note, l.starts, l.ends, l.review, in.ReplacesId, c.ID); err != nil {
		return 0, err
	}
	if in.TellClients {
		if err := tells(ctx, tx, id, "limit", l.starts); err != nil {
			return 0, err
		}
	}
	line := audit.Line{Record: LimitRecord, ID: id, Office: place(l.offices), New: l.kept(money, names, at)}
	if len(old) > 0 {
		line.Old = old
	}
	if err := audit.Changed(reach.Without(ctx), tx, c, line); err != nil {
		return 0, err
	}
	if in.TellBranch && !c.Trial() {
		for _, o := range l.offices {
			if err := m.tellBelow(ctx, tx, keys, o, staffLimit, map[string]string{"office": names[o], "from": at(l.starts), "amount": l.told(money)}); err != nil {
				return 0, err
			}
		}
	}
	return 1, asksHigher(ctx, tx, c, l.offices...)
}

func tells(ctx context.Context, tx pgx.Tx, id uuid.UUID, what string, starts time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO limits.telling (record_id, what, starts_at) VALUES ($1, $2, $3)`, id, what, starts)
	return err
}

func heldLimit(ctx context.Context, tx pgx.Tx, id uuid.UUID) (officeLimit, error) {
	list, err := officeLimits(ctx, tx, `WHERE id = $1 FOR UPDATE`, id)
	if err != nil {
		return officeLimit{}, err
	}
	if len(list) == 0 {
		return officeLimit{}, record.NotFound
	}
	for _, o := range list[0].offices {
		if err := reach.Check(ctx, o); err != nil {
			return list[0], err
		}
	}
	return list[0], nil
}

// EndLimit ends a limit before its time.
func (m *Module) EndLimit(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.LimitEnd) (int, error) {
	l, err := heldLimit(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if l.version != in.Version {
		return 0, record.Changed
	}
	if l.state == coreapi.LimitEnded {
		return 0, problem("over_already", "this is over already")
	}
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	names, err := organisation.OfficeNames(ctx, tx, l.offices)
	if err != nil {
		return 0, err
	}
	money, err := moneyIn(ctx, tx, l.currency)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE limits.office_limit SET ends_at = clock_timestamp(), end_reason = $2, end_id = $3, version = version + 1 WHERE id = $1`, id, in.Reason, c.ID); err != nil {
		return 0, err
	}
	at, err := clockOf(ctx, tx)
	if err != nil {
		return 0, err
	}
	old := l.kept(money, names, at)
	done := map[string]any{"name": old["name"], "what": "ended", "reason": in.Reason}
	if err := audit.Changed(reach.Without(ctx), tx, c, audit.Line{Record: LimitRecord, ID: id, Office: place(l.offices), Old: old, New: done}); err != nil {
		return 0, err
	}
	return l.version + 1, asksHigher(ctx, tx, c, l.offices...)
}

// inState gives the condition of a list by state.
func inState(s *coreapi.LimitState, ends string) string {
	switch {
	case s == nil:
		return `true`
	case *s == coreapi.LimitEnded:
		return ends + ` <= clock_timestamp()`
	case *s == coreapi.LimitWaiting:
		return `starts_at > clock_timestamp() AND (` + ends + ` IS NULL OR ` + ends + ` > clock_timestamp())`
	}
	return `starts_at <= clock_timestamp() AND (` + ends + ` IS NULL OR ` + ends + ` > clock_timestamp())`
}

// ask puts together the conditions of a list.
type ask struct {
	parts []string
	args  []any
}

func (a *ask) and(sql string, v any) {
	a.args = append(a.args, v)
	a.parts = append(a.parts, strings.ReplaceAll(sql, "?", "$"+strconv.Itoa(len(a.args))))
}

// page ends the question of a list and cuts what is too much.
func (a *ask) page(limit int) string {
	return `WHERE ` + strings.Join(append(a.parts, "true"), ` AND `) + ` ORDER BY id DESC LIMIT ` + strconv.Itoa(limit+1)
}

func (m *Module) Limits(ctx context.Context, q database.Querier, p coreapi.ListOfficeLimitsParams) (out coreapi.OfficeLimitList, err error) {
	out.Items = []coreapi.OfficeLimit{}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	offices, err := seen(ctx, q, p.Below)
	if err != nil {
		return out, err
	}
	a := ask{parts: []string{inState(p.State, "ends_at")}}
	if offices != nil {
		a.and(`offices && ?`, offices)
	}
	if p.Kind != nil {
		a.and(`kind = ?`, *p.Kind)
	}
	if after != nil {
		a.and(`id < ?`, *after)
	}
	limit := listing.Limit(p.Limit)
	list, err := officeLimits(ctx, q, a.page(limit), a.args...)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].id}.Text()
	}
	out.Items, err = m.showLimits(ctx, q, list)
	return out, err
}

func (m *Module) Limit(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.OfficeLimit, err error) {
	offices, err := seen(ctx, q, nil)
	if err != nil {
		return out, err
	}
	list, err := officeLimits(ctx, q, `WHERE id = $1 AND ($2::uuid[] IS NULL OR offices && $2)`, id, offices)
	if err != nil {
		return out, err
	}
	if len(list) == 0 {
		return out, record.NotFound
	}
	shown, err := m.showLimits(ctx, q, list)
	if err != nil {
		return out, err
	}
	return shown[0], nil
}

// stoppedBy counts what each limit or block stopped.
func stoppedBy(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]int, error) {
	rows, err := q.Query(ctx, `SELECT by_id, count(*) FROM limits.stopped WHERE by_id = ANY($1) GROUP BY by_id`, ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]int{}
	var id uuid.UUID
	var n int
	_, err = pgx.ForEachRow(rows, []any{&id, &n}, func() error { out[id] = n; return nil })
	return out, err
}

func named(names map[uuid.UUID]string, ids []uuid.UUID) []coreapi.Named {
	out := make([]coreapi.Named, len(ids))
	for n, id := range ids {
		out[n] = coreapi.Named{Id: id, Name: names[id]}
	}
	return out
}

func (m *Module) showLimits(ctx context.Context, q database.Querier, list []officeLimit) ([]coreapi.OfficeLimit, error) {
	var ids, offices, changes []uuid.UUID
	for _, l := range list {
		ids, offices, changes = append(ids, l.id), append(offices, l.offices...), append(changes, l.change)
		if l.ended != nil {
			changes = append(changes, *l.ended)
		}
	}
	names, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	who, err := m.Who(ctx, q, changes)
	if err != nil {
		return nil, err
	}
	stopped, err := stoppedBy(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	out := make([]coreapi.OfficeLimit, len(list))
	for n, l := range list {
		money, err := moneyIn(ctx, q, l.currency)
		if err != nil {
			return nil, err
		}
		out[n] = coreapi.OfficeLimit{Id: l.id, Version: l.version, Offices: named(names, l.offices), Kind: l.kind, Currency: l.currency, Each: money.maybe(l.each), ClientDay: money.maybe(l.clientDay), OfficeDay: money.maybe(l.officeDay),
			Transfers: l.transfers, Channels: channelsOf(l.channels), Hours: l.hours, Temporary: l.temporary, Reason: l.reason, Note: l.note, State: l.state, StartsAt: l.starts, EndsAt: l.ends, ReviewOn: l.review, EndReason: l.endReason,
			Stopped: stopped[l.id], Made: who[l.change]}
		if l.ended != nil {
			out[n].Ended = new(coreapi.LimitMade)
			*out[n].Ended = who[*l.ended]
		}
	}
	return out, nil
}

func channelsOf(list []string) *[]coreapi.PayChannel {
	if list == nil {
		return nil
	}
	out := make([]coreapi.PayChannel, len(list))
	for n, c := range list {
		out[n] = coreapi.PayChannel(c)
	}
	return &out
}

// CheckLimit says what a limit would have stopped in the last week.
func (m *Module) CheckLimit(ctx context.Context, tx pgx.Tx, in coreapi.OfficeLimitInput) (out coreapi.OfficeLimitChecked, err error) {
	l, money, _, err := m.limitForm(ctx, tx, in)
	if err != nil {
		return out, err
	}
	out.Above = []coreapi.LimitAbove{}
	shown := map[uuid.UUID]bool{}
	for _, o := range l.offices {
		own, above, err := standing(ctx, tx, o, l, in.ReplacesId)
		if err != nil {
			return out, err
		}
		for _, x := range slices.Concat(own, above) {
			if !shown[x.id] {
				shown[x.id] = true
				out.Above = append(out.Above, coreapi.LimitAbove{Office: x.nearest, Each: money.maybe(x.each), ClientDay: money.maybe(x.clientDay), OfficeDay: money.maybe(x.officeDay)})
			}
		}
	}
	branches, err := branchesOf(ctx, tx, l.offices)
	if err != nil {
		return out, err
	}
	out.Branches = len(branches)
	today, err := organisation.BusinessDate(ctx, tx)
	if err != nil {
		return out, err
	}
	if out.Withdrawals, out.Clients, err = accounts.Above(ctx, tx, accounts.Limit{Offices: branches, Paid: l.kind == coreapi.LimitCashAt, Currency: l.currency, Transfers: l.transfers, Channels: l.channels,
		Each: l.each, ClientDay: l.clientDay, OfficeDay: l.officeDay, From: today.Add(-7)}); err != nil {
		return out, err
	}
	if smallest := first(l.each, l.clientDay); l.transfers && smallest != nil && (l.channels == nil || slices.Contains(l.channels, string(coreapi.ChannelStanding))) {
		who, err := accounts.Instructions(ctx, tx, branches, nil, l.currency, smallest)
		if err != nil {
			return out, err
		}
		out.Standing = len(who)
	}
	return out, nil
}

func first(list ...*decimal.Decimal) *decimal.Decimal {
	for _, d := range list {
		if d != nil {
			return d
		}
	}
	return nil
}

// branchesOf gives the offices with clients among these and those below them.
func branchesOf(ctx context.Context, q database.Querier, offices []uuid.UUID) ([]uuid.UUID, error) {
	out := []uuid.UUID{}
	for _, o := range offices {
		below, err := organisation.OfficesBelow(ctx, q, o)
		if err != nil {
			return nil, err
		}
		out = append(out, below...)
	}
	return organisation.Branches(ctx, q, out)
}

// Numbers are the figures on top of the page.
func (m *Module) Numbers(ctx context.Context, q database.Querier) (out coreapi.LimitNumbers, err error) {
	offices, err := seen(ctx, q, nil)
	if err != nil {
		return out, err
	}
	date, first, err := today(ctx, q)
	if err != nil {
		return out, err
	}
	own := reach.List(ctx)
	return out, q.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM limits.office_limit WHERE `+now+` AND ($1::uuid[] IS NULL OR offices && $1)),
		(SELECT count(DISTINCT o) FROM limits.office_limit, unnest(offices) AS o WHERE `+now+` AND ($1::uuid[] IS NULL OR o = ANY($1))),
		(SELECT count(*) FROM limits.special WHERE stopped_at IS NULL AND last_on >= $3 AND ($4::uuid[] IS NULL OR office_id = ANY($4))),
		(SELECT count(*) FROM limits.block WHERE `+now+` AND ($1::uuid[] IS NULL OR offices && $1)),
		(SELECT count(*) FROM limits.stopped WHERE id >= $2 AND ($4::uuid[] IS NULL OR home_id = ANY($4) OR office_id = ANY($4)))`, offices, first, date, own).
		Scan(&out.Limits, &out.Offices, &out.Special, &out.Blocks, &out.StoppedToday)
}
