// Package menus keeps the menu of every portal and channel: what is in it, in
// which order, who sees it, and since when.
package menus

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/forms"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/gen/menus"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

// Record is the name of a menu in the audit trail.
const Record = "menus.menu"

func Actions() []action.Definition {
	see := []action.Name{"organisation.office.view", "organisation.country.view", "partners.partner.view", "menus.form.view"}
	return []action.Definition{
		{Name: "menus.menu.view", Kind: action.View, Text: "See the menus of all portals and channels", Needs: see},
		{Name: "menus.menu.save", Kind: action.Change, Text: "Publish a menu of a portal or channel", Needs: append(see, "menus.menu.view")},
	}
}

// first is a menu as the program itself has it.
type first struct {
	Menu     coreapi.MenuName `json:"menu"`
	Name     string           `json:"name"`
	For      coreapi.MenuFor  `json:"for"`
	Portal   string           `json:"portal"`
	Sections []struct {
		Name  string `json:"name"`
		Icon  string `json:"icon"`
		Pages []struct {
			Screen string `json:"screen"`
			Name   string `json:"name"`
			Icon   string `json:"icon"`
			Waits  string `json:"waits"`
		} `json:"pages"`
	} `json:"sections"`
}

var firsts = func() (list []first) {
	if err := json.Unmarshal(menus.Content, &list); err != nil {
		panic(err)
	}
	return list
}()

func find(menu coreapi.MenuName) (first, error) {
	n := slices.IndexFunc(firsts, func(f first) bool { return f.Menu == menu })
	if n < 0 {
		return first{}, record.NotFound
	}
	return firsts[n], nil
}

// ID is the key of a menu for requests and the audit trail.
func ID(menu coreapi.MenuName) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("binas menu "+string(menu)))
}

// slug makes a key out of a name or the address of a page.
func slug(text string) string {
	return strings.Trim(strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, strings.ToLower(text)), "-")
}

func (f first) items(main string) []coreapi.MenuItem {
	out := []coreapi.MenuItem{}
	for _, s := range f.Sections {
		pages := []coreapi.MenuItem{}
		for _, p := range s.Pages {
			icon := p.Icon
			if icon == "" {
				icon = s.Icon
			}
			pages = append(pages, coreapi.MenuItem{Key: slug(p.Screen), Opens: coreapi.OpensScreen, Names: coreapi.MenuTexts{main: p.Name}, Icon: icon, Screen: &p.Screen})
		}
		if f.Menu == coreapi.MenuUssd { // a short menu begins with the choices at once
			out = append(out, pages...)
			continue
		}
		out = append(out, coreapi.MenuItem{Key: "group-" + slug(s.Name), Opens: coreapi.OpensGroup, Names: coreapi.MenuTexts{main: s.Name}, Icon: s.Icon, Items: &pages})
	}
	return out
}

func (f first) screens() []coreapi.MenuScreen {
	out := []coreapi.MenuScreen{}
	for _, s := range f.Sections {
		for _, p := range s.Pages {
			icon := p.Icon
			if icon == "" {
				icon = s.Icon
			}
			out = append(out, coreapi.MenuScreen{Screen: p.Screen, Name: p.Name, Group: s.Name, Icon: icon, Waits: p.Waits != ""})
		}
	}
	return out
}

// each goes through all items, those of groups too.
func each(items []coreapi.MenuItem, do func(coreapi.MenuItem)) {
	for _, x := range items {
		do(x)
		if x.Items != nil {
			each(*x.Items, do)
		}
	}
}

// saved is a version as it is kept.
type saved struct {
	Number   int                `json:"number"`
	StartsAt time.Time          `json:"starts_at"`
	Note     string             `json:"note"`
	Items    []coreapi.MenuItem `json:"items"`
	madeAt   time.Time
	menu     coreapi.MenuName
}

func read(ctx context.Context, q database.Querier, rest string, args ...any) ([]saved, error) {
	rows, err := q.Query(ctx, `SELECT v.menu, v.number, v.starts_at, v.note, v.made_at, v.content FROM menus.version v `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (s saved, err error) {
		var content []byte
		if err := r.Scan(&s.menu, &s.Number, &s.StartsAt, &s.Note, &s.madeAt, &content); err != nil {
			return s, err
		}
		return s, json.Unmarshal(content, &s.Items)
	})
}

