package menus

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/forms"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/payments"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/program"
)

// viewer is who looks at a menu. What is nil is not known, and rules about it
// do not count. That is only so in a preview.
type viewer struct {
	language string
	today    day.Date
	level    *int
	country  *string
	offices  *[]uuid.UUID // the own one and those above it
	roles    *[]uuid.UUID
	kinds    *[]coreapi.AccountKind
	app      *string
	live     bool // screens that are not built yet are left out
}

// fits says whether all rules of an item count for somebody.
func (v viewer) fits(w *coreapi.MenuWho) bool {
	if w == nil {
		return true
	}
	return (w.Level == nil || v.level == nil || *v.level >= *w.Level) &&
		(w.Countries == nil || len(*w.Countries) == 0 || v.country == nil || slices.Contains(*w.Countries, *v.country)) &&
		among(w.Offices, v.offices) && among(w.Roles, v.roles) && among(w.AccountKinds, v.kinds) &&
		(w.From == nil || !v.today.Before(*w.From)) && (w.Until == nil || !w.Until.Before(v.today)) &&
		(w.OldestApp == nil || v.app == nil || !older(*v.app, *w.OldestApp))
}

func among[T comparable](rule, has *[]T) bool {
	return rule == nil || len(*rule) == 0 || has == nil || slices.ContainsFunc(*rule, func(x T) bool { return slices.Contains(*has, x) })
}

// older compares two versions of an app, such as 1.9 and 1.10.2. One that
// cannot be read is older than all.
func older(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for n := range max(len(x), len(y)) {
		var i, j int
		if n < len(x) {
			var err error
			if i, err = strconv.Atoi(x[n]); err != nil {
				return true
			}
		}
		if n < len(y) {
			j, _ = strconv.Atoi(y[n])
		}
		if i != j {
			return i < j
		}
	}
	return false
}

// looker prepares a menu for somebody, and asks for each partner only once.
type looker struct {
	ctx     context.Context
	q       database.Querier
	v       viewer
	main    string
	waiting map[string]bool // screens that are not built yet
	ready   map[string]bool
	refused []string
}

func look(ctx context.Context, q database.Querier, f first, v viewer, main string) *looker {
	l := &looker{ctx: ctx, q: q, v: v, main: main, waiting: map[string]bool{}, ready: map[string]bool{}, refused: []string{}}
	for _, s := range f.screens() {
		l.waiting[s.Screen] = s.Waits
	}
	return l
}

func (l *looker) list(items []coreapi.MenuItem) ([]coreapi.MenuShown, error) {
	out := []coreapi.MenuShown{}
	for _, x := range items {
		if !l.v.fits(x.Who) {
			each([]coreapi.MenuItem{x}, func(x coreapi.MenuItem) {
				if x.Screen != nil {
					l.refused = append(l.refused, *x.Screen)
				}
			})
			continue
		}
		if x.Screen != nil && l.v.live && l.waiting[*x.Screen] {
			continue
		}
		s := shownAs(x, l.v.language, l.main)
		if x.Items != nil {
			list, err := l.list(*x.Items)
			if err != nil {
				return nil, err
			}
			if len(list) == 0 {
				continue
			}
			s.Items = &list
		}
		if x.WhenOff != nil {
			ready, err := l.isReady(x)
			if err != nil {
				return nil, err
			}
			if !ready {
				if x.WhenOff.Hide {
					continue
				}
				why := forms.Text(*x.WhenOff.Texts, l.v.language, l.main)
				s.WhyOff = &why
			}
		}
		out = append(out, s)
	}
	return out, nil
}

func (l *looker) isReady(x coreapi.MenuItem) (bool, error) {
	partner, service := x.PartnerId, coreapi.ServiceBill
	if x.Service != nil {
		service = *x.Service
	}
	if x.FormId != nil {
		f, err := formOf(l.ctx, l.q, *x.FormId)
		if err != nil || f == nil {
			return false, err
		}
		partner = &f.Partner.Id
	}
	if partner == nil {
		return true, nil
	}
	key := partner.String() + string(service) + strconv.FormatBool(x.WhenOff.WhenLow)
	ready, known := l.ready[key]
	if !known {
		var err error
		if ready, err = payments.Ready(l.ctx, l.q, *partner, service, x.WhenOff.WhenLow); err != nil {
			return false, err
		}
		l.ready[key] = ready
	}
	return ready, nil
}

func shownAs(x coreapi.MenuItem, language, main string) coreapi.MenuShown {
	s := coreapi.MenuShown{Key: x.Key, Opens: x.Opens, Name: forms.Text(x.Names, language, main), Icon: x.Icon, Screen: x.Screen, FormId: x.FormId, Link: x.Link}
	if x.Help != nil && len(*x.Help) > 0 {
		help := forms.Text(*x.Help, language, main)
		s.Help = &help
	}
	return s
}

