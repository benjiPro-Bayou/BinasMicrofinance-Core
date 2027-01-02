package access

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/live"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// userRoles gives the roles of users that count today or later.
func userRoles(ctx context.Context, q database.Querier, today day.Date, users []uuid.UUID) (map[uuid.UUID][]coreapi.UserRole, error) {
	rows, err := q.Query(ctx, `
		SELECT a.user_id, r.id, r.name, a.office_id, a.starts_on, a.ends_on FROM access.user_role a JOIN access.role r ON r.id = a.role_id
		WHERE a.user_id = ANY($1) AND coalesce(a.ends_on, 'infinity') >= $2::date ORDER BY lower(r.name), a.starts_on, a.id`, users, today)
	if err != nil {
		return nil, err
	}
	type line struct {
		user, office *uuid.UUID
		coreapi.UserRole
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (l line, err error) {
		return l, r.Scan(&l.user, &l.Role.Id, &l.Role.Name, &l.office, &l.StartsOn, &l.EndsOn)
	})
	if err != nil {
		return nil, err
	}
	var offices []uuid.UUID
	for _, l := range list {
		if l.office != nil {
			offices = append(offices, *l.office)
		}
	}
	names, err := organisation.OfficeNames(ctx, q, offices)
	out := map[uuid.UUID][]coreapi.UserRole{}
	for _, l := range list {
		if l.office != nil {
			l.Office = &coreapi.Named{Id: *l.office, Name: names[*l.office]}
		}
		out[*l.user] = append(out[*l.user], l.UserRole)
	}
	return out, err
}

// rolesKept is what the audit trail keeps, in words that stay true when a
// role gets another name.
type rolesKept struct {
	Version int      `json:"version"`
	Name    string   `json:"username"`
	Roles   []string `json:"roles"`
}

func keptRoles(ctx context.Context, q database.Querier, today day.Date, user uuid.UUID) (*rolesKept, error) {
	u, err := readUser(ctx, q, user)
	if err != nil || u == nil {
		return nil, err
	}
	list, err := userRoles(ctx, q, today, []uuid.UUID{user})
	out := rolesKept{u.Version, u.Username, []string{}}
	for _, r := range list[user] {
		text := r.Role.Name
		if r.Office != nil {
			text += ", " + r.Office.Name
		}
		text += ", from " + r.StartsOn.String()
		if r.EndsOn != nil {
			text += " to " + r.EndsOn.String()
		}
		out.Roles = append(out.Roles, text)
	}
	return &out, err
}

// GiveRoles replaces the roles of a user.
func (m *Module) GiveRoles(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, id uuid.UUID, in coreapi.UserRolesInput) (coreapi.RightsSaved, error) {
	var out coreapi.RightsSaved
	if c.Actor.ID == id {
		return out, errSelf
	}
	r, err := readRules(ctx, tx)
	if err != nil {
		return out, err
	}
	out.Warnings, err = m.withRights(ctx, tx, keys, r, func() (err error) {
		out.Version, err = m.giveRoles(ctx, tx, c, r, id, in)
		return err
	})
	if err != nil {
		return out, err
	}
	return out, live.Tell(ctx, tx, id, "session")
}

