package access

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
)

// Checker is somebody with the rights to check what others made.
type Checker struct {
	ID       uuid.UUID
	Name     string
	Office   uuid.UUID
	Roles    []uuid.UUID
	employee uuid.UUID
	phone    string
	knows    []uuid.UUID // who knows a key of this system
	grants   map[action.Name][]Grant
}

// Grant is where somebody may check an action, and up to which amount.
type Grant struct {
	Where   reach.Reach
	Largest *decimal.Decimal
}

func upTo(largest *decimal.Decimal, amount decimal.Decimal) bool {
	return largest == nil || amount.LessThanOrEqual(*largest)
}

// Same says whether two users are one person: the same member of staff, or
// the same registered phone. Whoever knows a key of another system could ask
// in its name, so for its requests that person is the same too.
func (c Checker) Same(o Checker) bool {
	return slices.Contains(o.knows, c.ID) || slices.Contains(c.knows, o.ID) || c.ID == o.ID || c.employee != uuid.Nil && c.employee == o.employee || c.phone != "" && c.phone == o.phone
}

// Is says whether this is a certain member of staff.
func (c Checker) Is(employee uuid.UUID) bool { return employee != uuid.Nil && c.employee == employee }

// Actions are those that this person may check somewhere.
func (c Checker) Actions() map[action.Name][]Grant { return c.grants }

// Covers says whether the right to check counts for all of these offices and
// for this amount.
func (c Checker) Covers(name action.Name, offices []uuid.UUID, whole bool, amount decimal.Decimal) bool {
	var where reach.Reach
	for _, g := range c.grants[name] {
		if upTo(g.Largest, amount) {
			where.Everywhere = where.Everywhere || g.Where.Everywhere
			where.Offices = slices.Concat(where.Offices, g.Where.Offices)
		}
	}
	return where.Everywhere || !whole && len(offices) > 0 && !slices.ContainsFunc(offices, func(o uuid.UUID) bool { return !where.Covers(o) })
}

// Checker reads the rights of a user to check. With now, the limits of hours
// and network count for the person who asks at this moment. Somebody who
// cannot work today has no rights.
func (m *Module) Checker(ctx context.Context, q database.Querier, keys *personal.Keys, user uuid.UUID, now *Me) (Checker, error) {
	c := Checker{ID: user, grants: map[action.Name][]Grant{}}
	r, err := readRules(ctx, q)
	if err != nil {
		return c, err
	}
	a, known, err := one(ctx, q, r.today(), `u.id = $2`, user)
	if err != nil || !known {
		return c, err
	}
	c.Name, c.Office = a.name(), a.Office
	if a.system() {
		c.knows, err = whoKnows(ctx, q, a)
		return c, err // it never checks
	}
	phone, err := keys.Open(ctx, phonePlace, a.ID.String(), a.Phone)
	if err != nil {
		return c, err
	}
	c.phone = phone.Reveal()
	var employee *uuid.UUID
	if err := q.QueryRow(ctx, `SELECT employee_id FROM access.user_account WHERE id = $1`, user).Scan(&employee); err != nil {
		return c, err
	}
	if employee != nil {
		c.employee = *employee
	}
	if !a.Works {
		return c, nil
	}
	list, err := rightsOf(ctx, q, r.today(), user, nil)
	if err != nil {
		return c, err
	}
	var open *bool
	where := map[string]reach.Reach{}
	for _, h := range list {
		if h.Role != nil && !slices.Contains(c.Roles, *h.Role) {
			c.Roles = append(c.Roles, *h.Role)
		}
		if levelOf(h.Level)&checks == 0 {
			continue
		}
		if now != nil && h.KnownNetwork && !now.rules.known(now.visitor.Origin) {
			continue
		}
		if now != nil && h.WorkingHours {
			if open == nil {
				yes, err := workingNow(ctx, q, *now)
				if err != nil {
					return c, err
				}
				open = &yes
			}
			if !*open {
				continue
			}
		}
		key := string(h.Offices) + h.Office.String()
		place, done := where[key]
		if !done {
			if err := widen(ctx, q, &place, h.Offices, h.Office); err != nil {
				return c, err
			}
			where[key] = place
		}
		c.grants[h.Action] = append(c.grants[h.Action], Grant{Where: place, Largest: h.Largest})
	}
	return c, nil
}