// plain is the whole menu in one language, without any rule.
func plain(items []coreapi.MenuItem, language, main string) []coreapi.MenuShown {
	out := []coreapi.MenuShown{}
	for _, x := range items {
		s := shownAs(x, language, main)
		if x.Items != nil {
			list := plain(*x.Items, language, main)
			s.Items = &list
		}
		out = append(out, s)
	}
	return out
}

func above(ctx context.Context, q database.Querier, office uuid.UUID) (*[]uuid.UUID, error) {
	list, err := organisation.OfficesAbove(ctx, q, office)
	list = append(list, office)
	return &list, err
}

// Preview shows a menu that is not published yet as somebody sees it.
func Preview(ctx context.Context, q database.Querier, menu coreapi.MenuName, in coreapi.MenuPreviewInput) (out coreapi.MenuPreview, err error) {
	f, err := find(menu)
	if err != nil {
		return out, err
	}
	if err := check(ctx, q, f, in.Items); err != nil {
		return out, err
	}
	_, main, _, err := organisation.Languages(ctx, q)
	if err != nil {
		return out, err
	}
	v := viewer{language: main, level: in.Level, country: in.Country, kinds: in.AccountKinds, app: in.App}
	if in.Language != nil {
		v.language = *in.Language
	}
	if in.OnDay != nil {
		v.today = *in.OnDay
	} else if v.today, err = organisation.BusinessDate(ctx, q); err != nil {
		return out, err
	}
	if in.RoleId != nil {
		v.roles = &[]uuid.UUID{*in.RoleId}
	}
	if in.OfficeId != nil {
		if v.offices, err = above(ctx, q, *in.OfficeId); err != nil {
			return out, err
		}
	}
	out.Pages = []page{}
	if out.Items, err = look(ctx, q, f, v, main).list(in.Items); err == nil && menu == coreapi.MenuUssd {
		out.Pages = pages(f.Name, out.Items, true)
	}
	return out, err
}

// Mine gives the menus of staff that were changed, as the one who asks sees
// them. Rights count besides: the portal leaves out what they do not allow.
func Mine(ctx context.Context, i *program.Institution, a *access.Module) (out coreapi.MyMenuList, err error) {
	out.Items = []coreapi.MyMenu{}
	now, err := counting(ctx, i.Pool)
	if err != nil || len(now) == 0 {
		return out, err
	}
	me, err := access.Asks(ctx)
	if err != nil {
		return out, err
	}
	_, main, _, err := organisation.Languages(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	v := viewer{language: me.Language, live: true, app: new(string)}
	if v.today, err = organisation.BusinessDate(ctx, i.Pool); err != nil {
		return out, err
	}
	if v.offices, err = above(ctx, i.Pool, me.Office); err != nil {
		return out, err
	}
	roles, err := a.OwnRoles(ctx, i)
	if err != nil {
		return out, err
	}
	v.roles = &roles
	for _, f := range firsts {
		s, there := now[f.Menu]
		if !there || f.For != coreapi.MenuForStaff {
			continue
		}
		l := look(ctx, i.Pool, f, v, main)
		items, err := l.list(s.Items)
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, coreapi.MyMenu{Menu: f.Menu, Number: s.Number, Items: items, Refused: l.refused})
	}
	return out, nil
}

// OfClient gives the menu of a channel as a client sees it. Without a change
// it is the one of the program itself.
func OfClient(ctx context.Context, i *program.Institution, client uuid.UUID, in inside.ClientMenu, app string) (out coreapi.MyMenu, err error) {
	f, err := find(coreapi.MenuName(in.Menu))
	if err != nil {
		return out, err
	}
	now, err := counting(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	_, main, _, err := organisation.Languages(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	items := f.items(main)
	if s, there := now[f.Menu]; there {
		items, out.Number = s.Items, s.Number
	}
	all, err := clients.Holders(ctx, i.Pool, []uuid.UUID{client})
	if err != nil {
		return out, err
	}
	c := all[client]
	if c.Citizenship == "" { // as in the risk rules: nobody wrote down another one
		if c.Citizenship, err = organisation.Home(ctx, i.Pool); err != nil {
			return out, err
		}
	}
	v := viewer{language: in.Language, level: &c.Level, country: &c.Citizenship, app: &app, live: true}
	if v.today, err = organisation.BusinessDate(ctx, i.Pool); err != nil {
		return out, err
	}
	if v.offices, err = above(ctx, i.Pool, c.Office); err != nil {
		return out, err
	}
	// Accounts that belong to somebody else as well are never in the app.
	own, err := accounts.KindsOf(ctx, i.Pool, client)
	if err != nil {
		return out, err
	}
	v.kinds = &own
	l := look(ctx, i.Pool, f, v, main)
	out.Menu = f.Menu
	if out.Items, err = l.list(items); err != nil {
		return out, err
	}
	out.Refused = l.refused
	return out, nil
}
