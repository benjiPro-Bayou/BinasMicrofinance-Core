package menus

import (
	"context"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/google/uuid"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/forms"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
)

// What the pages of a portal can show beside each other.
const (
	groupsMost  = 8
	tabsMost    = 12
	choicesMost = 9 // of a simple phone: one digit, and 0 for back
)

// ownPage leads to the one where menus are changed. It always stays for everybody with the
// right, so that a mistake can be put right.
const ownPage = "/administration/all-system"

// takesForms: channels in which a bill can be paid.
var takesForms = []coreapi.MenuName{coreapi.MenuTeller, coreapi.MenuClientApp, coreapi.MenuOnlineBanking, coreapi.MenuUssd}

type checker struct {
	ctx       context.Context
	q         database.Querier
	f         first
	languages []coreapi.Language
	main      string
	keys      map[string]bool
	screens   map[string]bool
	own       bool // the page of the menus is there for everybody
	offices   []uuid.UUID
	roles     []uuid.UUID
}

// check looks at a menu before it is published. Problems name the item by its
// place, such as items.0.items.2.link.
func check(ctx context.Context, q database.Querier, f first, items []coreapi.MenuItem) error {
	all, main, shown, err := languages(ctx, q, f)
	if err != nil {
		return err
	}
	c := checker{ctx: ctx, q: q, f: f, languages: all, main: main, keys: map[string]bool{}, screens: map[string]bool{}}
	if len(items) == 0 {
		return wrong("items", "field_missing", "a menu needs something in it")
	}
	if err := c.list(items, "items", 1, true); err != nil {
		return err
	}
	if f.Menu == coreapi.MenuAdministration && !c.own {
		return wrong("items", "menu_own_page", "the page for menus stays in this menu for everybody, or nobody could change it back")
	}
	offices, err := organisation.OfficeNames(ctx, q, c.offices)
	if err != nil {
		return err
	}
	for _, id := range c.offices {
		if offices[id] == "" {
			return wrong("items", "office_unknown", "there is no such office")
		}
	}
	roles, err := access.RecordNames(ctx, q, c.roles)
	if err != nil {
		return err
	}
	for _, id := range c.roles {
		if roles[id] == "" {
			return wrong("items", "role_unknown", "there is no such role")
		}
	}
	if f.Menu == coreapi.MenuUssd {
		for _, l := range shown {
			for _, p := range pages(f.Name, plain(items, l.Language, main), true) {
				if p.Length > p.Most {
					return wrong("items", "menu_too_long", "in "+l.Name+" the page "+p.Name+" has "+strconv.Itoa(p.Length)+" signs, and "+strconv.Itoa(p.Most)+" fit")
				}
			}
		}
	}
	return nil
}

func (c *checker) list(items []coreapi.MenuItem, place string, depth int, everybody bool) error {
	deepest := 2
	if c.f.Menu == coreapi.MenuUssd {
		deepest = 4
	}
	if c.f.Portal != "" && depth == 1 && len(items) > groupsMost {
		return wrong(place, "menu_too_many", "a portal has room for "+strconv.Itoa(groupsMost)+" groups")
	}
	if c.f.Portal != "" && depth == 2 && len(items) > tabsMost {
		return wrong(place, "menu_too_many", "a group has room for "+strconv.Itoa(tabsMost)+" pages")
	}
	if c.f.Menu == coreapi.MenuUssd && len(items) > choicesMost {
		return wrong(place, "menu_too_many", "nine choices fit on a page")
	}
	for n := range items {
		x := &items[n]
		at := func(name string) string { return place + "." + strconv.Itoa(n) + "." + name }
		if c.keys[x.Key] {
			return wrong(at("key"), "menu_key_twice", "two items have the same key")
		}
		c.keys[x.Key] = true
		if err := forms.CheckTexts(&x.Names, at("names"), c.languages, c.main, true); err != nil {
			return err
		}
		for _, text := range x.Names {
			if len([]rune(text)) > 40 {
				return wrong(at("names"), "menu_name_long", "a name has at most 40 signs")
			}
		}
		if x.Help != nil {
			if err := forms.CheckTexts(x.Help, at("help"), c.languages, c.main, false); err != nil {
				return err
			}
		}
		if err := c.who(x.Who, at); err != nil {
			return err
		}
		if err := c.opens(x, at, depth, deepest, everybody && (x.Who == nil || *x.Who == coreapi.MenuWho{})); err != nil {
			return err
		}
	}
	return nil
}

