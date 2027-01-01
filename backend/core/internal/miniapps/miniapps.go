// Package miniapps knows the apps of other companies that open inside the
// client app. They are made elsewhere. What a client does in one of them, this
// program never sees; it only takes payments for it, on our own screen.
package miniapps

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/forms"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// Record is how the audit trail calls a mini app.
const Record = "miniapps.app"

// Shares is how the audit trail calls the yes or no of a client.
const Shares action.Name = "miniapps.own.share"

// ticketFor is how long the company has to ask who opened its page.
const ticketFor = 5 * time.Minute

func Actions() []action.Definition {
	needs := []action.Name{"miniapps.app.view", "partners.partner.view", "menus.menu.view"}
	return []action.Definition{
		{Name: "miniapps.app.view", Kind: action.View, Text: "See the mini apps of other companies"},
		{Name: "miniapps.app.save", Kind: action.Change, Text: "Add or change a mini app of another company", Needs: needs},
		{Name: Shares, Kind: action.Guest, Text: "A client says what a mini app may know"},
		{Name: "miniapps.app.stop", Kind: action.Change, Check: action.Afterwards, Text: "Turn a mini app off at once", Needs: []action.Name{"miniapps.app.view"}},
	}
}

var (
	ErrClosed = httpapi.Problem{Status: http.StatusConflict, Code: "mini_app_closed", Message: "this mini app is switched off"}
	errAsk    = httpapi.Problem{Status: http.StatusConflict, Code: "mini_app_asks", Message: "say first what the company may know"}
	errTicket = inside.Refusal{Status: http.StatusNotFound, Code: "ticket_unknown", Message: "this ticket is over, or it was made for another company"}
)

func read(ctx context.Context, q database.Querier, rest string, args ...any) ([]coreapi.MiniApp, error) {
	rows, err := q.Query(ctx, `SELECT id, version, partner_id, names, texts, icon, address, category, asks, position, active, stopped_why, (SELECT count(*) FROM miniapps.person p WHERE p.app_id = a.id) FROM miniapps.app a `+rest+` ORDER BY position, id`, args...)
	if err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x coreapi.MiniApp, err error) {
		err = r.Scan(&x.Id, &x.Version, &x.Partner.Id, &x.Names, &x.Texts, &x.Icon, &x.Address, &x.Category, &x.Asks, &x.Position, &x.Active, &x.StoppedWhy, &x.Clients)
		ids = append(ids, x.Partner.Id)
		return x, err
	})
	if err != nil {
		return nil, err
	}
	names, err := partners.Names(ctx, q, ids)
	for n := range list {
		list[n].Partner.Name = names[list[n].Partner.Id]
	}
	return list, err
}

func one(ctx context.Context, q database.Querier, rest string, id uuid.UUID) (*coreapi.MiniApp, error) {
	list, err := read(ctx, q, `WHERE id = $1`+rest, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

func List(ctx context.Context, q database.Querier) ([]coreapi.MiniApp, error) {
	return read(ctx, q, "")
}

func Names(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	_, main, _, err := organisation.Languages(ctx, q)
	if err != nil {
		return nil, err
	}
	list, err := read(ctx, q, `WHERE id = ANY($1)`, ids)
	out := map[uuid.UUID]string{}
	for _, x := range list {
		out[x.Id] = x.Names[main]
	}
	return out, err
}

// place looks at the address of a page. Beside the live environment a page may
// also run on the same machine, so that it can be tried.
func place(text string, live bool) bool {
	u, err := url.Parse(text)
	if err != nil || u.User != nil || u.Fragment != "" || strings.ContainsAny(text, " \\\"<>") {
		return false
	}
	host := u.Hostname()
	if !live && u.Scheme == "http" && (host == "localhost" || host == "127.0.0.1") {
		return true
	}
	return u.Scheme == "https" && strings.Contains(strings.Trim(host, "."), ".") && net.ParseIP(host) == nil
}

var byConstraint = map[string]error{"app_pkey": record.Changed}

func Save(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.MiniAppInput, live bool) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	languages, main, _, err := organisation.Languages(ctx, tx)
	if err != nil {
		return 0, err
	}
	if err := errors.Join(forms.CheckTexts(&in.Names, "names", languages, main, true), forms.CheckTexts(&in.Texts, "texts", languages, main, false)); err != nil {
		return 0, err
	}
	for _, name := range in.Names {
		if len([]rune(name)) > 30 {
			return 0, httpapi.Wrong("names", "text_long", "a name has at most 30 signs, so that it fits under its picture")
		}
	}
	if !place(in.Address, live) {
		return 0, httpapi.Wrong("address", "address_wrong", "write an address that begins with https:// and has the name of a server")
	}
	slices.Sort(in.Asks)
	in.Asks = slices.Compact(in.Asks)
	w, err := partners.Newest(ctx, tx, in.PartnerId)
	if errors.Is(err, record.NotFound) {
		return 0, httpapi.Wrong("partner_id", "partner_unknown", "there is no such partner")
	}
	if err != nil {
		return 0, err
	}
	if b := w.Settings.Bills; b == nil || b.Arrives != coreapi.BillsOrder || partners.Service(w.Settings, coreapi.ServiceBill) == nil {
		return 0, httpapi.Wrong("partner_id", "mini_app_orders", "the settings of "+w.Partner.Name+" do not say yet that it sends orders")
	}
	return record.Save(ctx, tx, c, audit.Line{Record: Record, ID: id}, in.Version, byConstraint,
		func() (*coreapi.MiniApp, error) { return one(ctx, tx, "", id) }, func() error {
			return record.Write(ctx, tx, in.Version, `
				INSERT INTO miniapps.app (id, partner_id, names, texts, icon, address, category, asks, position, active, change_id, version) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12 + 1)`, `
				UPDATE miniapps.app SET partner_id = $2, names = $3, texts = $4, icon = $5, address = $6, category = $7, asks = $8, position = $9, active = $10, stopped_why = CASE WHEN $10 THEN NULL ELSE stopped_why END, change_id = $11, version = version + 1 WHERE id = $1 AND version = $12`,
				id, in.PartnerId, in.Names, in.Texts, in.Icon, in.Address, in.Category, in.Asks, in.Position, in.Active, c.ID)
		})
}

// Stop turns a mini app off at once. Only a second person can turn it on again.
func Stop(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, reason string) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &reason}); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `SELECT FROM miniapps.app WHERE id = $1 FOR UPDATE`, id); err != nil {
		return 0, err
	}
	x, err := one(ctx, tx, "", id)
	if err != nil {
		return 0, err
	}
	if x == nil {
		return 0, record.NotFound
	}
	if !x.Active {
		return 0, ErrClosed
	}
	return record.Save(ctx, tx, c, audit.Line{Record: Record, ID: id}, x.Version, byConstraint,
		func() (*coreapi.MiniApp, error) { return one(ctx, tx, "", id) }, func() error {
			_, err := tx.Exec(ctx, `UPDATE miniapps.app SET active = false, stopped_why = $2, change_id = $3, version = version + 1 WHERE id = $1`, id, reason, c.ID)
			return err
		})
}

