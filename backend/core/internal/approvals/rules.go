package approvals

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

type rule struct {
	who        []coreapi.ApprovalWho
	thenHigher bool
}

// effective finds who checks. The rule of the nearest office counts, and of
// its amounts the highest one that is reached. Without a rule it is one person
// with the right to check, or as many as the action itself needs.
func (m *Module) effective(ctx context.Context, q database.Querier, name action.Name, office *uuid.UUID, amount decimal.Decimal) (rule, error) {
	r := rule{[]coreapi.ApprovalWho{{Kind: coreapi.ApprovalWhoKindRight}}, true}
	if d, _ := m.catalogue.Find(name); d.People > 1 {
		r.who = slices.Repeat(r.who, d.People)
	}
	places := []uuid.UUID{}
	if office != nil {
		above, err := organisation.OfficesAbove(ctx, q, *office)
		if err != nil {
			return r, err
		}
		places = append([]uuid.UUID{*office}, above...)
	}
	var steps []coreapi.ApprovalStep
	err := q.QueryRow(ctx, `
		SELECT steps, then_higher FROM approvals.rule
		WHERE action = $1 AND status = 'active' AND starts_at <= clock_timestamp() AND (office_id IS NULL OR office_id = ANY($2))
		ORDER BY array_position($2::uuid[], office_id) NULLS LAST, starts_at DESC, id DESC LIMIT 1`, name, places).Scan(&steps, &r.thenHigher)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	for _, s := range steps {
		from, err := decimal.NewFromString(s.FromAmount)
		if err != nil {
			return r, err
		}
		if amount.GreaterThanOrEqual(from) {
			r.who = s.Who
		}
	}
	return r, nil
}

func (m *Module) rules(ctx context.Context, q database.Querier, where string, args ...any) ([]coreapi.ApprovalRule, error) {
	rows, err := q.Query(ctx, `
		SELECT id, version, action, office_id, starts_at, steps, then_higher, reason, status, status = 'active' AND starts_at <= clock_timestamp() AND NOT EXISTS (
			SELECT FROM approvals.rule n WHERE n.action = r.action AND n.office_id IS NOT DISTINCT FROM r.office_id AND n.status = 'active'
				AND n.starts_at <= clock_timestamp() AND (n.starts_at, n.id) > (r.starts_at, r.id))
		FROM approvals.rule r WHERE `+where+` ORDER BY action, starts_at DESC, id DESC`, args...)
	if err != nil {
		return nil, err
	}
	var offices, users []uuid.UUID
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (r coreapi.ApprovalRule, err error) {
		var office *uuid.UUID
		err = row.Scan(&r.Id, &r.Version, &r.Action, &office, &r.StartsAt, &r.Steps, &r.ThenHigher, &r.Reason, &r.Status, &r.Counts)
		if office != nil {
			r.Office = &coreapi.Named{Id: *office}
			offices = append(offices, *office)
		}
		for _, s := range r.Steps {
			for _, w := range s.Who {
				if w.Kind == coreapi.ApprovalWhoKindUser {
					users = append(users, *w.Id)
				}
			}
		}
		return r, err
	})
	if err != nil {
		return nil, err
	}
	places, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	for n := range list {
		if o := list[n].Office; o != nil {
			o.Name = places[o.Id]
		}
		for x := range list[n].Steps {
			if err := nameThem(ctx, q, list[n].Steps[x].Who); err != nil {
				return nil, err
			}
		}
	}
	return list, nil
}

// nameThem writes the names of roles and people, for the screen.
func nameThem(ctx context.Context, q database.Querier, who []coreapi.ApprovalWho) error {
	for n, w := range who {
		if w.Id == nil {
			continue
		}
		var name string
		var err error
		if w.Kind == coreapi.ApprovalWhoKindRole {
			name, err = access.RoleName(ctx, q, *w.Id)
		} else {
			var names map[uuid.UUID]string
			names, err = access.Names(ctx, q, []uuid.UUID{*w.Id})
			name = names[*w.Id]
		}
		if err != nil {
			return err
		}
		who[n].Name = &name
	}
	return nil
}

