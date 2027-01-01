package access

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
)

var (
	errHours  = problem(http.StatusForbidden, "outside_hours", "your role counts only in the working hours")
	errGiving = problem(http.StatusForbidden, "right_not_yours", "nobody can give a right that they do not have")
)

// level as bits, so that the rights of several roles add up.
type level uint8

const (
	sees level = 1 << iota
	makes
	checks
)

func levelOf(l coreapi.RightLevel) level {
	switch l {
	case coreapi.RightLevelSee:
		return sees
	case coreapi.RightLevelMake:
		return sees | makes
	case coreapi.RightLevelCheck:
		return sees | checks
	case coreapi.RightLevelBoth:
		return sees | makes | checks
	}
	return 0
}

func (l level) name() coreapi.RightLevel {
	switch {
	case l&makes != 0 && l&checks != 0:
		return coreapi.RightLevelBoth
	case l&makes != 0:
		return coreapi.RightLevelMake
	case l&checks != 0:
		return coreapi.RightLevelCheck
	}
	return coreapi.RightLevelSee
}

// held is one right of a user, from a role or from emergency access.
type held struct {
	Office                                        uuid.UUID
	Role                                          *uuid.UUID
	Offices                                       coreapi.RoleOffices
	WorkingHours, KnownNetwork, Exports, NeedsApp bool
	Action                                        action.Name
	Level                                         coreapi.RightLevel
	Largest                                       *decimal.Decimal
}

// rightsOf reads what a user holds on a day; actions may name the ones to
// look for.
func rightsOf(ctx context.Context, q database.Querier, today day.Date, user uuid.UUID, actions []action.Name) ([]held, error) {
	rows, err := q.Query(ctx, `
		SELECT office_id, role_id, offices, working_hours, known_network, exports, needs_app, action, level, largest::text
		FROM access.held WHERE user_id = $1 AND $2::date BETWEEN starts_on AND coalesce(ends_on, 'infinity')
			AND ($3::text[] IS NULL OR action = ANY($3))`, user, today, actions)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (h held, err error) {
		var largest *string
		if err := r.Scan(&h.Office, &h.Role, &h.Offices, &h.WorkingHours, &h.KnownNetwork, &h.Exports, &h.NeedsApp, &h.Action, &h.Level, &largest); err != nil {
			return h, err
		}
		h.Largest, err = amount(largest)
		return h, err
	})
}

func amount(text *string) (*decimal.Decimal, error) {
	if text == nil {
		return nil, nil
	}
	d, err := decimal.NewFromString(*text)
	return &d, err
}

// givers says for each action which rows of the matrix allow it: a change
// only its own, a view also every action that cannot be used without it.
func givers(c *action.Catalogue) map[action.Name][]action.Name {
	list := map[action.Name][]action.Name{}
	for _, d := range c.Rows() {
		list[d.Name] = append(list[d.Name], d.Name)
		for _, v := range c.Views(d) {
			list[v] = append(list[v], d.Name)
		}
	}
	return list
}

// ReachWith finds for which offices somebody has a right now, when only some
// roles count. Emergency access has no role and always counts.
func (m *Module) ReachWith(ctx context.Context, i *program.Institution, name action.Name, roles []uuid.UUID) (reach.Reach, error) {
	me, err := Asks(ctx)
	if err != nil {
		return reach.Reach{}, err
	}
	d, _ := m.catalogue.Find(name)
	return m.reachOf(ctx, i, me, d, roles)
}

// RolesOf gives the roles that give the one who asks a right today. The empty
// key stands for emergency access.
func (m *Module) RolesOf(ctx context.Context, i *program.Institution, name action.Name) ([]uuid.UUID, error) {
	me, err := Asks(ctx)
	if err != nil {
		return nil, err
	}
	list, err := rightsOf(ctx, i.Pool, me.rules.today(), me.ID, m.givers[name])
	roles := []uuid.UUID{}
	for _, h := range list {
		if h.Role == nil {
			roles = append(roles, uuid.Nil)
		} else {
			roles = append(roles, *h.Role)
		}
	}
	return roles, err
}

// OwnRoles gives the roles that the one who asks has today.
func (m *Module) OwnRoles(ctx context.Context, i *program.Institution) ([]uuid.UUID, error) {
	me, err := Asks(ctx)
	if err != nil {
		return nil, err
	}
	list, err := rightsOf(ctx, i.Pool, me.rules.today(), me.ID, nil)
	roles := []uuid.UUID{}
	for _, h := range list {
		if h.Role != nil && !slices.Contains(roles, *h.Role) {
			roles = append(roles, *h.Role)
		}
	}
	return roles, err
}

