// Package clients keeps persons, companies, groups and centers: who they are,
// their papers, their level and risk, and who looks after them. Accounts and
// loans belong to a client and are kept by other modules.
package clients

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

func Actions() []action.Definition {
	form := []action.Name{"organisation.office.view", "organisation.employee.view"}
	return []action.Definition{
		{Name: Permits, Kind: action.Guest, Text: "A client gives a permission or takes it back"},
		{Name: "clients.client.view", Kind: action.View, Text: "Find and see clients", Needs: []action.Name{"organisation.office.view"}},
		{Name: "clients.client.register", Kind: action.Change, Text: "Register a new client", Needs: form},
		{Name: "clients.client.save", Kind: action.Change, Text: "Change the data of a client", Needs: form},
		{Name: "clients.paper.save", Kind: action.Change, Text: "Add or replace papers, photo and signature of a client", Needs: []action.Name{"clients.client.view"}},
		{Name: "clients.note.add", Kind: action.Change, Text: "Write a note about a client", Needs: []action.Name{"clients.client.view"}},
		{Name: "clients.status.change", Kind: action.Change, Text: "Close, open again, reject or withdraw a client", Needs: []action.Name{"clients.client.view"}},
		{Name: "clients.staff.assign", Kind: action.Change, Text: "Say who looks after a client", Needs: append(form, "clients.client.view")},
		{Name: "clients.officer.view", Kind: action.View, Text: "See the numbers of branches and of who looks after clients", Needs: append(form, "clients.client.view")},
		{Name: "clients.officer.change", Kind: action.Change, Text: "Give many clients to another member of staff", Needs: append(form, "clients.officer.view")},
		{Name: "clients.office.move", Kind: action.Change, Text: "Move a client to another office", Needs: append(form, "clients.client.view")},
		{Name: "clients.record.merge", Kind: action.Change, Text: "Join two records of the same client", Needs: []action.Name{"clients.client.view"}},
		{Name: "clients.look.save", Kind: action.Change, Text: "Record that the data of a client were checked again", Needs: []action.Name{"clients.client.view"}},
		{Name: "clients.risk.set", Kind: action.Change, Text: "Set the risk level of a client by hand", Needs: []action.Name{"clients.client.view"}},
		{Name: "clients.number.view", Kind: action.View, Text: "See phone and paper numbers with all digits", Needs: []action.Name{"clients.client.view"}},
		{Name: "clients.rule.view", Kind: action.View, Text: "See the rules for client levels and risk"},
		{Name: "clients.rule.save", Kind: action.Change, Text: "Change the rules for client levels and risk"},
	}
}

// Record is the name of a client in the audit trail and of its files.
const Record = "clients.client"

const (
	mobilePlace = "clients.client.mobile"
	emailPlace  = "clients.client.email"
	paperPlace  = "clients.paper.number"
)

// Module holds what the modules above know about a client. Each may stop
// something, or goes along with it.
type Module struct {
	// Holds says in words why a client cannot be closed, such as an account
	// with money.
	Holds []func(ctx context.Context, q database.Querier, client uuid.UUID) ([]string, error)
	// Closed ends what ends with a client, such as the members of a group.
	Closed []func(ctx context.Context, tx pgx.Tx, c change.Record, client uuid.UUID) error
	// Stays refuses to move a client to another office. A client who goes with
	// a group is not alone.
	Stays []func(ctx context.Context, q database.Querier, client uuid.UUID, alone bool) error
	// Moved takes along what belongs to a client who went to another office.
	Moved []func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, client uuid.UUID, w Way) error
	// Together gives the clients that belong to one, such as the members of a
	// group. They go along when somebody else looks after it.
	Together func(ctx context.Context, q database.Querier, client uuid.UUID) ([]uuid.UUID, error)
	// Assigned goes along when somebody else looks after a client.
	Assigned []func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, client uuid.UUID, from, to *uuid.UUID) error
	// Called hears that the phone number of a client is another one now.
	Called []func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, client uuid.UUID) error
	// Joined gives what belongs to one record to the other one.
	Joined []func(ctx context.Context, tx pgx.Tx, c change.Record, from, to uuid.UUID) error
}