// counting gives the version of each menu that counts now.
func counting(ctx context.Context, q database.Querier) (map[coreapi.MenuName]saved, error) {
	list, err := read(ctx, q, `WHERE v.number = (SELECT max(n.number) FROM menus.version n WHERE n.menu = v.menu AND n.starts_at <= now())`)
	out := map[coreapi.MenuName]saved{}
	for _, s := range list {
		out[s.menu] = s
	}
	return out, err
}

// languages are those in which a menu is shown, the main one first.
func languages(ctx context.Context, q database.Querier, f first) (all []coreapi.Language, main string, shown []coreapi.MenuLanguage, err error) {
	all, main, _, err = organisation.Languages(ctx, q)
	if err != nil {
		return nil, "", nil, err
	}
	for _, l := range all {
		x := coreapi.MenuLanguage{Language: l.Code, Name: l.Name}
		switch {
		case l.Code == main:
			shown = append([]coreapi.MenuLanguage{x}, shown...)
		case f.For == coreapi.MenuForStaff && l.Staff, f.For == coreapi.MenuForClients && l.ClientApp:
			shown = append(shown, x)
		}
	}
	return all, main, shown, nil
}

func version(s saved, now int) coreapi.MenuVersion {
	return coreapi.MenuVersion{Number: s.Number, StartsAt: s.StartsAt, Note: s.Note, MadeAt: s.madeAt, Now: s.Number == now}
}

func brief(f first, items []coreapi.MenuItem, now *saved, next *saved) coreapi.Menu {
	out := coreapi.Menu{Menu: f.Menu, Name: f.Name, For: f.For}
	used := map[string]bool{}
	each(items, func(x coreapi.MenuItem) {
		if x.Opens == coreapi.OpensGroup {
			out.Groups++
			return
		}
		out.Pages++
		if x.Screen != nil {
			used[*x.Screen] = true
		}
	})
	out.NotUsed = len(f.screens()) - len(used)
	if now != nil {
		out.Number, out.Since = now.Number, &now.StartsAt
	}
	if next != nil {
		v := version(*next, 0)
		out.Next = &v
	}
	return out
}

// next gives the version that begins next: one that is newer than the one that
// counts. An older one that was planned never counts any more.
func next(list []saved, now int) *saved {
	var found *saved
	for _, s := range list {
		if s.Number > now && s.StartsAt.After(time.Now()) && (found == nil || s.StartsAt.Before(found.StartsAt) || s.StartsAt.Equal(found.StartsAt) && s.Number > found.Number) {
			found = &s
		}
	}
	return found
}

func List(ctx context.Context, q database.Querier) ([]coreapi.Menu, error) {
	now, err := counting(ctx, q)
	if err != nil {
		return nil, err
	}
	later, err := read(ctx, q, `WHERE v.starts_at > now()`)
	if err != nil {
		return nil, err
	}
	out := []coreapi.Menu{}
	for _, f := range firsts {
		var is *saved
		items := f.items("en")
		if s, there := now[f.Menu]; there {
			is, items = &s, s.Items
		}
		number := 0
		if is != nil {
			number = is.Number
		}
		planned := slices.DeleteFunc(slices.Clone(later), func(s saved) bool { return s.menu != f.Menu })
		out = append(out, brief(f, items, is, next(planned, number)))
	}
	return out, nil
}

// Full gives a menu with the items of one version.
func Full(ctx context.Context, q database.Querier, menu coreapi.MenuName, number *int) (out coreapi.MenuFull, err error) {
	f, err := find(menu)
	if err != nil {
		return out, err
	}
	_, main, shown, err := languages(ctx, q, f)
	if err != nil {
		return out, err
	}
	all, err := read(ctx, q, `WHERE v.menu = $1 ORDER BY v.number DESC`, menu)
	if err != nil {
		return out, err
	}
	var now *saved
	for _, s := range all {
		if now == nil && !s.StartsAt.After(time.Now()) {
			now = &s
		}
	}
	if len(all) > 0 {
		out.Newest = all[0].Number
	}
	items, count := f.items(main), 0
	if now != nil {
		items, count = now.Items, now.Number
	}
	out.Menu = brief(f, items, now, next(all, count))
	if out.Number, out.Items = count, items; number != nil {
		out.Number = *number
		if out.Items = f.items(main); *number > 0 {
			n := slices.IndexFunc(all, func(s saved) bool { return s.Number == *number })
			if n < 0 {
				return out, record.NotFound
			}
			out.Items = all[n].Items
		}
	}
	out.Versions = []coreapi.MenuVersion{}
	for _, s := range all {
		out.Versions = append(out.Versions, version(s, count))
	}
	out.Screens, out.Languages, out.Roles = f.screens(), shown, []coreapi.Named{}
	if f.For == coreapi.MenuForStaff {
		if out.Roles, err = access.ActiveRoles(ctx, q); err != nil {
			return out, err
		}
	}
	out.NotTranslated = missing(out.Items, shown)
	return out, nil
}

