package access

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/live"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
)

// groups are the headings of the matrix, by module.
var groups = map[string]string{"organisation": "Organization", "messages": "Messages", "bulk": "Messages to many clients", "access": "Users and security", "audit": "Audit trail", "approvals": "Maker and checker", "ledger": "Accounting", "numbers": "Account numbers", "products": "Products and rules", "clients": "Clients", "groups": "Groups and centers", "accounts": "Savings and deposits", "aliases": "Aliases and extra numbers", "shares": "Shares and dividends", "limits": "Limits and blocks", "collateral": "Collateral of clients", "surveys": "Surveys of clients", "cash": "Cash and drawers", "counter": "Clients at the counter", "remittances": "Money sent by name", "watch": "Watch list", "files": "Photos and papers", "jobs": "Jobs and day end", "reports": "Reports", "imports": "Import of old data", "secrets": "Secrets vault", "setup": "Setup wizard", "loans": "Loans and applications", "committee": "Meetings of the credit committee", "devices": "Phones of clients", "complaints": "Complaints of clients", "requests": "Requests from the app", "recovery": "Late loans", "collections": "Collection sheets", "field": "Field officers", "deaths": "Death of a client", "monitoring": "Unusual payments and cases", "authority": "Ratios and reports for the authority", "provisions": "Provisions for loans", "possible": "Guarantees and credit lines", "matching": "Statements of banks and partners", "partners": "Partners for payments", "payments": "Payments to other banks", "menus": "Menus and forms", "miniapps": "Mini apps of other companies", "wallets": "Mobile wallets", "phoneloans": "Loans on the phone", "paying": "Payments in online banking"}

// cell is one right of a role.
type cell struct {
	Level   coreapi.RightLevel `json:"level"`
	Largest *string            `json:"largest,omitempty"`
}

func (c *cell) text() string {
	switch {
	case c == nil:
		return "None"
	case c.Largest != nil:
		return levelText[c.Level] + ", up to " + *c.Largest
	}
	return levelText[c.Level]
}

var levelText = map[coreapi.RightLevel]string{coreapi.RightLevelSee: "See", coreapi.RightLevelMake: "Make",
	coreapi.RightLevelCheck: "Check", coreapi.RightLevelBoth: "Make + check"}

// content is the whole matrix: role, action, cell.
type content map[uuid.UUID]map[action.Name]cell

func readContent(ctx context.Context, q database.Querier) (content, error) {
	rows, err := q.Query(ctx, `SELECT role_id, action, level, trim_scale(largest)::text FROM access.role_right`)
	if err != nil {
		return nil, err
	}
	all := content{}
	var role uuid.UUID
	var name action.Name
	var c cell
	_, err = pgx.ForEachRow(rows, []any{&role, &name, &c.Level, &c.Largest}, func() error {
		if all[role] == nil {
			all[role] = map[action.Name]cell{}
		}
		all[role][name] = c
		return nil
	})
	return all, err
}

func matrixVersion(ctx context.Context, q database.Querier) (n int, err error) {
	err = q.QueryRow(ctx, `SELECT coalesce(max(number), 0) FROM access.matrix_version`).Scan(&n)
	return n, err
}