// Way is how a client goes to another office.
type Way struct {
	From, To uuid.UUID
	Staff    *uuid.UUID // who looks after the client there
	Reason   string
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var (
	errMerged = problem("client_merged", "this record was joined with another one; change that one")
	errOver   = problem("client_over", "this client is closed, rejected or withdrawn; open the client again first")
)

// details is what no list needs. The database keeps it as one value.
type details struct {
	Person         *coreapi.ClientPerson    `json:"person,omitempty"`
	Company        *coreapi.ClientCompany   `json:"company,omitempty"`
	Language       *string                  `json:"language,omitempty"`
	Classification *string                  `json:"classification,omitempty"`
	ExternalID     *string                  `json:"external_id,omitempty"`
	Work           *coreapi.ClientWork      `json:"work,omitempty"`
	Addresses      []coreapi.ClientAddress  `json:"addresses,omitempty"`
	Family         []coreapi.ClientRelative `json:"family,omitempty"`
	Owners         []coreapi.ClientOwner    `json:"owners,omitempty"`
	DiedOn         *day.Date                `json:"died_on,omitempty"`
}

type client struct {
	id           uuid.UUID
	kind         coreapi.ClientKind
	number       string
	office       uuid.UUID
	staff        *uuid.UUID
	status       coreapi.ClientStatus
	reason       *string
	name, normal string
	local        *string
	bornOn       *day.Date
	mobile       []byte
	mobileSearch []byte
	email        []byte
	details      details
	level        int
	levelUntil   *day.Date // so long the level of the old system counts
	incomplete   bool      // something is missing that this client must have
	risk         *coreapi.RiskLevel
	riskReasons  []string
	riskByHand   *string
	publicOffice bool
	alike        bool
	listed       bool // on a list that keeps people out
	lookedOn     *day.Date
	checkOn      *day.Date
	paperUntil   *day.Date
	registeredOn day.Date
	activeOn     *day.Date
	closedOn     *day.Date
	mergedInto   *uuid.UUID
	version      int
	// more only goes into the audit trail.
	more map[string]any
}

const columns = `c.id, c.kind, c.number, c.office_id, c.staff_id, c.status, c.reason, c.name, c.normal, c.local_normal, c.born_on, c.mobile, c.mobile_search, c.email, c.details,
	c.level, c.level_until, c.incomplete, c.risk, c.risk_reasons, c.risk_by_hand, c.public_office, c.alike, c.listed, c.looked_on, c.check_on, c.paper_until, c.registered_on, c.active_on, c.closed_on, c.merged_into, c.version`

func read(ctx context.Context, q database.Querier, rest string, args ...any) ([]client, error) {
	rows, err := q.Query(ctx, `SELECT `+columns+` FROM clients.client c `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (c client, err error) {
		var text []byte
		if err = r.Scan(&c.id, &c.kind, &c.number, &c.office, &c.staff, &c.status, &c.reason, &c.name, &c.normal, &c.local, &c.bornOn, &c.mobile, &c.mobileSearch, &c.email, &text,
			&c.level, &c.levelUntil, &c.incomplete, &c.risk, &c.riskReasons, &c.riskByHand, &c.publicOffice, &c.alike, &c.listed, &c.lookedOn, &c.checkOn, &c.paperUntil, &c.registeredOn, &c.activeOn, &c.closedOn, &c.mergedInto, &c.version); err != nil {
			return c, err
		}
		return c, json.Unmarshal(text, &c.details)
	})
}

// one gives nothing when there is no such client.
func one(ctx context.Context, q database.Querier, id uuid.UUID) (*client, error) {
	list, err := read(ctx, q, `WHERE c.id = $1`, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// held reads a client for a change and keeps other changes waiting.
func held(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int) (client, error) {
	list, err := read(ctx, tx, `WHERE c.id = $1 FOR UPDATE`, id)
	switch {
	case err != nil:
		return client{}, err
	case len(list) == 0:
		return client{}, record.NotFound
	case list[0].status == coreapi.ClientMerged:
		return client{}, errMerged
	case version != anyVersion && list[0].version != version:
		return client{}, record.Changed
	}
	return list[0], nil
}

type paper struct {
	id           uuid.UUID
	kind         coreapi.ClientPaperKind
	typ          *string
	number       []byte
	numberSearch []byte
	country      *string
	issuedOn     *day.Date
	validUntil   *day.Date
	note         *string
	files        []uuid.UUID
	old          bool
	addedOn      day.Date
	version      int
}

func papers(ctx context.Context, q database.Querier, client uuid.UUID) ([]paper, error) {
	rows, err := q.Query(ctx, `
		SELECT id, kind, type, number, number_search, country, issued_on, valid_until, note, files, status = 'old', added_on, version
		FROM clients.paper WHERE client_id = $1 ORDER BY status, id`, client)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (p paper, err error) {
		return p, r.Scan(&p.id, &p.kind, &p.typ, &p.number, &p.numberSearch, &p.country, &p.issuedOn, &p.validUntil, &p.note, &p.files, &p.old, &p.addedOn, &p.version)
	})
}

// Identity gives the client and the type of an ID paper that is valid today, or
// nobody.
func Identity(ctx context.Context, q database.Querier, id uuid.UUID, today day.Date) (client uuid.UUID, kind string, err error) {
	err = q.QueryRow(ctx, `SELECT client_id, type FROM clients.paper WHERE id = $1 AND kind = 'identity' AND status = 'active' AND (valid_until IS NULL OR valid_until >= $2)`, id, today).Scan(&client, &kind)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return client, kind, err
}

// OwnsIdentity says whether a client has a valid ID with this number.
func OwnsIdentity(ctx context.Context, q database.Querier, k *personal.Keys, client uuid.UUID, number string, today day.Date) (bool, error) {
	list, err := papers(ctx, q, client)
	if err != nil {
		return false, err
	}
	for _, p := range list {
		if p.kind == coreapi.PaperIdentity && !p.old && !p.over(today) && p.numberSearch != nil && bytes.Equal(p.numberSearch, paperSearch(k, value(p.typ), number)) {
			return true, nil
		}
	}
	return false, nil
}

// over says whether a paper has ended.
func (p paper) over(today day.Date) bool { return p.validUntil != nil && p.validUntil.Before(today) }

func hidden(ctx context.Context, k *personal.Keys, place string, id uuid.UUID, sealed []byte) (string, error) {
	if sealed == nil {
		return "", nil
	}
	t, err := k.Open(ctx, place, id.String(), sealed)
	if place == emailPlace {
		name, domain, _ := strings.Cut(t.Reveal(), "@")
		return string([]rune(name)[:min(1, len([]rune(name)))]) + "•••@" + domain, err
	}
	return t.String(), err
}

func ptr[T any](v T) *T { return &v }

func value[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}

// kept is what the audit trail and the checker see of a client.
func (c client) kept(ctx context.Context, k *personal.Keys, trial bool) (map[string]any, error) {
	d := c.details
	out := map[string]any{"name": c.name, "kind": c.kind, "office": c.office, "status": c.status, "version": c.version,
		"language": d.Language, "classification": d.Classification, "number in another system": d.ExternalID, "registered on": c.registeredOn}
	if !trial {
		out["number"] = c.number
	}
	put := func(name string, v any, there bool) {
		if there {
			out[name] = v
		}
	}
	put("level", c.level, c.level > 0) // groups have none
	put("looked after by", c.staff, c.staff != nil)
	put("reason", c.reason, c.reason != nil)
	put("risk", c.risk, c.risk != nil)
	put("risk because of", ReasonsForAll(c.riskReasons), len(c.riskReasons) > 0)
	put("risk set by hand", c.riskByHand, c.riskByHand != nil)
	put("next check on", c.checkOn, c.checkOn != nil)
	put("checked on", c.lookedOn, c.lookedOn != nil)
	put("died on", d.DiedOn, d.DiedOn != nil)
	put("joined with", c.mergedInto, c.mergedInto != nil)
	put("public office", true, c.publicOffice)
	put("level of the old system until", c.levelUntil, c.levelUntil != nil)
	if p := d.Person; p != nil {
		out["person"] = p
	}
	if p := d.Company; p != nil {
		out["company"] = p
	}
	if d.Work != nil {
		out["work"] = d.Work
	}
	maps.Copy(out, c.more)
	lines := func(name string, n int, line func(int) []string) {
		var list []string
		for i := range n {
			list = append(list, strings.Join(slices.DeleteFunc(line(i), func(s string) bool { return s == "" }), ", "))
		}
		put(name, list, n > 0)
	}
	born := func(d *day.Date) string {
		if d == nil {
			return ""
		}
		return "born " + d.String()
	}
	lines("addresses", len(d.Addresses), func(n int) []string {
		a := d.Addresses[n]
		out := append([]string{string(a.Type)}, value(a.Areas)...)
		out = append(out, value(a.Street), value(a.City), value(a.PostalCode), value(a.Country))
		if a.Latitude != nil && a.Longitude != nil {
			out = append(out, *a.Latitude+" "+*a.Longitude)
		}
		if a.Settlement != nil {
			out = append(out, string(*a.Settlement))
		}
		if !a.Current {
			out = append(out, "not used any more")
		}
		return out
	})
	lines("family", len(d.Family), func(n int) []string {
		f := d.Family[n]
		out := []string{f.Name, f.Relationship, value(f.Gender), born(f.BornOn), value(f.Education), value(f.Profession), value(f.MaritalStatus)}
		if f.Dependent {
			out = append(out, "dependent")
		}
		return out
	})
	lines("owners", len(d.Owners), func(n int) []string {
		o := d.Owners[n]
		out := []string{o.Name, born(o.BornOn), value(o.Country)}
		if o.Share != nil {
			out = append(out, *o.Share+" %")
		}
		if o.Controls {
			out = append(out, "decides")
		}
		return out
	})
	for name, x := range map[string]struct {
		place  string
		sealed []byte
	}{"mobile": {mobilePlace, c.mobile}, "email": {emailPlace, c.email}} {
		if x.sealed == nil {
			continue
		}
		text, err := hidden(ctx, k, x.place, c.id, x.sealed)
		if err != nil {
			return nil, err
		}
		out[name], out[name+"_sealed"] = text, base64.StdEncoding.EncodeToString(x.sealed)
	}
	return out, nil
}

func (p paper) kept(ctx context.Context, k *personal.Keys, name string) (*map[string]any, error) {
	out := map[string]any{"name": name, "paper": p.what(), "added on": p.addedOn, "in use": !p.old, "version": p.version, "files": p.files}
	for name, d := range map[string]*day.Date{"issued on": p.issuedOn, "valid until": p.validUntil} {
		if d != nil {
			out[name] = d
		}
	}
	for name, t := range map[string]*string{"country": p.country, "note": p.note} {
		if t != nil {
			out[name] = t
		}
	}
	if p.number != nil {
		text, err := hidden(ctx, k, paperPlace, p.id, p.number)
		if err != nil {
			return nil, err
		}
		out["paper number"], out["paper number_sealed"] = text, base64.StdEncoding.EncodeToString(p.number)
	}
	return &out, nil
}

// what names a paper for people.
func (p paper) what() string {
	switch p.kind {
	case coreapi.PaperIdentity:
		return value(p.typ)
	case coreapi.PaperPhoto:
		return "Photo"
	case coreapi.PaperSignature:
		return "Signature"
	case coreapi.PaperAddress:
		return "Proof of the address"
	case coreapi.PaperIncome:
		return "Proof of the income"
	}
	return "Other paper"
}

// Names gives the names of the clients among these keys.
func Names(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `SELECT id, name FROM clients.client WHERE id = ANY($1)`, ids)
}

// Short is what other pages show of a client.
type Short struct {
	Name, Number string
	Kind         coreapi.ClientKind
	Status       coreapi.ClientStatus
	Office       uuid.UUID
}

func Shorts(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]Short, error) {
	these, keys := database.Among("id", ids)
	rows, err := q.Query(ctx, `SELECT id, name, number, kind, status, office_id FROM clients.client WHERE `+these, keys...)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]Short{}
	var id uuid.UUID
	var s Short
	_, err = pgx.ForEachRow(rows, []any{&id, &s.Name, &s.Number, &s.Kind, &s.Status, &s.Office}, func() error { out[id] = s; return nil })
	return out, err
}