// RolesWith gives the active roles that hold a right.
func (m *Module) RolesWith(ctx context.Context, q database.Querier, name action.Name) ([]coreapi.Named, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT r.id, r.name FROM access.role r JOIN access.role_right x ON x.role_id = r.id
		WHERE r.status = 'active' AND x.action = ANY($1) ORDER BY r.name`, m.givers[name])
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[coreapi.Named])
	if list == nil {
		list = []coreapi.Named{}
	}
	return list, err
}

// reachOf finds for which offices somebody may do this now. With roles, only
// the rights of these count.
func (m *Module) reachOf(ctx context.Context, i *program.Institution, me Me, d action.Definition, roles []uuid.UUID) (reach.Reach, error) {
	var out reach.Reach
	list, err := rightsOf(ctx, i.Pool, me.rules.today(), me.ID, m.givers[d.Name])
	if err != nil {
		return out, err
	}
	answer := error(errNotAllowed)
	allowed := false
	var open *bool
	for _, h := range list {
		if len(roles) > 0 && h.Role != nil && !slices.Contains(roles, *h.Role) {
			continue
		}
		if d.Kind != action.View && levelOf(h.Level)&makes == 0 {
			continue
		}
		if h.KnownNetwork && !me.later && !me.rules.known(me.visitor.Origin) {
			answer = errNetwork
			continue
		}
		if h.WorkingHours && !me.later {
			if open == nil {
				yes, err := workingNow(ctx, i.Pool, me)
				if err != nil {
					return out, err
				}
				open = &yes
			}
			if !*open {
				answer = errHours
				continue
			}
		}
		allowed = true
		out.Exports = out.Exports || h.Exports
		if err := widen(ctx, i.Pool, &out, h.Offices, h.Office); err != nil {
			return out, err
		}
	}
	if !allowed {
		return out, answer
	}
	return out, nil
}

func widen(ctx context.Context, q database.Querier, r *reach.Reach, scope coreapi.RoleOffices, office uuid.UUID) error {
	switch {
	case scope == coreapi.RoleOfficesAll:
		r.Everywhere = true
	case r.Everywhere || scope == coreapi.RoleOfficesOwn && slices.Contains(r.Offices, office):
	case scope == coreapi.RoleOfficesOwn:
		r.Offices = append(r.Offices, office)
	default:
		below, err := organisation.OfficesBelow(ctx, q, office)
		if err != nil {
			return err
		}
		r.Offices = append(r.Offices, below...)
	}
	return nil
}

// workingNow asks the clock and the calendar of the office of the user.
func workingNow(ctx context.Context, q database.Querier, me Me) (bool, error) {
	if clock := time.Now().In(me.rules.zone).Format("15:04"); clock < me.rules.WorkFrom || clock >= me.rules.WorkUntil {
		return false, nil
	}
	today := me.rules.today()
	c, err := organisation.ReadCalendar(ctx, q, me.Office, today)
	return err == nil && c.Open(today), err
}

// power is what somebody can give to others: the own rights and no more.
type power struct {
	all     bool // the server itself
	rights  []heldWhere
	exports bool
}

type heldWhere struct {
	held
	where reach.Reach
}

func powerOf(ctx context.Context, q database.Querier, today day.Date, actor change.Actor) (power, error) {
	if actor.Kind == change.System {
		return power{all: true}, nil
	}
	list, err := rightsOf(ctx, q, today, actor.ID, nil)
	if err != nil {
		return power{}, err
	}
	var p power
	known := map[string]reach.Reach{}
	for _, h := range list {
		if h.Role == nil {
			continue // emergency access is not handed on
		}
		key := string(h.Offices) + h.Office.String()
		where, ok := known[key]
		if !ok {
			if err := widen(ctx, q, &where, h.Offices, h.Office); err != nil {
				return p, err
			}
			known[key] = where
		}
		p.rights = append(p.rights, heldWhere{h, where})
		p.exports = p.exports || h.Exports
	}
	return p, nil
}

// mayGive says whether somebody can give a right to others. Administrators do
// not see secret records, but the compliance office gets its first people from
// them. So who shapes the roles everywhere can give these rights, never to
// oneself.
func (m *Module) mayGive(p power, name action.Name, l coreapi.RightLevel, largest *decimal.Decimal, scope coreapi.RoleOffices, office uuid.UUID) bool {
	return p.covers(name, l, largest, scope, office) ||
		m.catalogue.IsSecret(name) && p.covers("access.matrix.save", coreapi.RightLevelMake, nil, coreapi.RoleOfficesAll, uuid.Nil)
}

// covers says whether somebody has a right in every office where the other
// one would get it.
func (p power) covers(name action.Name, l coreapi.RightLevel, largest *decimal.Decimal, scope coreapi.RoleOffices, office uuid.UUID) bool {
	if p.all {
		return true
	}
	var has level
	for _, h := range p.rights {
		if h.Action != name || h.Largest != nil && (largest == nil || largest.GreaterThan(*h.Largest)) {
			continue
		}
		switch scope {
		case coreapi.RoleOfficesAll:
			if !h.where.Everywhere {
				continue
			}
		case coreapi.RoleOfficesBelow:
			// Whoever has an office with those below it also has everything
			// below an office in there.
			if !h.where.Everywhere && (h.Offices != coreapi.RoleOfficesBelow || !h.where.Covers(office)) {
				continue
			}
		default:
			if !h.where.Covers(office) {
				continue
			}
		}
		has |= levelOf(h.Level)
	}
	return levelOf(l)&^has == 0
}

// holdRights keeps every other change of roles waiting until this one is
// saved, so that two at once do not take away the last administrators.
func holdRights(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7310021)`)
	return err
}