// untranslated is an item without a name in some language.
type untranslated = struct {
	Key       string   `json:"key"`
	Languages []string `json:"languages"`
	Name      string   `json:"name"`
}

func missing(items []coreapi.MenuItem, shown []coreapi.MenuLanguage) []untranslated {
	out := []untranslated{}
	each(items, func(x coreapi.MenuItem) {
		var in []string
		for _, l := range shown[1:] {
			if x.Names[l.Language] == "" {
				in = append(in, l.Name)
			}
		}
		if in != nil {
			out = append(out, untranslated{Key: x.Key, Name: x.Names[shown[0].Language], Languages: in})
		}
	})
	return out
}

// Save publishes a new version. Older ones stay as they are.
func Save(ctx context.Context, tx pgx.Tx, c change.Record, menu coreapi.MenuName, in coreapi.MenuInput) (int, error) {
	f, err := find(menu)
	if err != nil {
		return 0, err
	}
	if err := record.Texts(map[string]*string{"note": &in.Note}); err != nil {
		return 0, err
	}
	if err := check(ctx, tx, f, in.Items); err != nil {
		return 0, err
	}
	content, err := json.Marshal(in.Items)
	if err != nil {
		return 0, err
	}
	// Two who change the same menu wait for each other.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "menu "+string(menu)); err != nil {
		return 0, err
	}
	var newest int
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(number), 0) FROM menus.version WHERE menu = $1`, menu).Scan(&newest); err != nil {
		return 0, err
	}
	if newest != in.Number {
		return 0, record.Changed
	}
	now := in.Number
	return record.Save(ctx, tx, c, audit.Line{Record: Record, ID: ID(menu)}, in.Number, nil, func() (*saved, error) {
		list, err := read(ctx, tx, `WHERE v.menu = $1 AND v.number = $2`, menu, now)
		if err != nil || len(list) == 0 {
			return nil, err
		}
		return &list[0], nil
	}, func() error {
		now++
		// A time that passed while the request waited means at once.
		_, err := tx.Exec(ctx, `INSERT INTO menus.version (menu, number, starts_at, note, content, change_id) VALUES ($1, $2, greatest(now(), coalesce($3, now())), $4, $5, $6)`,
			menu, now, in.StartsAt, in.Note, content, c.ID)
		return err
	})
}

// Names gives the names of the menus among these keys.
func Names(_ context.Context, _ database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	out := map[uuid.UUID]string{}
	for _, f := range firsts {
		if id := ID(f.Menu); slices.Contains(ids, id) {
			out[id] = f.Name
		}
	}
	return out, nil
}

// Using says which menus open each form now.
func Using(ctx context.Context, q database.Querier) (map[uuid.UUID][]coreapi.MenuName, error) {
	now, err := counting(ctx, q)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]coreapi.MenuName{}
	for _, f := range firsts {
		each(now[f.Menu].Items, func(x coreapi.MenuItem) {
			if x.FormId != nil && !slices.Contains(out[*x.FormId], f.Menu) {
				out[*x.FormId] = append(out[*x.FormId], f.Menu)
			}
		})
	}
	return out, nil
}

func wrong(field, code, message string) error { return httpapi.Wrong(field, code, message) }

func formOf(ctx context.Context, q database.Querier, id uuid.UUID) (*coreapi.MenuForm, error) {
	f, err := forms.Get(ctx, q, id)
	if errors.Is(err, record.NotFound) || err == nil && !f.Active {
		return nil, nil
	}
	return &f, err
}
