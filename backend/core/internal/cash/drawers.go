package cash

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// mostDrawers of one office, so that all of them fit on one page.
const mostDrawers = 100

type drawer struct {
	ID, Office uuid.UUID
	Name       string
	Note       *string
	Most       limits
	Status     coreapi.CashDrawerStatus
	Version    int
}

// limits is the most cash in each currency.
type limits map[string]string

func (l limits) of(currency money.Currency) (*money.Amount, error) {
	text, there := l[currency.Code()]
	if !there {
		return nil, nil
	}
	a, err := parse(text, currency)
	return &a, err
}

func (l limits) list() []coreapi.CashMost {
	out := []coreapi.CashMost{}
	for code, most := range l {
		out = append(out, coreapi.CashMost{Currency: code, Most: most})
	}
	slices.SortFunc(out, func(a, b coreapi.CashMost) int {
		if a.Currency < b.Currency {
			return -1
		}
		return 1
	})
	return out
}

func drawers(ctx context.Context, q database.Querier, rest string, args ...any) ([]drawer, error) {
	rows, err := q.Query(ctx, `SELECT id, office_id, name, note, most, status, version FROM cash.drawer `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[drawer])
}

func oneDrawer(ctx context.Context, q database.Querier, id uuid.UUID) (*drawer, error) {
	list, err := drawers(ctx, q, `WHERE id = $1`, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// Names gives the names of drawers among these keys.
func Names(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `SELECT id, name FROM cash.drawer WHERE id = ANY($1)`, ids)
}

func SaveDrawer(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.CashDrawerInput) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	in.Note = empty(in.Note)
	if err := record.Texts(map[string]*string{"name": &in.Name, "note": in.Note}); err != nil {
		return 0, err
	}
	most := limits{}
	for n, m := range in.Most {
		at := fmt.Sprintf("most.%d.", n)
		currency, err := organisation.ActiveCurrency(ctx, tx, at+"currency", m.Currency)
		if err != nil {
			return 0, err
		}
		a, err := money.Parse(m.Most, currency)
		if err != nil || !a.IsPositive() {
			return 0, httpapi.Wrong(at+"most", "amount_wrong", "write an amount above zero with the decimals of the currency")
		}
		if _, twice := most[m.Currency]; twice {
			return 0, httpapi.Wrong(at+"currency", "used_twice", "each currency counts once")
		}
		most[m.Currency] = a.String()
	}
	old, err := oneDrawer(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if old == nil {
		if err := organisation.OpenOffice(ctx, tx, "office_id", in.OfficeId); err != nil {
			return 0, err
		}
		var there int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM cash.drawer WHERE office_id = $1`, in.OfficeId).Scan(&there); err != nil {
			return 0, err
		}
		if there >= mostDrawers {
			return 0, httpapi.Wrong("name", "too_many", fmt.Sprintf("an office can have %d drawers", mostDrawers))
		}
	} else {
		if old.Office != in.OfficeId {
			return 0, httpapi.Wrong("office_id", "stays", "a drawer stays in its office")
		}
		if in.Status == coreapi.CashDrawerDisabled {
			if open, err := turns(ctx, tx, `t.drawer_id = $1 AND t.state = 'open' FOR SHARE OF t`, id); err != nil || len(open) > 0 {
				if err == nil {
					err = httpapi.Wrong("status", "drawer_in_use", "somebody works at this drawer now")
				}
				return 0, err
			}
		}
	}
	text, err := json.Marshal(most)
	if err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: DrawerRecord, ID: id, Office: in.OfficeId}, in.Version, byConstraint, func() (*map[string]any, error) {
		d, err := oneDrawer(ctx, tx, id)
		if err != nil || d == nil {
			return nil, err
		}
		values := map[string]any{"name": d.Name, "status": d.Status}
		if len(d.Most) > 0 {
			values["most_cash"] = d.Most
		}
		if d.Note != nil {
			values["note"] = *d.Note
		}
		return &values, nil
	}, func() error {
		return record.Write(ctx, tx, in.Version, `
			INSERT INTO cash.drawer (id, office_id, name, note, most, status, change_id, version) VALUES ($1, $2, $3, $4, $5, $6, $7, $8::integer + 1)`, `
			UPDATE cash.drawer SET name = $3, note = $4, most = $5, status = $6, change_id = $7, version = version + 1 WHERE id = $1 AND office_id = $2 AND version = $8`,
			id, in.OfficeId, in.Name, in.Note, string(text), in.Status, c.ID)
	})
}

type cashier struct {
	ID, Drawer, User uuid.UUID
	From, To         day.Date
	Note             *string
	Version          int
}

func cashiers(ctx context.Context, q database.Querier, rest string, args ...any) ([]cashier, error) {
	rows, err := q.Query(ctx, `SELECT id, drawer_id, user_id, starts_on, ends_on, note, version FROM cash.cashier `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[cashier])
}

// Assign gives somebody a drawer for some days. To take it back, the last day
// is set earlier.
func Assign(ctx context.Context, tx pgx.Tx, c change.Record, id, key uuid.UUID, in coreapi.CashierInput) (int, error) {
	if err := record.NewID(key, in.Version); err != nil {
		return 0, err
	}
	d, err := oneDrawer(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if d == nil {
		return 0, record.NotFound
	}
	in.Note = empty(in.Note)
	if err := record.Texts(map[string]*string{"note": in.Note}); err != nil {
		return 0, err
	}
	if in.EndsOn.Before(in.StartsOn) {
		return 0, httpapi.Wrong("ends_on", "date_order", "the last day is before the first")
	}
	if _, works, err := access.Works(ctx, tx, in.UserId); err != nil {
		return 0, err
	} else if !works && in.Version == 0 {
		return 0, httpapi.Wrong("user_id", "not_active", "this person cannot sign in")
	}
	one := func() (*cashier, error) {
		list, err := cashiers(ctx, tx, `WHERE id = $1 AND drawer_id = $2`, key, id)
		if err != nil || len(list) == 0 {
			return nil, err
		}
		return &list[0], nil
	}
	old, err := one()
	if err != nil {
		return 0, err
	}
	if old == nil {
		if d.Status != coreapi.CashDrawerActive {
			return 0, problem("drawer_disabled", "this drawer is switched off")
		}
		if in.EndsOn.Before(c.BusinessDate) {
			return 0, httpapi.Wrong("ends_on", "date_past", "this day is over")
		}
	} else if old.User != in.UserId {
		return 0, httpapi.Wrong("user_id", "stays", "the person stays; end these days and give the drawer to the other one")
	}
	twice, err := cashiers(ctx, tx, `WHERE drawer_id = $1 AND user_id = $2 AND id <> $3 AND starts_on <= $5 AND ends_on >= $4`, id, in.UserId, key, in.StartsOn, in.EndsOn)
	if err != nil {
		return 0, err
	}
	if len(twice) > 0 {
		return 0, httpapi.Wrong("starts_on", "cashier_twice", "this person has this drawer on some of these days already")
	}
	return record.Save(ctx, tx, c, audit.Line{Record: "cash.cashier", ID: key, Office: d.Office}, in.Version, byConstraint, func() (*map[string]any, error) {
		x, err := one()
		if err != nil || x == nil {
			return nil, err
		}
		values := map[string]any{"name": d.Name, "cashier": x.User, "starts_on": x.From, "ends_on": x.To}
		if x.Note != nil {
			values["note"] = *x.Note
		}
		return &values, nil
	}, func() error {
		return record.Write(ctx, tx, in.Version, `
			INSERT INTO cash.cashier (id, drawer_id, user_id, starts_on, ends_on, note, change_id, version) VALUES ($1, $2, $3, $4, $5, $6, $7, $8::integer + 1)`, `
			UPDATE cash.cashier SET starts_on = $4, ends_on = $5, note = $6, change_id = $7, version = version + 1 WHERE id = $1 AND drawer_id = $2 AND user_id = $3 AND version = $8`,
			key, id, in.UserId, in.StartsOn, in.EndsOn, in.Note, c.ID)
	})
}

// Drawers gives the drawers of an office with those who work there today.
func Drawers(ctx context.Context, q database.Querier, office uuid.UUID) (out coreapi.CashDrawerList, err error) {
	out.Items = []coreapi.CashDrawer{}
	if err := reach.Check(ctx, office); err != nil {
		return out, err
	}
	if _, out.Currencies, err = currencies(ctx, q); err != nil {
		return out, err
	}
	list, err := drawers(ctx, q, `WHERE office_id = $1 ORDER BY status, lower(name), id`, office)
	if err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	out.Items, err = fullDrawers(ctx, q, list, `AND $2::date BETWEEN starts_on AND ends_on`, today)
	return out, err
}

// Drawer gives one drawer with all its cashiers, the latest first.
func Drawer(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.CashDrawer, err error) {
	d, err := oneDrawer(ctx, q, id)
	if err != nil {
		return out, err
	}
	if d == nil {
		return out, record.NotFound
	}
	if err := reach.Check(ctx, d.Office); err != nil {
		return out, err
	}
	list, err := fullDrawers(ctx, q, []drawer{*d}, ``)
	if err != nil {
		return out, err
	}
	return list[0], nil
}

// latestCashiers are shown for one drawer. Older ones are in the audit trail.
const latestCashiers = `ORDER BY starts_on DESC, id DESC LIMIT 200`

func fullDrawers(ctx context.Context, q database.Querier, list []drawer, and string, args ...any) ([]coreapi.CashDrawer, error) {
	out, ids := []coreapi.CashDrawer{}, make([]uuid.UUID, len(list))
	for n, d := range list {
		ids[n] = d.ID
	}
	people, err := cashiers(ctx, q, `WHERE drawer_id = ANY($1) `+and+` `+latestCashiers, append([]any{ids}, args...)...)
	if err != nil {
		return nil, err
	}
	open, err := turns(ctx, q, `t.drawer_id = ANY($1) AND t.state = 'open'`, ids)
	if err != nil {
		return nil, err
	}
	full, err := fullTurns(ctx, q, open)
	if err != nil {
		return nil, err
	}
	var users, offices []uuid.UUID
	for _, p := range people {
		users = append(users, p.User)
	}
	for _, d := range list {
		offices = append(offices, d.Office)
	}
	names, err := access.Names(ctx, q, users)
	if err != nil {
		return nil, err
	}
	places, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	for _, d := range list {
		x := coreapi.CashDrawer{Id: d.ID, Version: d.Version, Office: coreapi.Named{Id: d.Office, Name: places[d.Office]}, Name: d.Name, Note: d.Note, Most: d.Most.list(), Status: d.Status, Cashiers: []coreapi.CashCashierRow{}}
		for _, p := range people {
			if p.Drawer == d.ID {
				x.Cashiers = append(x.Cashiers, coreapi.CashCashierRow{Id: p.ID, Version: p.Version, User: coreapi.Named{Id: p.User, Name: names[p.User]}, StartsOn: p.From, EndsOn: p.To, Note: p.Note})
			}
		}
		for n := range full {
			if full[n].Drawer.Id == d.ID {
				x.Turn = &full[n]
			}
		}
		out = append(out, x)
	}
	return out, nil
}