func (m *Module) giveRoles(ctx context.Context, tx pgx.Tx, c change.Record, r rules, id uuid.UUID, in coreapi.UserRolesInput) (int, error) {
	u, err := readUser(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if u == nil {
		return 0, record.NotFound
	}
	home, err := uuid.Parse(u.Office)
	if err != nil {
		return 0, err
	}
	if err := reach.Check(ctx, home); err != nil {
		return 0, err
	}
	roles, err := roleSettings(ctx, tx)
	if err != nil {
		return 0, err
	}
	all, err := readContent(ctx, tx)
	if err != nil {
		return 0, err
	}
	now, err := userRoles(ctx, tx, r.today(), []uuid.UUID{id})
	if err != nil {
		return 0, err
	}
	mine, err := powerOf(ctx, tx, r.today(), c.Actor)
	if err != nil {
		return 0, err
	}
	type line struct {
		role   uuid.UUID
		office *uuid.UUID
		from   day.Date
		to     *day.Date
	}
	var list []line
	for n, w := range in.Roles {
		at := "roles." + strconv.Itoa(n) + "."
		s, known := roles[w.RoleId]
		if !known {
			return 0, httpapi.Wrong(at+"role_id", "role_unknown", "this role does not exist")
		}
		if w.EndsOn != nil && w.EndsOn.Before(w.StartsOn) {
			return 0, httpapi.Wrong(at+"ends_on", "date_order", "the last day is before the first")
		}
		if w.EndsOn != nil && w.EndsOn.Before(r.today()) {
			return 0, httpapi.Wrong(at+"ends_on", "date_past", "this day is over")
		}
		if slices.ContainsFunc(list, func(l line) bool {
			return l.role == w.RoleId && sameID(l.office, w.OfficeId) && (l.to == nil || !l.to.Before(w.StartsOn)) && (w.EndsOn == nil || !w.EndsOn.Before(l.from))
		}) {
			return 0, httpapi.Wrong(at+"role_id", "role_twice", "this role is there twice for the same days")
		}
		list = append(list, line{w.RoleId, w.OfficeId, w.StartsOn, w.EndsOn})
		// What the user has already may stay, also when the giver has less.
		if slices.ContainsFunc(now[id], func(o coreapi.UserRole) bool {
			return o.Role.Id == w.RoleId && sameOffice(o.Office, w.OfficeId) && !w.StartsOn.Before(o.StartsOn) &&
				(o.EndsOn == nil || w.EndsOn != nil && !o.EndsOn.Before(*w.EndsOn))
		}) {
			continue
		}
		if s.Status != string(coreapi.RoleStatusActive) {
			return 0, httpapi.Wrong(at+"role_id", "role_disabled", "this role is switched off")
		}
		office := home
		if w.OfficeId != nil {
			office = *w.OfficeId
			if err := organisation.OpenOffice(ctx, tx, at+"office_id", office); err != nil {
				return 0, err
			}
		}
		if s.Exports && !mine.all && !mine.exports {
			return 0, httpapi.Wrong(at+"role_id", errGiving.Code, errGiving.Message)
		}
		for name, right := range all[w.RoleId] {
			largest, err := amount(right.Largest)
			if err != nil {
				return 0, err
			}
			if !m.mayGive(mine, name, right.Level, largest, s.Offices, office) {
				return 0, httpapi.Wrong(at+"role_id", errGiving.Code, errGiving.Message)
			}
		}
	}
	return record.Save(ctx, tx, c, audit.Line{Record: "access.user_account", ID: id, Office: home}, max(in.Version, 1), nil,
		func() (*rolesKept, error) { return keptRoles(ctx, tx, r.today(), id) }, func() error {
			if err := record.Write(ctx, tx, max(in.Version, 1), "", `
				UPDATE access.user_account SET change_id = $2, version = version + 1 WHERE id = $1 AND version = $3`, id, c.ID); err != nil {
				return err
			}
			// Roles that are over stay for the history.
			if _, err := tx.Exec(ctx, `DELETE FROM access.user_role WHERE user_id = $1 AND coalesce(ends_on, 'infinity') >= $2::date`, id, r.today()); err != nil {
				return err
			}
			for _, l := range list {
				if _, err := tx.Exec(ctx, `INSERT INTO access.user_role (user_id, role_id, office_id, starts_on, ends_on, change_id) VALUES ($1, $2, $3, $4, $5, $6)`,
					id, l.role, l.office, l.from, l.to, c.ID); err != nil {
					return err
				}
			}
			return nil
		})
}

func sameID(a, b *uuid.UUID) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

func sameOffice(a *coreapi.Named, b *uuid.UUID) bool {
	if a == nil {
		return b == nil
	}
	return sameID(&a.Id, b)
}

// mayTouch protects those who decide about access: with a new phone number
// or password for such a user somebody would get their rights. It needs every
// right over users and roles that the other one has.
func mayTouch(ctx context.Context, q database.Querier, today day.Date, actor change.Actor, a account) error {
	if !a.Strong {
		return nil
	}
	mine, err := powerOf(ctx, q, today, actor)
	if err != nil {
		return err
	}
	list, err := rightsOf(ctx, q, today, a.ID, nil)
	for _, h := range list {
		if h.Role != nil && h.Action.Module() == "access" && !mine.covers(h.Action, h.Level, h.Largest, h.Offices, h.Office) {
			return problem(http.StatusForbidden, "stronger_user", "this user has rights over users that you do not have")
		}
	}
	return err
}

// startingRoles are there in a new institution, to change or to switch off.
// The first administrators get the first one.
type startingRole struct {
	name, description string
	offices           coreapi.RoleOffices
	exports           bool
	// see: records whose view it has; make and check: records that it also
	// changes, or says yes to. With both, two people of the role check each
	// other; nobody checks the own work.
	see, make, check, both []string
}

const administratorRole = "Administrator"

// atBranch is what a loan officer does with clients and a manager checks.
var atBranch = []string{"clients.client", "clients.paper", "clients.note", "clients.staff", "clients.office", "clients.look", "clients.status", "clients.record", "aliases.alias", "aliases.extra", "devices.registration", "devices.access", "requests.", "groups.", "collateral.", "surveys.",
	"accounts.account", "accounts.people", "accounts.staff", "accounts.block", "accounts.status", "accounts.charge", "accounts.overdraft", "accounts.term", "accounts.instruction", "shares.account", "shares.trade",
	"loans.application", "loans.stage", "loans.decision", "loans.answer", "loans.connection", "loans.payout", "loans.payment", "loans.change", "loans.account.paying"}

// payments go in and out at the counter and in the back office. The order of
// a court is only for the compliance office.
var payments = []string{"accounts.deposit", "accounts.withdrawal", "accounts.transfer", "accounts.movement", "accounts.notice", "accounts.payment_order", "loans.payout", "loans.payment.make"}

// atCounter is what tellers do for clients and a supervisor checks.
var atCounter = []string{"counter.payment", "counter.deposit", "counter.withdrawal", "counter.loan", "counter.transfer", "counter.opening", "counter.cheque", "remittances.sending", "remittances.payout", "remittances.return", "remittances.receiver", "payments.quote", "payments.payment.view", "payments.payment.make", "payments.cash", "aliases.search"}

// ofCash is checked by a manager: what a supervisor does with the vault and the
// drawers, and what tellers ask while the supervisor is away.
var ofCash = []string{"cash."}

var startingRoles = []startingRole{
	{name: "Auditor", description: "Sees everything and changes nothing", offices: coreapi.RoleOfficesAll, exports: true, see: []string{"*"}},
	{name: "Chief executive", description: "Sees the whole institution", offices: coreapi.RoleOfficesAll,
		see: []string{"field.", "menus.", "bulk.", "miniapps.", "wallets.", "phoneloans.", "aliases.", "requests.", "devices.phone.view", "devices.registration", "devices.rule", "paying.rule", "limits.", "partners.", "payments.", "organisation.", "messages.delivery", "access.user", "access.matrix", "ledger.", "matching.", "provisions.", "possible.", "numbers.", "products.", "clients.client", "clients.rule", "clients.officer", "committee.", "groups.", "accounts.", "shares.", "collateral.", "surveys.", "cash.", "counter.", "remittances.", "jobs.", "reports.", "imports.", "loans.", "complaints.", "authority.", "recovery.", "collections.", "deaths."}},
	{name: "Compliance officer", description: "Watches over rules, rights, clients at risk and the audit trail", offices: coreapi.RoleOfficesAll, exports: true,
		see:   []string{"field.", "bulk.", "wallets.", "aliases.", "limits.", "partners.", "payments.", "organisation.", "access.", "approvals.", "audit.", "ledger.", "matching.", "provisions.", "possible.", "numbers.", "products.", "clients.", "committee.", "groups.", "accounts.", "shares.", "collateral.", "surveys.", "cash.", "counter.", "remittances.", "jobs.", "reports.", "imports.", "loans.", "recovery.", "collections.", "deaths."},
		check: []string{"field.rule", "menus.", "bulk.", "miniapps.", "phoneloans.", "aliases.", "limits.limit", "limits.special", "limits.exception", "limits.block", "limits.rule", "counter.rule", "remittances.rule"}, both: []string{"remittances.release", "limits.national", "watch.", "clients.risk", "clients.rule", "accounts.order", "accounts.handover", "loans.rule", "complaints.", "monitoring.", "authority.", "devices."}},
	{name: "Back office", description: "Keeps offices, staff and settings", offices: coreapi.RoleOfficesAll,
		see:  []string{"limits.", "payments.", "ledger.account", "organisation.", "messages.", "numbers.", "products.", "clients.client", "clients.rule", "groups.", "accounts.", "shares.", "collateral.", "surveys.", "jobs.", "reports.report", "loans.", "counter.", "remittances."},
		make: []string{"field.rule", "field.phone", "menus.", "bulk.", "miniapps.", "phoneloans.", "aliases.", "requests.", "devices.registration", "devices.access", "devices.phone.view", "devices.phone.block", "devices.alert", "devices.rule", "paying.rule", "partners.", "complaints.", "recovery.", "deaths.", "accounts.handover.make", "counter.rule", "remittances.rule", "limits.limit", "limits.special", "limits.exception", "limits.block", "limits.rule", "organisation.office", "organisation.employee", "organisation.holiday", "organisation.fund", "organisation.payment_type", "imports.file", "accounts.deposit", "accounts.withdrawal", "accounts.transfer", "accounts.movement", "accounts.notice", "accounts.payment_order", "loans.payout", "loans.payment", "loans.change"}},
	{name: "Accountant", description: "Keeps the books", offices: coreapi.RoleOfficesAll, exports: true,
		see:  []string{"partners.", "organisation.institution", "organisation.office", "organisation.currency", "organisation.fund", "organisation.payment_type", "organisation.holiday", "organisation.employee", "cash.vault", "cash.drawer", "reports.report"},
		make: []string{"wallets.", "payments.load", "payments.payment.decide", "payments.return", "payments.dispute", "payments.settlement", "payments.difference", "payments.bill", "ledger.", "matching.", "provisions.", "possible.", "imports.", "shares.dividend", "reports.schedule", "reports.large"}},
	{name: "Finance manager", description: "Looks after the books and checks the entries of the accountants", offices: coreapi.RoleOfficesAll, exports: true,
		see: []string{"organisation.institution", "organisation.office", "organisation.currency", "organisation.fund", "organisation.payment_type", "organisation.holiday", "organisation.employee", "cash.vault", "cash.drawer"}, check: []string{"wallets.", "partners.", "payments.load", "payments.payment.decide", "payments.return", "payments.dispute", "payments.settlement", "payments.difference", "payments.bill", "ledger.", "matching.", "provisions.", "possible.", "imports.", "shares.dividend", "reports.schedule", "reports.large"}},
	{name: "District manager", description: "Looks after the branches of a district", offices: coreapi.RoleOfficesBelow,
		see: []string{"field.rule", "field.visit.view", "limits.", "organisation.office", "organisation.employee", "organisation.holiday", "organisation.payment_type", "access.user", "access.session", "clients.number", "clients.rule", "products.product", "reports.report", "counter.rule", "remittances.rule", "collections."}, make: []string{"counter.unchecked"}, check: slices.Concat(atBranch, payments, atCounter, ofCash), both: []string{"field.phone", "field.cash.view", "field.cash.correct", "field.cash.pay", "clients.officer", "committee.", "complaints.complaint", "limits.limit", "limits.exception", "limits.block.save", "loans.loss", "recovery.", "deaths."}},
	{name: "Branch manager", description: "Looks after one branch", offices: coreapi.RoleOfficesBelow,
		see: []string{"field.rule", "field.visit.view", "limits.", "organisation.office", "organisation.employee", "organisation.holiday", "organisation.payment_type", "access.user", "access.session", "clients.number", "clients.rule", "products.calculator", "reports.report", "counter.rule", "remittances.rule"}, make: []string{"collections.sheet.save", "limits.limit", "limits.exception", "limits.special.save", "loans.loss", "counter.unchecked"}, check: slices.Concat(atBranch, payments, atCounter, ofCash), both: []string{"field.phone", "field.cash.view", "field.cash.correct", "field.cash.pay", "clients.officer", "committee.", "complaints.complaint", "recovery.loan", "recovery.contact", "recovery.letter", "recovery.decision", "recovery.court", "recovery.security", "deaths."}},
	{name: "Supervisor", description: "Checks the work of the counter", offices: coreapi.RoleOfficesOwn,
		see: []string{"field.cash.view", "limits.client", "limits.block", "limits.special", "organisation.office", "organisation.employee", "organisation.holiday", "organisation.payment_type", "clients.client", "accounts.account", "groups.", "counter.rule", "remittances.rule"}, make: []string{"collections.sheet.receive", "cash.drawer", "cash.vault", "counter.unchecked", "complaints.complaint.take", "complaints.complaint.answer"}, check: slices.Concat(payments, atCounter, []string{"cash.counter", "field.cash.correct", "field.cash.pay"})},
	{name: "Loan officer", description: "Looks after clients and their loans", offices: coreapi.RoleOfficesOwn,
		see: []string{"limits.client", "limits.block", "organisation.office", "organisation.currency", "organisation.employee", "organisation.holiday", "clients.number", "products.calculator", "committee."}, make: append(slices.Clone(atBranch), "loans.committee", "limits.special.save", "complaints.complaint.take", "complaints.complaint.answer", "recovery.contact", "recovery.letter", "collections.sheet.save", "deaths.case.record", "deaths.loan.decide", "field.cash", "field.visit")},
	{name: "Credit committee", description: "Decides about large loans, at least two persons together", offices: coreapi.RoleOfficesAll,
		see: []string{"organisation.office", "organisation.currency", "organisation.employee", "clients.client", "groups.", "collateral.", "products.calculator", "loans.", "committee.", "recovery."}, check: []string{"loans.committee", "recovery.decision"}},
	{name: "Teller", description: "Works at the counter", offices: coreapi.RoleOfficesOwn,
		see: []string{"limits.client", "organisation.office", "organisation.holiday", "organisation.payment_type", "clients.client", "accounts.account", "groups.", "remittances.rule"}, make: slices.Concat(payments, atCounter, []string{"devices.registration.block", "cash.counter", "complaints.complaint.take", "collections.sheet.receive"})},
}

// AddStartingRoles gives a new institution its roles and says which one is
// for administrators.
func (m *Module) addStartingRoles(ctx context.Context, tx pgx.Tx, c change.Record) (uuid.UUID, error) {
	var id uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT id FROM access.role WHERE name = $1), '00000000-0000-0000-0000-000000000000')`, administratorRole).Scan(&id); err != nil || id != uuid.Nil {
		return id, err
	}
	rows := m.catalogue.Rows()
	first := content{}
	add := func(s startingRole, rights map[action.Name]cell) (uuid.UUID, error) {
		id, err := uuid.NewV7()
		if err != nil {
			return id, err
		}
		_, err = m.SaveRole(ctx, tx, nil, c, id, coreapi.RoleInput{Name: s.name, Description: s.description, Offices: s.offices, Exports: s.exports, Status: coreapi.RoleInputStatusActive})
		first[id] = rights
		return id, err
	}
	for _, s := range startingRoles {
		has := func(list []string, name action.Name) bool {
			return slices.ContainsFunc(list, func(w string) bool {
				return w == "*" && !m.catalogue.IsSecret(name) || w == name.Record() || w == string(name) || strings.HasSuffix(w, ".") && strings.HasPrefix(string(name), w)
			})
		}
		rights := map[action.Name]cell{}
		for _, d := range rows {
			switch {
			case d.Kind != action.View && has(s.make, d.Name):
				rights[d.Name] = cell{Level: coreapi.RightLevelMake}
			case d.Kind != action.View && has(s.check, d.Name):
				rights[d.Name] = cell{Level: coreapi.RightLevelCheck}
			case d.Kind != action.View && has(s.both, d.Name):
				rights[d.Name] = cell{Level: coreapi.RightLevelBoth}
			case has(slices.Concat(s.see, s.make, s.check, s.both), d.Name):
				rights[d.Name] = cell{Level: coreapi.RightLevelSee}
			}
		}
		if _, err := add(s, rights); err != nil {
			return id, err
		}
	}
	every := map[action.Name]cell{}
	for _, d := range rows {
		if m.catalogue.IsSecret(d.Name) {
			continue
		}
		every[d.Name] = cell{Level: coreapi.RightLevelBoth}
		if d.Kind == action.View {
			every[d.Name] = cell{Level: coreapi.RightLevelSee}
		}
	}
	id, err := add(startingRole{name: administratorRole, description: "Gives roles and rights, and can do everything else", offices: coreapi.RoleOfficesAll, exports: true}, every)
	if err != nil {
		return id, err
	}
	_, err = m.rewrite(ctx, tx, nil, c, nil, func(now content) (content, error) {
		next := now.copy()
		for role, rights := range first {
			next[role] = rights
		}
		return next, nil
	})
	return id, err
}

// EmployeeLeft switches off the user of a member of staff who left.
func (m *Module) EmployeeLeft(ctx context.Context, tx pgx.Tx, c change.Record, employee uuid.UUID) error {
	r, err := readRules(ctx, tx)
	if err != nil {
		return err
	}
	a, known, err := one(ctx, tx, r.today(), `u.employee_id = $2 AND u.status = 'active'`, employee)
	if err != nil || !known {
		return err
	}
	if a.ID == c.Actor.ID {
		return errSelf
	}
	if err := mayTouch(ctx, tx, r.today(), c.Actor, a); err != nil {
		return err
	}
	if err := keepAdministrators(ctx, tx, r.today(), func() error {
		_, err := tx.Exec(ctx, `UPDATE access.user_account SET status = 'disabled', change_id = $2, version = version + 1 WHERE id = $1`, a.ID, c.ID)
		return err
	}); err != nil {
		return err
	}
	if err := endSessions(ctx, tx, a.ID, uuid.Nil, "disabled"); err != nil {
		return err
	}
	return done(ctx, tx, c, a, map[string]any{"username": a.Username, "status": "disabled", "why": "left the institution"})
}