func (m *Module) Matrix(ctx context.Context, i *program.Institution) (coreapi.RoleMatrix, error) {
	out := coreapi.RoleMatrix{Actions: []coreapi.MatrixAction{}, Roles: []coreapi.Role{}}
	me, err := Asks(ctx)
	if err != nil {
		return out, err
	}
	// One moment for the version and the cells.
	err = pgx.BeginTxFunc(ctx, i.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if out.Version, err = matrixVersion(ctx, tx); err != nil {
			return err
		}
		all, err := readContent(ctx, tx)
		if err != nil {
			return err
		}
		given := map[action.Name]bool{}
		for _, rights := range all {
			for name := range rights {
				given[name] = true
			}
		}
		for _, d := range m.catalogue.Rows() {
			a := coreapi.MatrixAction{Action: string(d.Name), Text: d.Text, Group: groups[d.Name.Module()], Money: d.Kind == action.Money, Given: given[d.Name], Emergency: !m.notInEmergency(d.Name),
				Levels: []coreapi.RightLevel{coreapi.RightLevelSee}}
			if d.Kind != action.View {
				a.Levels = append(a.Levels, coreapi.RightLevelMake, coreapi.RightLevelCheck, coreapi.RightLevelBoth)
			}
			out.Actions = append(out.Actions, a)
		}
		rows, err := tx.Query(ctx, `
			SELECT r.id, r.version, r.name, r.description, r.offices, r.working_hours, r.known_network, r.needs_app, r.exports, r.status,
				(SELECT count(DISTINCT a.user_id) FROM access.user_role a JOIN access.user_account u ON u.id = a.user_id
					WHERE a.role_id = r.id AND u.status = 'active' AND coalesce(a.ends_on, 'infinity') >= $1::date),
				EXISTS (SELECT FROM access.user_role a WHERE a.role_id = r.id AND a.user_id = $2 AND coalesce(a.ends_on, 'infinity') >= $1::date)
			FROM access.role r ORDER BY lower(r.name)`, me.rules.today(), me.ID)
		if err != nil {
			return err
		}
		out.Roles, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (r coreapi.Role, err error) {
			err = row.Scan(&r.Id, &r.Version, &r.Name, &r.Description, &r.Offices, &r.WorkingHours, &r.KnownNetwork, &r.NeedsApp, &r.Exports, &r.Status, &r.Users, &r.Own)
			r.Rights = []coreapi.Right{}
			for _, name := range slices.Sorted(maps.Keys(all[r.Id])) {
				if _, known := m.catalogue.Find(name); known {
					c := all[r.Id][name]
					r.Rights = append(r.Rights, coreapi.Right{Action: string(name), Level: c.Level, Largest: c.Largest})
				}
			}
			return r, err
		})
		return err
	})
	return out, err
}

func (m *Module) SaveMatrix(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, in coreapi.RoleMatrixInput) (coreapi.RightsSaved, error) {
	return m.rewrite(ctx, tx, keys, c, &in.Version, func(now content) (content, error) {
		next := now.copy()
		roles, err := roleSettings(ctx, tx)
		if err != nil {
			return nil, err
		}
		rows := m.catalogue.Rows()
		for n, w := range in.Cells {
			at := "cells." + strconv.Itoa(n) + "."
			if _, known := roles[w.RoleId]; !known {
				return nil, httpapi.Wrong(at+"role_id", "role_unknown", "this role does not exist")
			}
			at += "action"
			x := slices.IndexFunc(rows, func(d action.Definition) bool { return string(d.Name) == w.Action })
			if x < 0 {
				return nil, httpapi.Wrong(at, "action_unknown", "this action is not in the matrix")
			}
			if next[w.RoleId] == nil {
				next[w.RoleId] = map[action.Name]cell{}
			}
			switch d := rows[x]; {
			case w.Level == nil:
				delete(next[w.RoleId], d.Name)
			case d.Kind == action.View && *w.Level != coreapi.RightLevelSee:
				return nil, httpapi.Wrong(at, "level_wrong", "this can only be seen")
			case w.Largest != nil && (d.Kind != action.Money || *w.Level == coreapi.RightLevelSee):
				return nil, httpapi.Wrong(at, "amount_wrong", "only what moves money has a largest amount")
			default:
				next[w.RoleId][d.Name] = cell{*w.Level, w.Largest}
			}
		}
		return next, nil
	})
}

func (now content) copy() content {
	next := content{}
	for role, rights := range now {
		next[role] = maps.Clone(rights)
	}
	return next
}