// Holder is what the rules of an account ask about a client.
type Holder struct {
	Short
	Staff                  *uuid.UUID // who looks after the client
	Level                  int
	BornOn                 *day.Date
	Gender, Classification string
	Citizenship            string
}

func Holders(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]Holder, error) {
	these, keys := database.Among("c.id", ids)
	list, err := read(ctx, q, `WHERE `+these, keys...)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]Holder{}
	for _, c := range list {
		h := Holder{Short: Short{c.name, c.number, c.kind, c.status, c.office}, Staff: c.staff, Level: c.level, BornOn: c.bornOn, Classification: value(c.details.Classification)}
		if p := c.details.Person; p != nil {
			h.Gender, h.Citizenship = value(p.Gender), value(p.Citizenship)
		}
		out[c.id] = h
	}
	return out, nil
}

// InOffice says whether an office has clients who are not over.
func InOffice(ctx context.Context, q database.Querier, offices ...uuid.UUID) (yes bool, err error) {
	return yes, q.QueryRow(ctx, `SELECT EXISTS (SELECT FROM clients.total WHERE office_id = ANY($1) AND status IN ('pending', 'active') AND clients > 0)`, offices).Scan(&yes)
}

func wrongText(field string, n int, name string) string {
	return fmt.Sprintf("%s.%d.%s", field, n, name)
}