func (m *Module) Rules(ctx context.Context, i *program.Institution) (coreapi.ApprovalRules, error) {
	out := coreapi.ApprovalRules{Actions: []coreapi.ApprovalCheck{}}
	count, err := m.access.CountCheckers(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	for _, d := range m.catalogue.Rows() {
		if d.Kind == action.View {
			continue
		}
		how := coreapi.Before
		if d.Check != action.Before {
			how = coreapi.ApprovalCheckCheck(d.Check)
		}
		out.Actions = append(out.Actions, coreapi.ApprovalCheck{Action: string(d.Name), Text: d.Text, Group: access.Group(d.Name), Money: d.Kind == action.Money, Check: how, Checkers: count[d.Name]})
	}
	out.Rules, err = m.rules(ctx, i.Pool, `$1::uuid[] IS NULL OR office_id IS NULL OR office_id = ANY($1)`, reach.List(ctx))
	return out, err
}

// SaveRule changes who checks. It is a change like any other, so a second
// person looks at it before it counts, and it never takes the checker away.
func (m *Module) SaveRule(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.ApprovalRuleInput) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	d, known := m.catalogue.Find(action.Name(in.Action))
	if !known || d.Kind != action.Change && d.Kind != action.Money || d.Check != action.Before {
		return 0, httpapi.Wrong("action", "rule_not_here", "this has no rule: a stop is checked afterwards, and some work has its own second person")
	}
	before := decimal.NewFromInt(-1)
	for n := range in.Steps {
		s := &in.Steps[n]
		at := "steps." + strconv.Itoa(n) + "."
		from, err := decimal.NewFromString(s.FromAmount)
		if err != nil {
			return 0, httpapi.Wrong(at+"from_amount", "field_wrong", "this is not an amount")
		}
		switch {
		case n == 0 && !from.IsZero():
			return 0, httpapi.Wrong(at+"from_amount", "first_from_zero", "the first line starts at 0, so nothing is left without a checker")
		case !from.GreaterThan(before):
			return 0, httpapi.Wrong(at+"from_amount", "amounts_order", "each line starts at a higher amount than the one before")
		case n > 0 && d.Kind != action.Money:
			return 0, httpapi.Wrong(at+"from_amount", "no_amount", "only what moves money has amounts")
		}
		if len(s.Who) < d.People {
			return 0, httpapi.Wrong(at+"who", "people_missing", "this needs at least "+strconv.Itoa(d.People)+" persons")
		}
		before = from
		for x := range s.Who {
			w := &s.Who[x]
			w.Name = nil
			field := at + "who." + strconv.Itoa(x) + ".id"
			switch w.Kind {
			case coreapi.ApprovalWhoKindRole, coreapi.ApprovalWhoKindUser:
				if w.Id == nil {
					return 0, httpapi.Wrong(field, "field_missing", "this field is empty")
				}
				if w.Kind == coreapi.ApprovalWhoKindUser {
					if _, works, err := access.Works(ctx, tx, *w.Id); err != nil {
						return 0, err
					} else if !works {
						return 0, httpapi.Wrong(field, "user_not_active", "this user cannot sign in")
					}
				} else if name, err := access.RoleName(ctx, tx, *w.Id); err != nil {
					return 0, err
				} else if name == "" {
					return 0, httpapi.Wrong(field, "role_unknown", "this role does not exist")
				}
				if slices.ContainsFunc(s.Who[:x], func(o coreapi.ApprovalWho) bool {
					return w.Kind == coreapi.ApprovalWhoKindUser && o.Id != nil && *o.Id == *w.Id
				}) {
					return 0, httpapi.Wrong(field, "user_twice", "the same person cannot check twice")
				}
			default:
				w.Id = nil
			}
		}
	}
	office := uuid.Nil
	if in.OfficeId != nil {
		office = *in.OfficeId
		if err := organisation.OpenOffice(ctx, tx, "office_id", office); err != nil {
			return 0, err
		}
	}
	steps, err := json.Marshal(in.Steps)
	if err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: "approvals.rule", ID: id, Office: office}, in.Version, map[string]error{"rule_pkey": record.Changed},
		func() (*coreapi.ApprovalRule, error) {
			list, err := m.rules(ctx, tx, `id = $1`, id)
			if err != nil || len(list) == 0 {
				return nil, err
			}
			return &list[0], nil
		}, func() error {
			// A date that passed while the change waited means: from now on.
			return record.Write(ctx, tx, in.Version, `
				INSERT INTO approvals.rule (id, action, office_id, starts_at, steps, then_higher, reason, status, change_id, version)
				VALUES ($1, $2, $3, greatest(coalesce($4, clock_timestamp()), clock_timestamp()), $5, $6, $7, $8, $9, $10 + 1)`, `
				UPDATE approvals.rule SET action = $2, office_id = $3, starts_at = coalesce($4, starts_at), steps = $5, then_higher = $6, reason = $7, status = $8,
					change_id = $9, version = version + 1 WHERE id = $1 AND version = $10`,
				id, in.Action, in.OfficeId, in.StartsAt, string(steps), in.ThenHigher, in.Reason, in.Status, c.ID)
		})
}

// startTimes count until somebody changes them.
var startTimes = coreapi.ApprovalTimes{RemindMinutes: 60, HigherMinutes: 120, EndDays: 3, StopMinutes: 60}