// administrators are those who can sign in and have no last day.
func administrators(ctx context.Context, q database.Querier, today day.Date) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `
		SELECT DISTINCT u.id`+userFrom+`JOIN access.administrator a ON a.user_id = u.id
		WHERE u.status = 'active' AND p.password IS NOT NULL AND $1::date >= greatest(u.starts_on, a.starts_on) AND u.ends_on IS NULL AND a.ends_on IS NULL`, today)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// fewest: with one administrator alone, a forgotten password would lock the
// institution out.
const fewestAdministrators = 2

var errLast = problem(http.StatusConflict, "last_administrators", "two administrators must stay; add another one first")

// keepAdministrators runs a change that may take rights away, and refuses it
// when fewer than two administrators would stay.
func keepAdministrators(ctx context.Context, tx pgx.Tx, today day.Date, work func() error) error {
	if err := holdRights(ctx, tx); err != nil {
		return err
	}
	before, err := administrators(ctx, tx, today)
	if err != nil {
		return err
	}
	if err := work(); err != nil {
		return err
	}
	after, err := administrators(ctx, tx, today)
	if err == nil && len(after) < len(before) && len(after) < fewestAdministrators {
		err = errLast
	}
	return err
}

// allRights gives the best level for each action, for the pages. The limits
// of hours and network show only when somebody uses the right.
func (m *Module) allRights(ctx context.Context, q database.Querier, me Me) (rights map[string]coreapi.RightLevel, exports bool, err error) {
	list, err := rightsOf(ctx, q, me.rules.today(), me.ID, nil)
	if err != nil {
		return nil, false, err
	}
	sum := map[action.Name]level{}
	for _, h := range list {
		d, known := m.catalogue.Find(h.Action)
		if !known {
			continue
		}
		sum[h.Action] |= levelOf(h.Level)
		exports = exports || h.Exports
		for _, v := range m.catalogue.Views(d) {
			sum[v] |= sees
		}
	}
	rights = map[string]coreapi.RightLevel{}
	for name, l := range sum {
		rights[string(name)] = l.name()
	}
	return rights, exports, nil
}

// Secret gives the records of which the one who asks must not hear.
func (m *Module) Secret(ctx context.Context, q database.Querier) ([]string, error) {
	me, err := Asks(ctx)
	if err != nil {
		return nil, err
	}
	rights, _, err := m.allRights(ctx, q, me)
	return m.catalogue.Secret(func(view action.Name) bool { return rights[string(view)] != "" }), err
}

// roleNames gives the names of the roles that count on a day.
func roleNames(ctx context.Context, q database.Querier, today day.Date, users []uuid.UUID) (map[uuid.UUID][]string, error) {
	rows, err := q.Query(ctx, `
		SELECT a.user_id, array_agg(DISTINCT r.name ORDER BY r.name) FROM access.user_role a JOIN access.role r ON r.id = a.role_id
		WHERE a.user_id = ANY($1) AND r.status = 'active' AND $2::date BETWEEN a.starts_on AND coalesce(a.ends_on, 'infinity') GROUP BY a.user_id`, users, today)
	if err != nil {
		return nil, err
	}
	names := map[uuid.UUID][]string{}
	var id uuid.UUID
	var list []string
	_, err = pgx.ForEachRow(rows, []any{&id, &list}, func() error { names[id] = slices.Clone(list); return nil })
	return names, err
}