// UseVersion takes the rights of an older version again. Roles that are newer
// stay as they are, and actions that no longer exist are left out.
func (m *Module) UseVersion(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, number, version int) (coreapi.RightsSaved, error) {
	return m.rewrite(ctx, tx, keys, c, &version, func(now content) (content, error) {
		var saved []byte
		err := tx.QueryRow(ctx, `SELECT content FROM access.matrix_version WHERE number = $1`, number).Scan(&saved)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, record.NotFound
		}
		if err != nil {
			return nil, err
		}
		var old content
		if err := json.Unmarshal(saved, &old); err != nil {
			return nil, err
		}
		next := now.copy()
		rows := m.catalogue.Rows()
		for role, rights := range old {
			maps.DeleteFunc(rights, func(name action.Name, _ cell) bool {
				return !slices.ContainsFunc(rows, func(d action.Definition) bool { return d.Name == name })
			})
			next[role] = rights
		}
		return next, nil
	})
}

type setting struct {
	Version      int                 `json:"version"`
	Name         string              `json:"name"`
	Description  string              `json:"description"`
	Offices      coreapi.RoleOffices `json:"offices"`
	WorkingHours bool                `json:"working_hours"`
	KnownNetwork bool                `json:"known_network"`
	NeedsApp     bool                `json:"needs_app"`
	Exports      bool                `json:"exports"`
	Status       string              `json:"status"`
}

func roleSettings(ctx context.Context, q database.Querier) (map[uuid.UUID]setting, error) {
	rows, err := q.Query(ctx, `SELECT id, version, name, description, offices, working_hours, known_network, needs_app, exports, status FROM access.role`)
	if err != nil {
		return nil, err
	}
	all := map[uuid.UUID]setting{}
	var id uuid.UUID
	var s setting
	_, err = pgx.ForEachRow(rows, []any{&id, &s.Version, &s.Name, &s.Description, &s.Offices, &s.WorkingHours, &s.KnownNetwork, &s.NeedsApp, &s.Exports, &s.Status},
		func() error { all[id] = s; return nil })
	return all, err
}

// rewrite is the only way to change cells: it checks that nobody gives what
// they do not have, keeps the state as a version, and tells the open pages.
// A version of nothing means that the caller looked at something else.
func (m *Module) rewrite(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, version *int, turn func(content) (content, error)) (out coreapi.RightsSaved, err error) {
	r, err := readRules(ctx, tx)
	if err != nil {
		return out, err
	}
	out.Warnings, err = m.withRights(ctx, tx, keys, r, func() error {
		number, err := matrixVersion(ctx, tx)
		if err != nil {
			return err
		}
		if version != nil && *version != number {
			return record.Changed
		}
		now, err := readContent(ctx, tx)
		if err != nil {
			return err
		}
		next, err := turn(now)
		if err != nil {
			return err
		}
		roles, err := roleSettings(ctx, tx)
		if err != nil {
			return err
		}
		mine, err := powerOf(ctx, tx, r.today(), c.Actor)
		if err != nil {
			return err
		}
		given := map[action.Name]bool{}
		for _, rights := range now {
			for name := range rights {
				given[name] = true
			}
		}
		list := []coreapi.MatrixDifference{}
		for _, role := range slices.SortedFunc(maps.Keys(next), func(a, b uuid.UUID) int { return strings.Compare(roles[a].Name, roles[b].Name) }) {
			before, after := map[string]string{}, map[string]string{}
			names := map[action.Name]bool{}
			for name := range now[role] {
				names[name] = true
			}
			for name := range next[role] {
				names[name] = true
			}
			for _, name := range slices.Sorted(maps.Keys(names)) {
				old, had := now[role][name]
				new, has := next[role][name]
				d := coreapi.MatrixDifference{Role: roles[role].Name, What: string(name), Old: (*cell)(nil).text(), New: (*cell)(nil).text()}
				if had {
					d.Old = old.text()
				}
				if has {
					d.New = new.text()
				}
				if d.Old == d.New {
					continue
				}
				if def, known := m.catalogue.Find(name); known {
					d.What = def.Text
				}
				list = append(list, d)
				before[string(name)], after[string(name)] = d.Old, d.New
				if !has {
					if _, err := tx.Exec(ctx, `DELETE FROM access.role_right WHERE role_id = $1 AND action = $2`, role, name); err != nil {
						return err
					}
					continue
				}
				largest, err := amount(new.Largest)
				if err != nil {
					return err
				}
				if largest != nil && !largest.IsPositive() {
					return httpapi.Wrong("cells", "amount_wrong", "the largest amount is more than nothing")
				}
				less := had && levelOf(new.Level)&^levelOf(old.Level) == 0 && (old.Largest == nil || new.Largest != nil && !greater(new, old))
				// The first role with a new action gets it from somebody who
				// does not have it yet either. A right counts in every office
				// where the role may be given, so it is needed in all of them.
				secret := m.catalogue.IsSecret(name)
				if !less && (given[name] || secret) {
					if !m.mayGive(mine, name, new.Level, largest, coreapi.RoleOfficesAll, uuid.Nil) {
						return errGiving
					}
					var own bool
					if err := tx.QueryRow(ctx, `SELECT $3 AND EXISTS (SELECT FROM access.user_role WHERE role_id = $1 AND user_id = $2)`, role, c.Actor.ID, secret).Scan(&own); err != nil {
						return err
					}
					if own {
						return errSelf
					}
				}
				if _, err := tx.Exec(ctx, `
					INSERT INTO access.role_right (role_id, action, level, largest) VALUES ($1, $2, $3, $4)
					ON CONFLICT (role_id, action) DO UPDATE SET level = excluded.level, largest = excluded.largest`, role, name, new.Level, new.Largest); err != nil {
					return err
				}
			}
			if len(before) == 0 {
				continue
			}
			if err := audit.Changed(ctx, tx, c, audit.Line{Record: "access.role", ID: role,
				Old: map[string]any{"name": roles[role].Name, "rights": before}, New: map[string]any{"name": roles[role].Name, "rights": after}}); err != nil {
				return err
			}
		}
		out.Version = number
		if len(list) == 0 {
			if version != nil {
				return problem(http.StatusConflict, "nothing_changed", "the rights are like this already")
			}
			return nil
		}
		out.Version++
		_, err = tx.Exec(ctx, `INSERT INTO access.matrix_version (number, made_by, changes, content, change_id) VALUES ($1, $2, $3, $4, $5)`,
			out.Version, person(c.Actor), list, next, c.ID)
		return err
	})
	if err != nil {
		return out, err
	}
	return out, live.Tell(ctx, tx, uuid.Nil, "all")
}