func readTimes(ctx context.Context, q database.Querier) (coreapi.ApprovalTimes, int, error) {
	t, version := startTimes, 0
	err := q.QueryRow(ctx, `SELECT times, version FROM approvals.setting`).Scan(&t, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return t, version, err
}

func Times(ctx context.Context, q database.Querier) (coreapi.ApprovalTimesSaved, error) {
	t, version, err := readTimes(ctx, q)
	return coreapi.ApprovalTimesSaved{Times: t, Version: version}, err
}

func SaveTimes(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.ApprovalTimesInput) (int, error) {
	if in.Times.HigherMinutes <= in.Times.RemindMinutes {
		return 0, httpapi.Wrong("times.higher_minutes", "times_order", "this comes after the reminder")
	}
	return record.Save(ctx, tx, c, audit.Line{Record: "approvals.setting"}, in.Version, map[string]error{"setting_pkey": record.Changed},
		func() (*coreapi.ApprovalTimes, error) {
			t, version, err := readTimes(ctx, tx)
			if version == 0 {
				return nil, err
			}
			return &t, err
		}, func() error {
			return record.Write(ctx, tx, in.Version, `INSERT INTO approvals.setting (times, change_id, version) VALUES ($1, $2, $3 + 1)`,
				`UPDATE approvals.setting SET times = $1, change_id = $2, version = version + 1 WHERE version = $3`, in.Times, c.ID)
		})
}

func standIns(ctx context.Context, q database.Querier, where string, limit int, args ...any) ([]coreapi.StandIn, error) {
	today, _, err := access.Clock(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `
		SELECT id, version, away_id, user_id, starts_on, ends_on, reason, status, status = 'active' AND $1::date BETWEEN starts_on AND ends_on
		FROM approvals.stand_in WHERE `+where+` ORDER BY id DESC LIMIT $2`, append([]any{today, limit}, args...)...)
	if err != nil {
		return nil, err
	}
	var people []uuid.UUID
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (s coreapi.StandIn, err error) {
		err = r.Scan(&s.Id, &s.Version, &s.Away.Id, &s.User.Id, &s.StartsOn, &s.EndsOn, &s.Reason, &s.Status, &s.Counts)
		people = append(people, s.Away.Id, s.User.Id)
		return s, err
	})
	if err != nil {
		return nil, err
	}
	names, err := access.Names(ctx, q, people)
	for n := range list {
		list[n].Away.Name, list[n].User.Name = names[list[n].Away.Id], names[list[n].User.Id]
	}
	return list, err
}

func StandIns(ctx context.Context, q database.Querier, p coreapi.ListStandInsParams) (coreapi.StandInList, error) {
	out := coreapi.StandInList{Items: []coreapi.StandIn{}}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	list, err := standIns(ctx, q, `$3::uuid IS NULL OR id < $3`, limit+1, after)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].Id}.Text()
	}
	out.Items = append(out.Items, list...)
	return out, nil
}

func (m *Module) SaveStandIn(ctx context.Context, tx pgx.Tx, i *program.Institution, c change.Record, id uuid.UUID, in coreapi.StandInInput) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	if in.EndsOn.Before(in.StartsOn) {
		return 0, httpapi.Wrong("ends_on", "date_order", "the last day is before the first")
	}
	if in.StartsOn.Add(92).Before(in.EndsOn) {
		return 0, httpapi.Wrong("ends_on", "stand_in_long", "at most three months")
	}
	keys, err := i.Keys(ctx)
	if err != nil {
		return 0, err
	}
	away, err := m.access.Checker(ctx, tx, keys, in.AwayId, nil)
	if err != nil {
		return 0, err
	}
	other, err := m.access.Checker(ctx, tx, keys, in.UserId, nil)
	if err != nil {
		return 0, err
	}
	for field, p := range map[string]access.Checker{"away_id": away, "user_id": other} {
		if _, works, err := access.Works(ctx, tx, p.ID); err != nil {
			return 0, err
		} else if !works && in.Status == coreapi.StandInInputStatusActive {
			return 0, httpapi.Wrong(field, "user_not_active", "this user cannot sign in")
		}
	}
	if away.Same(other) {
		return 0, httpapi.Wrong("user_id", "same_person", "choose another person")
	}
	if len(away.Actions()) == 0 && in.Version == 0 {
		return 0, problem(http.StatusConflict, "checks_nothing", "the person who is away has nothing to check")
	}
	if c.Actor.ID == in.UserId {
		return 0, problem(http.StatusConflict, "own_access", "somebody else must do this for you")
	}
	return record.Save(ctx, tx, c, audit.Line{Record: "approvals.stand_in", ID: id, Office: away.Office}, in.Version, map[string]error{"stand_in_pkey": record.Changed},
		func() (*coreapi.StandIn, error) {
			list, err := standIns(ctx, tx, `id = $3`, 1, id)
			if err != nil || len(list) == 0 {
				return nil, err
			}
			return &list[0], nil
		}, func() error {
			return record.Write(ctx, tx, in.Version, `
				INSERT INTO approvals.stand_in (id, away_id, user_id, starts_on, ends_on, reason, status, change_id, version) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9 + 1)`, `
				UPDATE approvals.stand_in SET away_id = $2, user_id = $3, starts_on = $4, ends_on = $5, reason = $6, status = $7, change_id = $8, version = version + 1
				WHERE id = $1 AND version = $9`, id, in.AwayId, in.UserId, in.StartsOn, in.EndsOn, in.Reason, in.Status, c.ID)
		})
}

// CountRules counts the own rules that are in use.
func CountRules(ctx context.Context, q database.Querier) (n int, err error) {
	err = q.QueryRow(ctx, `SELECT count(*) FROM approvals.rule WHERE status = 'active'`).Scan(&n)
	return n, err
}