// opens looks at what an item opens, and that nothing else is said with it.
func (c *checker) opens(x *coreapi.MenuItem, at func(string) string, depth, deepest int, everybody bool) error {
	if x.Opens != coreapi.OpensGroup && x.Items != nil || x.Opens != coreapi.OpensScreen && x.Screen != nil || x.Opens != coreapi.OpensForm && x.FormId != nil || x.Opens != coreapi.OpensLink && x.Link != nil {
		return wrong(at("opens"), "menu_opens", "an item opens one thing only")
	}
	if c.f.Portal != "" && (depth == 1) != (x.Opens == coreapi.OpensGroup) {
		return wrong(at("opens"), "menu_group_here", "a portal has groups, and each group has pages")
	}
	switch x.Opens {
	case coreapi.OpensGroup:
		if depth >= deepest {
			return wrong(at("opens"), "menu_too_deep", "a group cannot stand here")
		}
		if x.Items == nil || len(*x.Items) == 0 {
			return wrong(at("items"), "field_missing", "this group is empty")
		}
		if x.PartnerId != nil {
			return wrong(at("partner_id"), "menu_opens", "a group does not depend on a partner")
		}
		return c.list(*x.Items, at("items"), depth+1, everybody)
	case coreapi.OpensScreen:
		if x.Screen == nil || !slices.ContainsFunc(c.f.screens(), func(s coreapi.MenuScreen) bool { return s.Screen == *x.Screen }) {
			return wrong(at("screen"), "menu_screen_unknown", "there is no such screen here")
		}
		if c.screens[*x.Screen] {
			return wrong(at("screen"), "menu_screen_twice", "this screen is in the menu already")
		}
		c.screens[*x.Screen] = true
		c.own = c.own || *x.Screen == ownPage && everybody && x.PartnerId == nil
	case coreapi.OpensForm:
		if !slices.Contains(takesForms, c.f.Menu) {
			return wrong(at("opens"), "menu_form_here", "no bills are paid in this portal")
		}
		if x.PartnerId != nil || x.Service != nil {
			return wrong(at("partner_id"), "menu_opens", "a form belongs to its own partner")
		}
		var f *coreapi.MenuForm
		if x.FormId != nil {
			var err error
			if f, err = formOf(c.ctx, c.q, *x.FormId); err != nil {
				return err
			}
		}
		if f == nil {
			return wrong(at("form_id"), "menu_form_unknown", "there is no such form, or it is not in use")
		}
	case coreapi.OpensLink:
		if c.f.Menu == coreapi.MenuUssd {
			return wrong(at("opens"), "menu_link_here", "a simple phone opens no links")
		}
		if x.Link == nil || !safe(*x.Link) {
			return wrong(at("link"), "link_wrong", "a link begins with https:// and the name of a website")
		}
	default:
		return wrong(at("opens"), "not_in_list", "this is not one of the choices")
	}
	return c.off(x, at)
}

// off looks at the partner on which an item depends.
func (c *checker) off(x *coreapi.MenuItem, at func(string) string) error {
	if x.PartnerId != nil {
		if x.Service == nil || !x.Service.Valid() {
			return wrong(at("service"), "field_missing", "which service of the partner does this need?")
		}
		names, err := partners.Names(c.ctx, c.q, []uuid.UUID{*x.PartnerId})
		if err != nil {
			return err
		}
		if names[*x.PartnerId] == "" {
			return wrong(at("partner_id"), "partner_unknown", "there is no such partner")
		}
	}
	if x.PartnerId == nil && x.Opens != coreapi.OpensForm {
		if x.WhenOff != nil || x.Service != nil {
			return wrong(at("when_off"), "menu_opens", "this item depends on no partner")
		}
		return nil
	}
	if x.WhenOff == nil {
		return wrong(at("when_off"), "field_missing", "say what happens while the service is not available")
	}
	if x.WhenOff.Hide {
		return nil
	}
	if x.WhenOff.Texts == nil {
		return wrong(at("when_off"), "field_missing", "write what people read while the service is not available")
	}
	return forms.CheckTexts(x.WhenOff.Texts, at("when_off"), c.languages, c.main, true)
}

func (c *checker) who(w *coreapi.MenuWho, at func(string) string) error {
	if w == nil {
		return nil
	}
	here := wrong(at("who"), "menu_who_here", "this rule does not fit the people who use this menu")
	staff := c.f.For == coreapi.MenuForStaff
	if staff && (w.Level != nil || w.Countries != nil || w.AccountKinds != nil) || !staff && w.Roles != nil {
		return here
	}
	if w.OldestApp != nil && c.f.Menu != coreapi.MenuClientApp && c.f.Menu != coreapi.MenuFieldApp {
		return here
	}
	if w.From != nil && w.Until != nil && w.Until.Before(*w.From) {
		return wrong(at("who"), "dates_wrong", "the last day comes before the first")
	}
	if w.Offices != nil {
		c.offices = append(c.offices, *w.Offices...)
	}
	if w.Roles != nil {
		c.roles = append(c.roles, *w.Roles...)
	}
	return nil
}

// safe: an address in the open internet, without a name and password in it.
func safe(link string) bool {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" || u.User != nil || strings.ContainsAny(link, " \\\"<>") {
		return false
	}
	host := u.Hostname()
	return strings.Contains(strings.Trim(host, "."), ".") && net.ParseIP(host) == nil && u.Port() == ""
}

// The signs that a simple phone counts once, and those that count twice.
const (
	simple = "@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !\"#¤%&'()*+,-./0123456789:;<=>?¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà"
	double = "^{}\\[~]|€"
)

// size counts the signs of a text for a simple phone, and how many fit: fewer
// as soon as there is one letter that is not a simple one.
func size(text string) (length, most int) {
	for _, r := range text {
		switch {
		case strings.ContainsRune(simple, r):
			length++
		case strings.ContainsRune(double, r):
			length += 2
		default:
			return len(utf16.Encode([]rune(text))), 70
		}
	}
	return length, 160
}

// page is what a simple phone shows at once.
type page = struct {
	Length int    `json:"length"`
	Most   int    `json:"most"`
	Name   string `json:"name"`
	Text   string `json:"text"`
}

// pages writes a menu out as a simple phone shows it.
func pages(name string, items []coreapi.MenuShown, top bool) []page {
	lines := []string{name}
	for n, x := range items {
		lines = append(lines, strconv.Itoa(n+1)+". "+x.Name)
	}
	if !top {
		lines = append(lines, "0. ..")
	}
	p := page{Name: name, Text: strings.Join(lines, "\n")}
	p.Length, p.Most = size(p.Text)
	out := []page{p}
	for _, x := range items {
		if x.Items != nil {
			out = append(out, pages(x.Name, *x.Items, false)...)
		}
	}
	return out
}