// WhoChecks gives the users who may check an action for all of these offices
// and this amount, but not the one who made it.
func (m *Module) WhoChecks(ctx context.Context, q database.Querier, name action.Name, offices []uuid.UUID, whole bool, amount decimal.Decimal, but uuid.UUID) ([]uuid.UUID, error) {
	return who(ctx, q, coreapi.RightLevelCheck, name, offices, whole, amount, but)
}

// WhoMakes gives the users who may ask for an action at an office.
func WhoMakes(ctx context.Context, q database.Querier, name action.Name, office uuid.UUID) ([]uuid.UUID, error) {
	return who(ctx, q, coreapi.RightLevelMake, name, []uuid.UUID{office}, false, decimal.Zero, uuid.Nil)
}

func who(ctx context.Context, q database.Querier, level coreapi.RightLevel, name action.Name, offices []uuid.UUID, whole bool, amount decimal.Decimal, but uuid.UUID) ([]uuid.UUID, error) {
	r, err := readRules(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `
		SELECT DISTINCT h.user_id, h.offices, h.office_id FROM access.held h
		JOIN access.user_account u ON u.id = h.user_id JOIN access.proof p ON p.user_id = u.id
		WHERE h.action = $1 AND h.level IN ($5, 'both') AND $2::date BETWEEN h.starts_on AND coalesce(h.ends_on, 'infinity')
			AND u.kind = 'person' AND u.status = 'active' AND $2::date BETWEEN u.starts_on AND coalesce(u.ends_on, 'infinity') AND p.password IS NOT NULL AND u.id <> $3
			AND (h.largest IS NULL OR h.largest >= $4::numeric)
		ORDER BY h.user_id`, name, r.today(), but, amount.String(), level)
	if err != nil {
		return nil, err
	}
	type right struct {
		user, office uuid.UUID
		scope        coreapi.RoleOffices
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x right, err error) { return x, r.Scan(&x.user, &x.scope, &x.office) })
	if err != nil {
		return nil, err
	}
	above := make([][]uuid.UUID, len(offices))
	for n, o := range offices {
		if above[n], err = organisation.OfficesAbove(ctx, q, o); err != nil {
			return nil, err
		}
	}
	var found []uuid.UUID
	for _, x := range list {
		fits := x.scope == coreapi.RoleOfficesAll || !whole && len(offices) > 0
		for n := 0; fits && x.scope != coreapi.RoleOfficesAll && n < len(offices); n++ {
			fits = x.office == offices[n] || x.scope == coreapi.RoleOfficesBelow && slices.Contains(above[n], x.office)
		}
		if fits && !slices.Contains(found, x.user) {
			found = append(found, x.user)
		}
	}
	return found, nil
}

// CountCheckers says for each action how many users may check it somewhere.
func (m *Module) CountCheckers(ctx context.Context, q database.Querier) (map[action.Name]int, error) {
	r, err := readRules(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `
		SELECT h.action, count(DISTINCT h.user_id) FROM access.held h JOIN access.user_account u ON u.id = h.user_id
		WHERE h.level IN ('check', 'both') AND u.status = 'active' AND $1::date BETWEEN h.starts_on AND coalesce(h.ends_on, 'infinity') GROUP BY h.action`, r.today())
	if err != nil {
		return nil, err
	}
	out := map[action.Name]int{}
	var name action.Name
	var n int
	_, err = pgx.ForEachRow(rows, []any{&name, &n}, func() error { out[name] = n; return nil })
	return out, err
}

// MayMove checks that a maker may ask for this amount in all these offices.
// It runs after a trial, because only then the amount is known.
func (m *Module) MayMove(ctx context.Context, q database.Querier, user uuid.UUID, name action.Name, offices []uuid.UUID, amount decimal.Decimal) error {
	r, err := readRules(ctx, q)
	if err != nil {
		return err
	}
	list, err := rightsOf(ctx, q, r.today(), user, []action.Name{name})
	if err != nil {
		return err
	}
	var where reach.Reach
	for _, h := range list {
		if levelOf(h.Level)&makes != 0 && upTo(h.Largest, amount) {
			if err := widen(ctx, q, &where, h.Offices, h.Office); err != nil {
				return err
			}
		}
	}
	if where.Everywhere || !slices.ContainsFunc(offices, func(o uuid.UUID) bool { return !where.Covers(o) }) && len(offices) > 0 {
		return nil
	}
	return problem(http.StatusForbidden, "above_your_limit", "this amount is above what your role may ask for")
}