// isOpen says whether money can go to the company now.
func isOpen(ctx context.Context, q database.Querier, x coreapi.MiniApp) (bool, error) {
	w, err := partners.Of(ctx, q, x.Partner.Id, 0)
	var p httpapi.Problem
	if errors.As(err, &p) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return false, err
	}
	s := partners.Service(w.Settings, coreapi.ServiceBill)
	return s != nil && slices.Contains(s.Channels, coreapi.ChannelApp) && w.Open(coreapi.ServiceBill, today) == nil, nil
}

// Open finds a mini app that is on.
func Open(ctx context.Context, q database.Querier, id uuid.UUID) (x coreapi.MiniApp, err error) {
	found, err := one(ctx, q, ` AND active`, id)
	if err != nil {
		return x, err
	}
	if found == nil {
		return x, ErrClosed
	}
	there, err := isOpen(ctx, q, *found)
	if err == nil && !there {
		err = ErrClosed
	}
	return *found, err
}

type person struct {
	asked, shares []clientapi.MiniAppAsk
}

// decided: the client was asked for all that the company wants now.
func (p *person) decided(asks []coreapi.MiniAppAsk) bool {
	for _, a := range asks {
		if p == nil || !slices.Contains(p.asked, clientapi.MiniAppAsk(a)) {
			return false
		}
	}
	return true
}

// Shown gives a client the mini apps, in its language.
func Shown(ctx context.Context, q database.Querier, client uuid.UUID, language string) (out clientapi.MiniApps, err error) {
	out.Items = []clientapi.MiniApp{}
	list, err := read(ctx, q, `WHERE active`)
	if err != nil {
		return out, err
	}
	_, main, _, err := organisation.Languages(ctx, q)
	if err != nil {
		return out, err
	}
	rows, err := q.Query(ctx, `SELECT app_id, asked, shares FROM miniapps.person WHERE client_id = $1`, client)
	if err != nil {
		return out, err
	}
	known := map[uuid.UUID]*person{}
	var id uuid.UUID
	var p person
	if _, err := pgx.ForEachRow(rows, []any{&id, &p.asked, &p.shares}, func() error {
		x := p
		known[id] = &x
		p = person{}
		return nil
	}); err != nil {
		return out, err
	}
	for _, x := range list {
		there, err := isOpen(ctx, q, x)
		if err != nil {
			return out, err
		}
		if !there {
			continue
		}
		words := func(t coreapi.MenuTexts) string {
			if t[language] != "" {
				return t[language]
			}
			return t[main]
		}
		y := clientapi.MiniApp{Id: x.Id, Name: words(x.Names), Icon: x.Icon, Company: x.Partner.Name, Asks: []clientapi.MiniAppAsk{}, Shares: []clientapi.MiniAppAsk{}, Decided: known[x.Id].decided(x.Asks)}
		if text := words(x.Texts); text != "" {
			y.Text = &text
		}
		for _, a := range x.Asks {
			y.Asks = append(y.Asks, clientapi.MiniAppAsk(a))
			if k := known[x.Id]; k != nil && slices.Contains(k.shares, clientapi.MiniAppAsk(a)) {
				y.Shares = append(y.Shares, clientapi.MiniAppAsk(a))
			}
		}
		out.Items = append(out.Items, y)
	}
	return out, nil
}

