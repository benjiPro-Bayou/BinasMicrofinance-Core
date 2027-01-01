package accounts

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// standing is money that goes from one account to another again and again.
type standing struct {
	id, from, to uuid.UUID
	name         string
	amount       decimal.Decimal
	every        int
	unit         calculation.Unit
	first        day.Date
	until        *day.Date
	tries        int
	signed       []uuid.UUID
	status       coreapi.StandingStatus
	turn         int
	due, try     day.Date
	reason       *string
}

func standings(ctx context.Context, q database.Querier, rest string, args ...any) ([]standing, error) {
	rows, err := q.Query(ctx, `SELECT s.id, s.account_id, s.to_id, s.name, s.amount, s.every, s.unit, s.first_on, s.until_on, s.tries, s.signed_by, s.status, s.turn, s.due_on, s.try_on, s.reason FROM accounts.standing s `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (s standing, err error) {
		return s, r.Scan(&s.id, &s.from, &s.to, &s.name, &s.amount, &s.every, &s.unit, &s.first, &s.until, &s.tries, &s.signed, &s.status, &s.turn, &s.due, &s.try, &s.reason)
	})
}

// AddStanding begins a standing instruction. The signatures count for every
// payment of it.
func (m *Module) AddStanding(ctx context.Context, tx pgx.Tx, c change.Record, id, item uuid.UUID, in coreapi.StandingInput) (int, error) {
	h, amount, err := m.item(ctx, tx, c, id, item, in.Amount)
	if err != nil {
		return 0, err
	}
	if t := h.terms.Type; !t.Standing || t.Withdraw == "notice" || h.term.runs() && !h.terms.Deposit.Withdrawals {
		return 0, problem("no_standing", "this account has no standing instructions")
	}
	if err := record.Texts(map[string]*string{"name": &in.Name}); err != nil {
		return 0, err
	}
	to, err := h.other(ctx, tx, in.ToId)
	if err != nil {
		return 0, err
	}
	if in.FirstOn.Before(c.BusinessDate) {
		return 0, httpapi.Wrong("first_on", "date_wrong", "this day has passed")
	}
	if in.UntilOn != nil && in.UntilOn.Before(in.FirstOn) {
		return 0, httpapi.Wrong("until_on", "date_wrong", "this is before the first payment")
	}
	if err := h.signed(ctx, tx, amount, in.SignedBy); err != nil {
		return 0, err
	}
	signed := value(in.SignedBy)
	if signed == nil {
		signed = []uuid.UUID{}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO accounts.standing (id, account_id, to_id, name, amount, every, unit, first_on, until_on, tries, signed_by, status, due_on, try_on, change_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, 'active', $8, $8, $12)`, item, id, in.ToId, in.Name, amount, in.Every, in.Unit, in.FirstOn, in.UntilOn, in.Tries, signed, c.ID); err != nil {
		return 0, err
	}
	often := "once"
	if in.Every > 0 {
		often = fmt.Sprintf("every %d %s", in.Every, in.Unit)
	}
	return h.version, h.noted(ctx, tx, c, nil, map[string]any{"standing instruction": in.Name, "amount": h.money(amount), "to": to.number, "from": in.FirstOn, "often": often, "until": in.UntilOn})
}

// EndStanding ends a standing instruction.
func (m *Module) EndStanding(ctx context.Context, tx pgx.Tx, c change.Record, id, item uuid.UUID, in coreapi.AccountStopEnd) (int, error) {
	return m.endItem(ctx, tx, c, id, item, in, "standing instruction", `UPDATE accounts.standing SET status = 'ended', reason = $4 WHERE id = $1 AND account_id = $2 AND status = 'active' AND $3::date IS NOT NULL`)
}

// Due gives the standing instructions of tonight.
func Due(ctx context.Context, tx pgx.Tx, date day.Date, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return ids(ctx, tx, `SELECT id FROM accounts.standing WHERE status = 'active' AND try_on <= $1 AND id > $2 ORDER BY id LIMIT $3`, date, after, limit)
}

// Run pays them. One that finds too little money is tried again on the next
// days, as it was agreed, and the client hears of it.
func (m *Module) Run(ctx context.Context, tx pgx.Tx, c change.Record, ids []uuid.UUID) error {
	list, err := standings(ctx, tx, `WHERE s.id = ANY($1) AND s.status = 'active' ORDER BY s.id FOR UPDATE`, ids)
	if err != nil {
		return err
	}
	who := []uuid.UUID{}
	for _, s := range list {
		who = append(who, s.from, s.to)
	}
	slices.SortFunc(who, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	who = slices.Compact(who)
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, who...)
	if err != nil {
		return err
	}
	for _, s := range list {
		var entry uuid.UUID
		err := pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) (err error) {
			entry, err = m.stand(ctx, tx, c, s, all[s.from], all[s.to])
			return err
		})
		why := refused(err)
		if err != nil && why == "" {
			return err
		}
		if why != "" {
			// What the failed payment changed in memory is read again.
			fresh, err := hold(ctx, tx, c.BusinessDate, terms{}, who...)
			if err != nil {
				return err
			}
			all = fresh
		}
		final := false
		if err != nil && m.Refused != nil {
			if final, err = m.Refused(ctx, tx, err); err != nil {
				return err
			}
		}
		if err := s.goesOn(ctx, tx, c, all[s.from], entry, why, final); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) stand(ctx context.Context, tx pgx.Tx, c change.Record, s standing, from, to *held) (uuid.UUID, error) {
	b := booking{source: "accounts.standing", about: s.id, office: from.office, note: s.name}
	if err := m.leaves(ctx, tx, c, from, &b, move{h: from, kind: coreapi.MoveTransfer, amount: s.amount.Neg()}, &s.signed); err != nil {
		return uuid.Nil, err
	}
	p := from.sends(to, s.amount)
	p.Channel = coreapi.ChannelStanding
	if err := m.checks(ctx, tx, c, &b, p); err != nil {
		return uuid.Nil, err
	}
	if err := m.enters(ctx, tx, c, &b, to, s.amount); err != nil {
		return uuid.Nil, err
	}
	done, err := b.book(ctx, tx, c)
	if err != nil {
		return uuid.Nil, err
	}
	return done.ID, errors.Join(used(ctx, tx, c, from.id), b.told(ctx, tx, c, "standing instruction"))
}

func orNull(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// goesOn writes what became of one payment, and when the next one is.
func (s standing) goesOn(ctx context.Context, tx pgx.Tx, c change.Record, from *held, entry uuid.UUID, why string, final bool) error {
	state, waited := coreapi.RunPaid, s.due.DaysTo(c.BusinessDate)
	switch {
	case why != "" && waited < s.tries && !from.over() && !final:
		state = coreapi.RunAgain
	case why != "":
		state = coreapi.RunFailed
	}
	done, err := tx.Exec(ctx, `INSERT INTO accounts.standing_run (standing_id, due_on, status, tries, last_on, why, entry_id) VALUES ($1, $2, $3, 1, $4, nullif($5, ''), $6)
		ON CONFLICT (standing_id, due_on) DO UPDATE SET status = $3, tries = standing_run.tries + 1, last_on = $4, why = nullif($5, ''), entry_id = $6 WHERE standing_run.status = 'again'`,
		s.id, s.due, state, c.BusinessDate, why, orNull(entry))
	if err != nil {
		return err
	}
	if done.RowsAffected() == 0 {
		return errors.New("accounts: this payment of a standing instruction is over already")
	}
	last := s.due.Add(s.tries)
	if state == coreapi.RunAgain {
		if s.try == s.due {
			if err := from.tells(ctx, tx, "accounts.standing_again", map[string]string{"name": s.name, "amount": from.money(s.amount), "until": last.String()}); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `UPDATE accounts.standing SET try_on = $2 WHERE id = $1`, s.id, c.BusinessDate.Add(1))
		return err
	}
	if state == coreapi.RunFailed {
		if err := from.tells(ctx, tx, "accounts.standing_failed", map[string]string{"name": s.name, "amount": from.money(s.amount)}); err != nil {
			return err
		}
	}
	status, next := coreapi.StandingActive, calculation.After(s.first, (s.turn+1)*s.every, s.unit)
	if s.every == 0 || s.until != nil && s.until.Before(next) {
		status, next = coreapi.StandingDone, s.due
	}
	_, err = tx.Exec(ctx, `UPDATE accounts.standing SET status = $2, turn = turn + 1, due_on = $3, try_on = $3 WHERE id = $1`, s.id, status, next)
	return err
}

// Standings gives standing instructions, the newest first.
func Standings(ctx context.Context, q database.Querier, p coreapi.ListStandingInstructionsParams) (out coreapi.StandingList, err error) {
	out.Items = []coreapi.Standing{}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	offices := reach.List(ctx)
	if p.Below != nil {
		chosen, err := organisation.OfficesBelow(ctx, q, *p.Below)
		if err != nil {
			return out, err
		}
		offices = reach.Both(offices, chosen)
	}
	parts, args := []string{"true"}, []any{}
	and := func(sql string, v any) {
		args = append(args, v)
		parts = append(parts, strings.ReplaceAll(sql, "?", "$"+strconv.Itoa(len(args))))
	}
	if offices != nil {
		and(`a.office_id = ANY(?)`, offices)
	}
	if p.Status != nil {
		and(`s.status = ?`, *p.Status)
	}
	if p.Client != nil {
		and(`a.client_id = ?`, *p.Client)
	}
	if p.Search != nil && strings.TrimSpace(*p.Search) != "" {
		accounts, who, err := Search(ctx, q, *p.Search, coreapi.NumberSavings)
		if err != nil {
			return out, err
		}
		args = append(args, accounts, who)
		parts = append(parts, fmt.Sprintf(`(a.id = ANY($%[1]d) OR s.to_id = ANY($%[1]d) OR a.client_id = ANY($%[2]d) OR s.to_id IN (SELECT id FROM accounts.account WHERE client_id = ANY($%[2]d)))`, len(args)-1, len(args)))
	}
	if after != nil {
		and(`s.id < ?`, *after)
	}
	limit := listing.Limit(p.Limit)
	list, err := standings(ctx, q, `JOIN accounts.account a ON a.id = s.account_id WHERE `+strings.Join(parts, ` AND `)+` ORDER BY s.id DESC LIMIT `+strconv.Itoa(limit+1), args...)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].id}.Text()
	}
	out.Items, err = showStandings(ctx, q, list, 1)
	return out, err
}

// showStandings adds the names, and the last times of each.
func showStandings(ctx context.Context, q database.Querier, list []standing, times int) ([]coreapi.Standing, error) {
	var who, ids, offices []uuid.UUID
	for _, s := range list {
		ids, who = append(ids, s.id), append(who, s.from, s.to)
	}
	names, err := numbersOf(ctx, q, who)
	if err != nil {
		return nil, err
	}
	from, err := read(ctx, q, `WHERE a.id = ANY($1)`, who)
	if err != nil {
		return nil, err
	}
	known, places := map[uuid.UUID]account{}, map[string]int32{}
	for _, a := range from {
		known[a.id], offices = a, append(offices, a.office)
		if _, there := places[a.currency]; !there {
			c, err := organisation.Currency(ctx, q, a.currency)
			if err != nil {
				return nil, err
			}
			places[a.currency] = int32(c.Decimals())
		}
	}
	where, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	runs := map[uuid.UUID][]coreapi.StandingRun{}
	rows, err := q.Query(ctx, `SELECT s.id, r.due_on, r.status, r.tries, r.last_on, r.why, r.entry_id FROM unnest($1::uuid[]) AS s (id)
		CROSS JOIN LATERAL (SELECT * FROM accounts.standing_run r WHERE r.standing_id = s.id ORDER BY r.due_on DESC LIMIT $2) r ORDER BY r.due_on DESC`, ids, times)
	if err != nil {
		return nil, err
	}
	var id uuid.UUID
	var r coreapi.StandingRun
	if _, err := pgx.ForEachRow(rows, []any{&id, &r.DueOn, &r.Status, &r.Tries, &r.LastOn, &r.Why, &r.EntryId}, func() error {
		runs[id] = append(runs[id], r)
		return nil
	}); err != nil {
		return nil, err
	}
	out := make([]coreapi.Standing, len(list))
	for n, s := range list {
		a := known[s.from]
		out[n] = coreapi.Standing{Id: s.id, Name: s.name, From: names[s.from], To: names[s.to], Office: coreapi.Named{Id: a.office, Name: where[a.office]}, Currency: a.currency, Amount: s.amount.StringFixed(places[a.currency]),
			Every: s.every, Unit: coreapi.AccountUnit(s.unit), FirstOn: s.first, UntilOn: s.until, Tries: s.tries, Status: s.status, Reason: s.reason, Runs: runs[s.id]}
		if out[n].Runs == nil {
			out[n].Runs = []coreapi.StandingRun{}
		}
		if s.status == coreapi.StandingActive {
			out[n].NextOn = &s.try
		}
	}
	return out, nil
}