func greater(a, b cell) bool {
	x, err := amount(a.Largest)
	y, err2 := amount(b.Largest)
	return err != nil || err2 != nil || x == nil || y == nil || x.GreaterThan(*y)
}

func person(a change.Actor) *uuid.UUID {
	if a.Kind != change.User {
		return nil
	}
	return &a.ID
}

// withRights runs a change of roles or rights with what every one of them
// needs: two administrators stay, rights that must not come together do not,
// and new administrators are told to the others.
func (m *Module) withRights(ctx context.Context, tx pgx.Tx, keys *personal.Keys, r rules, work func() error) ([]coreapi.Together, error) {
	if err := holdRights(ctx, tx); err != nil {
		return nil, err
	}
	was, err := administratorNames(ctx, tx, r.today())
	if err != nil {
		return nil, err
	}
	before, err := together(ctx, tx, r.today())
	if err != nil {
		return nil, err
	}
	if err := keepAdministrators(ctx, tx, r.today(), work); err != nil {
		return nil, err
	}
	after, err := together(ctx, tx, r.today())
	if err != nil {
		return nil, err
	}
	warnings := []coreapi.Together{}
	for _, t := range after {
		if slices.ContainsFunc(before, t.same) {
			continue
		}
		w := coreapi.Together{First: m.textOf(t.first), Second: m.textOf(t.second), Who: t.name, Why: t.why}
		if t.refuse {
			return nil, problem(http.StatusConflict, "rights_conflict", w.Who+": \""+w.First+"\" and \""+w.Second+"\" do not fit together. "+w.Why)
		}
		if len(warnings) < 50 {
			warnings = append(warnings, w)
		}
	}
	now, err := administratorNames(ctx, tx, r.today())
	if err != nil {
		return nil, err
	}
	for id, name := range now {
		if _, old := was[id]; !old && keys != nil {
			if err := m.alert(ctx, tx, keys, id, administratorAdded, map[string]string{"user": name, "time": r.moment(time.Now())}); err != nil {
				return nil, err
			}
		}
	}
	return warnings, nil
}