// MakerAgain checks the maker at the moment of the approval: still there, and
// still with the right. Hours and network counted when the request was made.
func (m *Module) MakerAgain(ctx context.Context, i *program.Institution, user uuid.UUID, origin string, d action.Definition, amount decimal.Decimal) (context.Context, change.Actor, error) {
	lost := problem(http.StatusConflict, "maker_lost_right", "the maker no longer has the right for this")
	r, err := readRules(ctx, i.Pool)
	if err != nil {
		return ctx, change.Actor{}, err
	}
	a, known, err := one(ctx, i.Pool, r.today(), `u.id = $2`, user)
	if err != nil {
		return ctx, change.Actor{}, err
	}
	if !known || !a.Works {
		return ctx, change.Actor{}, lost
	}
	if a.system() {
		// Its keys were perhaps stopped because somebody stole one.
		if keys, err := keysOf(ctx, i.Pool, r.today(), a.ID); err != nil || !slices.ContainsFunc(keys, works) {
			return ctx, change.Actor{}, errors.Join(err, lost)
		}
	}
	list, err := rightsOf(ctx, i.Pool, r.today(), user, m.givers[d.Name])
	if err != nil {
		return ctx, change.Actor{}, err
	}
	var where reach.Reach
	has := false
	for _, h := range list {
		if levelOf(h.Level)&makes == 0 || !upTo(h.Largest, amount) {
			continue
		}
		has = true
		if err := widen(ctx, i.Pool, &where, h.Offices, h.Office); err != nil {
			return ctx, change.Actor{}, err
		}
	}
	if !has {
		return ctx, change.Actor{}, lost
	}
	me := Me{account: a, rules: r, visitor: Visitor{Origin: origin}, later: true}
	return context.WithValue(reach.With(ctx, where), meKey{}, me), me.actor(), nil
}

// For lets the system work for a person who does not ask at this moment, such
// as for a report that is sent by time. It says no when the person is gone.
// Hours and network count when the person opens what was made.
func (m *Module) For(ctx context.Context, i *program.Institution, user uuid.UUID) (context.Context, bool, error) {
	r, err := readRules(ctx, i.Pool)
	if err != nil {
		return ctx, false, err
	}
	a, known, err := one(ctx, i.Pool, r.today(), `u.id = $2`, user)
	if err != nil || !known || !a.Works || a.system() {
		return ctx, false, err
	}
	return context.WithValue(ctx, meKey{}, Me{account: a, rules: r, later: true}), true, nil
}

// Those gives the people among these users and with these roles who work on a
// day, in some offices or, without a list, in all.
func Those(ctx context.Context, q database.Querier, today day.Date, users, roles, offices []uuid.UUID) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `
		SELECT u.id FROM access.user_account u
		WHERE u.id IN (SELECT unnest($2::uuid[]) UNION SELECT user_id FROM access.user_role WHERE role_id = ANY($3) AND $1::date BETWEEN starts_on AND coalesce(ends_on, 'infinity'))
			AND u.kind = 'person' AND u.status = 'active' AND $1::date BETWEEN u.starts_on AND coalesce(u.ends_on, 'infinity')
			AND ($4::uuid[] IS NULL OR u.office_id = ANY($4))
		ORDER BY u.id`, today, users, roles, offices)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// Near gives users with their names, those of the first offices first.
func Near(ctx context.Context, q database.Querier, users, offices []uuid.UUID, limit int) ([]coreapi.Named, error) {
	rows, err := q.Query(ctx, `
		SELECT id, first_name || ' ' || last_name FROM access.user_account WHERE id = ANY($1)
		ORDER BY array_position($2::uuid[], office_id), first_name, last_name, id LIMIT $3`, users, offices, limit)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (n coreapi.Named, err error) { return n, r.Scan(&n.Id, &n.Name) })
	if list == nil {
		list = []coreapi.Named{}
	}
	return list, err
}