// Share writes down what the client lets the company know.
func Share(ctx context.Context, tx pgx.Tx, c change.Record, app uuid.UUID, shares []clientapi.MiniAppAsk) error {
	client := c.Actor.ID
	x, err := Open(ctx, tx, app)
	if err != nil {
		return err
	}
	for _, s := range shares {
		if !slices.Contains(x.Asks, coreapi.MiniAppAsk(s)) {
			return httpapi.Wrong("shares", "field_wrong", "the company does not ask for this")
		}
	}
	if shares == nil {
		shares = []clientapi.MiniAppAsk{}
	}
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO miniapps.person (app_id, client_id, asked, shares) VALUES ($1, $2, $3, $4)
		ON CONFLICT (app_id, client_id) DO UPDATE SET asked = excluded.asked, shares = excluded.shares, decided_at = clock_timestamp()`, x.Id, client, x.Asks, shares); err != nil {
		return err
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: Record, ID: x.Id, Office: top, New: map[string]any{"client": client, "asked": x.Asks, "shares": shares}})
}

// Begin gives the address of the page with a ticket for this client.
func Begin(ctx context.Context, q database.Querier, client, id uuid.UUID, language string) (out clientapi.MiniAppOpened, err error) {
	x, err := Open(ctx, q, id)
	if err != nil {
		return out, err
	}
	if _, err := q.Exec(ctx, `INSERT INTO miniapps.person (app_id, client_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, id, client); err != nil {
		return out, err
	}
	var p person
	if err := q.QueryRow(ctx, `SELECT asked, shares FROM miniapps.person WHERE app_id = $1 AND client_id = $2`, id, client).Scan(&p.asked, &p.shares); err != nil {
		return out, err
	}
	if !p.decided(x.Asks) {
		return out, errAsk
	}
	ticket := rand.Text()
	print := sha256.Sum256([]byte(ticket))
	if _, err := q.Exec(ctx, `INSERT INTO miniapps.ticket (print, app_id, client_id, ends_at) VALUES ($1, $2, $3, now() + $4::interval)`, print[:], id, client, ticketFor); err != nil {
		return out, err
	}
	u, err := url.Parse(x.Address)
	if err != nil {
		return out, err
	}
	v := u.Query()
	v.Set("ticket", ticket)
	v.Set("language", language)
	u.RawQuery = v.Encode()
	out.Address = u.String()
	return out, nil
}

// PersonOf gives the code under which a company knows a client.
func PersonOf(ctx context.Context, q database.Querier, app, client uuid.UUID) (code uuid.UUID, err error) {
	err = q.QueryRow(ctx, `SELECT code FROM miniapps.person WHERE app_id = $1 AND client_id = $2`, app, client).Scan(&code)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, nil
	}
	return code, err
}

// Who tells a company who opened its page: a code, and what the client agreed
// to. The same ticket gives the same answer while it lives.
func Who(ctx context.Context, q database.Querier, k *personal.Keys, partner uuid.UUID, ticket string) (out inside.PartnerHearsPerson, err error) {
	print := sha256.Sum256([]byte(ticket))
	var client uuid.UUID
	var shares []coreapi.MiniAppAsk
	err = q.QueryRow(ctx, `SELECT p.client_id, p.code, ARRAY(SELECT unnest(p.shares) INTERSECT SELECT unnest(a.asks)) FROM miniapps.ticket t JOIN miniapps.app a ON a.id = t.app_id JOIN miniapps.person p ON p.app_id = t.app_id AND p.client_id = t.client_id
		WHERE t.print = $1 AND t.ends_at > now() AND a.active AND a.partner_id = $2`, print[:], partner).Scan(&client, &out.Person, &shares)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, errTicket
	}
	if err != nil {
		return out, err
	}
	if slices.Contains(shares, coreapi.AsksForName) {
		names, err := clients.Names(ctx, q, []uuid.UUID{client})
		if err != nil {
			return out, err
		}
		out.Name = names[client]
	}
	if slices.Contains(shares, coreapi.AsksForPhone) {
		mobile, _, _, err := clients.Contact(ctx, q, k, client)
		if err != nil {
			return out, err
		}
		out.Phone = mobile.Reveal()
	}
	return out, nil
}

// Join takes along what a client who is joined with another one agreed to. The
// one who stays keeps the own code.
func Join(c *clients.Module) {
	c.Joined = append(c.Joined, func(ctx context.Context, tx pgx.Tx, _ change.Record, from, to uuid.UUID) error {
		_, err := tx.Exec(ctx, `UPDATE miniapps.person p SET client_id = $2 WHERE client_id = $1 AND NOT EXISTS (SELECT FROM miniapps.person o WHERE o.app_id = p.app_id AND o.client_id = $2)`, from, to)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM miniapps.person WHERE client_id = $1`, from)
		return err
	})
}

// Forget deletes old tickets, each night.
func Forget(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `DELETE FROM miniapps.ticket WHERE ends_at < now()`)
	return err
}