func (m *Module) textOf(name action.Name) string {
	if d, known := m.catalogue.Find(name); known {
		return d.Text
	}
	switch name {
	case "organisation.institution.install":
		return "Set up the institution"
	case "clients.rule.apply":
		return "Use new rules for all clients"
	}
	return string(name)
}

func administratorNames(ctx context.Context, q database.Querier, today day.Date) (map[uuid.UUID]string, error) {
	rows, err := q.Query(ctx, `
		SELECT DISTINCT u.id, u.username FROM access.administrator a JOIN access.user_account u ON u.id = a.user_id
		WHERE u.status = 'active' AND coalesce(a.ends_on, 'infinity') >= $1::date`, today)
	if err != nil {
		return nil, err
	}
	list := map[uuid.UUID]string{}
	var id uuid.UUID
	var name string
	_, err = pgx.ForEachRow(rows, []any{&id, &name}, func() error { list[id] = name; return nil })
	return list, err
}

// SaveRole adds or changes a role without its rights. Everything here that
// makes a role stronger needs the same as giving its rights.
func (m *Module) SaveRole(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, id uuid.UUID, in coreapi.RoleInput) (coreapi.RightsSaved, error) {
	var out coreapi.RightsSaved
	if err := record.NewID(id, in.Version); err != nil {
		return out, err
	}
	if err := record.Texts(map[string]*string{"name": &in.Name}); err != nil {
		return out, err
	}
	in.Description = strings.TrimSpace(in.Description)
	r, err := readRules(ctx, tx)
	if err != nil {
		return out, err
	}
	if in.KnownNetwork && len(r.networks) == 0 {
		return out, httpapi.Wrong("known_network", "networks_missing", "write the networks of the institution first")
	}
	if in.CopyOf != nil && in.Version > 0 {
		return out, httpapi.Wrong("copy_of", "only_new", "only a new role starts as a copy")
	}
	out.Warnings, err = m.withRights(ctx, tx, keys, r, func() error {
		roles, err := roleSettings(ctx, tx)
		if err != nil {
			return err
		}
		if in.CopyOf != nil {
			if _, known := roles[*in.CopyOf]; !known {
				return httpapi.Wrong("copy_of", "role_unknown", "this role does not exist")
			}
		}
		mine, err := powerOf(ctx, tx, r.today(), c.Actor)
		if err != nil {
			return err
		}
		old, had := roles[id]
		if in.Exports && !old.Exports && !mine.all && !mine.exports {
			return httpapi.Wrong("exports", errGiving.Code, errGiving.Message)
		}
		if looser := had && (old.WorkingHours && !in.WorkingHours || old.KnownNetwork && !in.KnownNetwork || old.NeedsApp && !in.NeedsApp); looser {
			own := false
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM access.user_role WHERE role_id = $1 AND user_id = $2)`, id, c.Actor.ID).Scan(&own); err != nil {
				return err
			}
			if own {
				return errSelf
			}
		}
		if wider := had && (old.Offices != in.Offices && in.Offices != coreapi.RoleOfficesOwn || old.Status == "disabled" && in.Status == coreapi.RoleInputStatusActive); wider {
			all, err := readContent(ctx, tx)
			if err != nil {
				return err
			}
			for name, right := range all[id] {
				largest, err := amount(right.Largest)
				if err != nil {
					return err
				}
				if !m.mayGive(mine, name, right.Level, largest, coreapi.RoleOfficesAll, uuid.Nil) {
					return errGiving
				}
			}
		}
		out.Version, err = record.Save(ctx, tx, c, audit.Line{Record: "access.role", ID: id}, in.Version, map[string]error{
			"role_pkey": record.Changed, "role_name": httpapi.Wrong("name", "name_taken", "another role has this name")},
			func() (*setting, error) {
				all, err := roleSettings(ctx, tx)
				if s, known := all[id]; known {
					return &s, err
				}
				return nil, err
			}, func() error {
				return record.Write(ctx, tx, in.Version, `
					INSERT INTO access.role (id, name, description, offices, working_hours, known_network, needs_app, exports, status, change_id, version)
					VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11 + 1)`, `
					UPDATE access.role SET name = $2, description = $3, offices = $4, working_hours = $5, known_network = $6, needs_app = $7,
						exports = $8, status = $9, change_id = $10, version = version + 1 WHERE id = $1 AND version = $11`,
					id, in.Name, in.Description, in.Offices, in.WorkingHours, in.KnownNetwork, in.NeedsApp, in.Exports, in.Status, c.ID)
			})
		return err
	})
	if err != nil {
		return out, err
	}
	if in.CopyOf != nil {
		if _, err := m.rewrite(ctx, tx, keys, c, nil, func(now content) (content, error) {
			next := now.copy()
			next[id] = maps.Clone(now[*in.CopyOf])
			return next, nil
		}); err != nil {
			return out, err
		}
	}
	return out, live.Tell(ctx, tx, uuid.Nil, "all")
}

const versionsPage = 20

func Versions(ctx context.Context, i *program.Institution, after *string) (coreapi.MatrixVersionList, error) {
	out := coreapi.MatrixVersionList{Items: []coreapi.MatrixVersion{}}
	before := 1 << 30
	if after != nil {
		n, err := strconv.Atoi(*after)
		if err != nil {
			return out, httpapi.Problem{Status: http.StatusBadRequest, Code: "cursor_wrong", Message: "start again at the first page"}
		}
		before = n
	}
	rows, err := i.Pool.Query(ctx, `
		SELECT v.number, v.made_at, coalesce(u.first_name || ' ' || u.last_name, 'The server'), v.changes
		FROM access.matrix_version v LEFT JOIN access.user_account u ON u.id = v.made_by
		WHERE v.number < $1 ORDER BY v.number DESC LIMIT $2`, before, versionsPage+1)
	if err != nil {
		return out, err
	}
	out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (v coreapi.MatrixVersion, err error) {
		return v, r.Scan(&v.Number, &v.MadeAt, &v.MadeBy, &v.Changes)
	})
	if len(out.Items) > versionsPage {
		out.Items = out.Items[:versionsPage]
		next := strconv.Itoa(out.Items[versionsPage-1].Number)
		out.Next = &next
	}
	return out, err
}

// pair is somebody, or a role, with two rights that do not fit together.
type pair struct {
	conflict, who uuid.UUID
	kind, name    string
	first, second action.Name
	why           string
	refuse        bool
}

func (p pair) same(o pair) bool { return p.conflict == o.conflict && p.who == o.who }

// together finds them all. An assignment that starts later counts already.
func together(ctx context.Context, q database.Querier, today day.Date) ([]pair, error) {
	rows, err := q.Query(ctx, `
		WITH wanted AS (SELECT first_action AS action FROM access.conflict WHERE status = 'active' UNION SELECT second_action FROM access.conflict WHERE status = 'active'),
		has AS MATERIALIZED (
			SELECT 'user' AS kind, u.id, u.first_name || ' ' || u.last_name AS name, h.action, h.level
			FROM access.held h JOIN access.user_account u ON u.id = h.user_id AND u.status = 'active'
			WHERE h.role_id IS NOT NULL AND h.action IN (SELECT action FROM wanted) AND coalesce(h.ends_on, 'infinity') >= $1::date
			UNION ALL
			SELECT 'role', r.id, r.name, x.action, x.level FROM access.role_right x JOIN access.role r ON r.id = x.role_id AND r.status = 'active'
			WHERE x.action IN (SELECT action FROM wanted))
		SELECT DISTINCT c.id, a.id, a.kind, a.name, c.first_action, c.second_action, c.why, c.refuse FROM access.conflict c
		JOIN has a ON a.action = c.first_action AND (c.first_level = 'see' OR a.level IN (c.first_level, 'both'))
		JOIN has b ON b.kind = a.kind AND b.id = a.id AND b.action = c.second_action AND (c.second_level = 'see' OR b.level IN (c.second_level, 'both'))
		WHERE c.status = 'active' ORDER BY a.kind DESC, a.name`, today)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (p pair, err error) {
		return p, r.Scan(&p.conflict, &p.who, &p.kind, &p.name, &p.first, &p.second, &p.why, &p.refuse)
	})
}

const conflictColumns = `id, version, first_action, first_level, second_action, second_level, refuse, why, status`

func scanConflict(r pgx.CollectableRow) (c coreapi.Conflict, err error) {
	c.Who = []coreapi.Named{}
	return c, r.Scan(&c.Id, &c.Version, &c.FirstAction, &c.FirstLevel, &c.SecondAction, &c.SecondLevel, &c.Refuse, &c.Why, &c.Status)
}

const shownWithBoth = 20

func Conflicts(ctx context.Context, i *program.Institution) (coreapi.ConflictList, error) {
	out := coreapi.ConflictList{}
	r, err := readRules(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	rows, err := i.Pool.Query(ctx, `SELECT `+conflictColumns+` FROM access.conflict ORDER BY status, id`)
	if err != nil {
		return out, err
	}
	if out.Items, err = pgx.CollectRows(rows, scanConflict); err != nil {
		return out, err
	}
	pairs, err := together(ctx, i.Pool, r.today())
	for _, p := range pairs {
		x := slices.IndexFunc(out.Items, func(c coreapi.Conflict) bool { return c.Id == p.conflict })
		if x >= 0 && p.kind == "user" && len(out.Items[x].Who) < shownWithBoth {
			out.Items[x].Who = append(out.Items[x].Who, coreapi.Named{Id: p.who, Name: p.name})
		}
	}
	return out, err
}

func (m *Module) SaveConflict(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.ConflictInput) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	if err := record.Texts(map[string]*string{"why": &in.Why}); err != nil {
		return 0, err
	}
	rows := m.catalogue.Rows()
	for field, w := range map[string]struct {
		name  string
		level coreapi.ConflictLevel
	}{"first_action": {in.FirstAction, in.FirstLevel}, "second_action": {in.SecondAction, in.SecondLevel}} {
		x := slices.IndexFunc(rows, func(d action.Definition) bool { return string(d.Name) == w.name })
		if x < 0 {
			return 0, httpapi.Wrong(field, "action_unknown", "this action is not in the matrix")
		}
		if rows[x].Kind == action.View && w.level != coreapi.ConflictLevelSee {
			return 0, httpapi.Wrong(field, "level_wrong", "this can only be seen")
		}
	}
	if in.FirstAction == in.SecondAction && in.FirstLevel == in.SecondLevel {
		return 0, httpapi.Wrong("second_action", "same_right", "choose two different rights")
	}
	return record.Save(ctx, tx, c, audit.Line{Record: "access.conflict", ID: id}, in.Version, map[string]error{"conflict_pkey": record.Changed},
		func() (*coreapi.Conflict, error) {
			rows, err := tx.Query(ctx, `SELECT `+conflictColumns+` FROM access.conflict WHERE id = $1`, id)
			if err != nil {
				return nil, err
			}
			list, err := pgx.CollectRows(rows, scanConflict)
			if len(list) == 0 {
				return nil, err
			}
			return &list[0], err
		}, func() error {
			return record.Write(ctx, tx, in.Version, `
				INSERT INTO access.conflict (id, first_action, first_level, second_action, second_level, refuse, why, status, change_id, version)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10 + 1)`, `
				UPDATE access.conflict SET first_action = $2, first_level = $3, second_action = $4, second_level = $5, refuse = $6, why = $7,
					status = $8, change_id = $9, version = version + 1 WHERE id = $1 AND version = $10`,
				id, in.FirstAction, in.FirstLevel, in.SecondAction, in.SecondLevel, in.Refuse, in.Why, in.Status, c.ID)
		})
}