// Employee gives the member of staff who a user is, or nothing.
func Employee(ctx context.Context, q database.Querier, user uuid.UUID) (uuid.UUID, error) {
	var id *uuid.UUID
	err := q.QueryRow(ctx, `SELECT employee_id FROM access.user_account WHERE id = $1`, user).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) { // such as a client
		return uuid.Nil, nil
	}
	if err != nil || id == nil {
		return uuid.Nil, err
	}
	return *id, nil
}

// Names gives the names of users.
func Names(ctx context.Context, q database.Querier, users []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `SELECT id, first_name || ' ' || last_name FROM access.user_account WHERE id = ANY($1)`, users)
}

// RecordNames gives the names of the users and roles among these keys.
func RecordNames(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `
		SELECT id, first_name || ' ' || last_name FROM access.user_account WHERE id = ANY($1)
		UNION ALL SELECT id, name FROM access.role WHERE id = ANY($1)`, ids)
}

// ActiveRoles gives the names of the roles that are in use.
func ActiveRoles(ctx context.Context, q database.Querier) ([]coreapi.Named, error) {
	rows, err := q.Query(ctx, `SELECT id, name FROM access.role WHERE status = 'active' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[coreapi.Named])
}

// RoleName gives the name of an active role, or nothing.
func RoleName(ctx context.Context, q database.Querier, id uuid.UUID) (name string, err error) {
	err = q.QueryRow(ctx, `SELECT name FROM access.role WHERE id = $1 AND status = 'active'`, id).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return name, err
}

// Works gives the office of a user who can sign in today, or false.
func Works(ctx context.Context, q database.Querier, user uuid.UUID) (uuid.UUID, bool, error) {
	r, err := readRules(ctx, q)
	if err != nil {
		return uuid.Nil, false, err
	}
	a, known, err := one(ctx, q, r.today(), `u.id = $2`, user)
	return a.Office, known && a.Works && !a.system(), err
}

// TellUsers sends a message to some users and puts it into their inbox.
func (m *Module) TellUsers(ctx context.Context, tx pgx.Tx, keys *personal.Keys, users []uuid.UUID, kind string, values map[string]string) error {
	r, err := readRules(ctx, tx)
	if err != nil {
		return err
	}
	list, err := accounts(ctx, tx, r.today(), `u.status = 'active' AND u.kind = 'person' AND u.id = ANY($2)`, users)
	if err != nil {
		return err
	}
	for _, a := range list {
		if err := m.tell(ctx, tx, keys, a, kind, values); err != nil {
			return err
		}
	}
	return nil
}

// OpenNow says whether an office works at this moment: by the working hours of
// the institution and the calendar of the office.
func OpenNow(ctx context.Context, q database.Querier, office uuid.UUID) (bool, error) {
	r, err := readRules(ctx, q)
	if err != nil {
		return false, err
	}
	return workingNow(ctx, q, Me{Office: office, rules: r})
}

// TellAt sends a message to those who may do an action and work at one of
// these offices, or anywhere when there are none.
func (m *Module) TellAt(ctx context.Context, tx pgx.Tx, keys *personal.Keys, name action.Name, offices []uuid.UUID, kind string, values map[string]string) error {
	r, err := readRules(ctx, tx)
	if err != nil {
		return err
	}
	return m.tellThose(ctx, tx, keys, r, name, uuid.Nil, offices, kind, values)
}

// Clock gives the day and the writing of a moment as the institution has it.
func Clock(ctx context.Context, q database.Querier) (today day.Date, zone string, err error) {
	r, err := readRules(ctx, q)
	if err != nil {
		return today, "", err
	}
	return r.today(), r.zone.String(), nil
}

// Actor is who asks, for a change.
func (me Me) Actor() change.Actor { return me.actor() }

// TextOf gives an action in words.
func (m *Module) TextOf(name action.Name) string { return m.textOf(name) }

// Group is the heading of an action in the role matrix.
func Group(name action.Name) string { return groups[name.Module()] }
