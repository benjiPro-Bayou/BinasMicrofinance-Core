package clients

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/core/internal/watch"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/events"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// save writes a client with its line in the audit trail.
func (c *client) save(ctx context.Context, tx pgx.Tx, r change.Record, k *personal.Keys, before *client) error {
	text, err := json.Marshal(c.details)
	if err != nil {
		return err
	}
	if err := record.Write(ctx, tx, c.version, `
		INSERT INTO clients.client (id, kind, number, registered_on, office_id, staff_id, status, reason, name, normal, local_normal, born_on, mobile, mobile_search, email, details,
			level, risk, risk_reasons, risk_by_hand, public_office, alike, looked_on, check_on, paper_until, active_on, closed_on, merged_into, change_id, level_until, incomplete, listed, version)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25, $26, $27, $28, $29, $30, $31, $32, $33::integer + 1)`, `
		UPDATE clients.client SET office_id = $5, staff_id = $6, status = $7, reason = $8, name = $9, normal = $10, local_normal = $11, born_on = $12, mobile = $13, mobile_search = $14, email = $15, details = $16,
			level = $17, risk = $18, risk_reasons = $19, risk_by_hand = $20, public_office = $21, alike = $22, looked_on = $23, check_on = $24, paper_until = $25, active_on = $26, closed_on = $27,
			merged_into = $28, change_id = $29, level_until = $30, incomplete = $31, listed = $32, version = version + 1 WHERE id = $1 AND kind = $2 AND number = $3 AND registered_on = $4 AND version = $33`,
		c.id, c.kind, c.number, c.registeredOn, c.office, c.staff, c.status, c.reason, c.name, c.normal, c.local, c.bornOn, c.mobile, c.mobileSearch, c.email, text,
		c.level, c.risk, c.riskReasons, c.riskByHand, c.publicOffice, c.alike, c.lookedOn, c.checkOn, c.paperUntil, c.activeOn, c.closedOn, c.mergedInto, r.ID,
		c.levelUntil, c.incomplete, c.listed); errors.Is(err, record.ErrVersion) {
		return record.Changed
	} else if database.Constraint(err) == "client_group_name" {
		return httpapi.Wrong("name", "name_used", "this office already has a "+string(c.kind)+" with this name")
	} else if err != nil {
		return err
	}
	c.version++
	line := audit.Line{Record: Record, ID: c.id, Office: c.office}
	if before != nil {
		// Who moves a client away needs the right for the office of now.
		line.Office = before.office
		if line.Old, err = before.kept(ctx, k, r.Trial()); err != nil {
			return err
		}
	}
	if line.New, err = c.kept(ctx, k, r.Trial()); err != nil {
		return err
	}
	if err := audit.Changed(ctx, tx, r, line); err != nil {
		return err
	}
	return events.Append(ctx, tx, r, Record+".saved", 1, record.Event{ID: &c.id, Version: c.version})
}

// save writes a paper. The line in the audit trail belongs to the client.
func (p *paper) save(ctx context.Context, tx pgx.Tx, r change.Record, k *personal.Keys, c *client, before *paper) error {
	status := coreapi.PaperActive
	if p.old {
		status = coreapi.PaperOld
	}
	if p.files == nil {
		p.files = []uuid.UUID{}
	}
	if err := record.Write(ctx, tx, p.version, `
		INSERT INTO clients.paper (id, client_id, kind, added_on, type, number, number_search, country, issued_on, valid_until, note, files, status, change_id, version)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15::integer + 1)`, `
		UPDATE clients.paper SET type = $5, number = $6, number_search = $7, country = $8, issued_on = $9, valid_until = $10, note = $11, files = $12, status = $13, change_id = $14, version = version + 1
		WHERE id = $1 AND client_id = $2 AND kind = $3 AND added_on = $4 AND version = $15`,
		p.id, c.id, p.kind, p.addedOn, p.typ, p.number, p.numberSearch, p.country, p.issuedOn, p.validUntil, p.note, p.files, status, r.ID); errors.Is(err, record.ErrVersion) || database.Constraint(err) == "paper_pkey" {
		return record.Changed
	} else if err != nil {
		return err
	}
	p.version++
	line := audit.Line{Record: "clients.paper", ID: c.id, Office: c.office}
	var err error
	if before != nil {
		if line.Old, err = before.kept(ctx, k, c.name); err != nil {
			return err
		}
	}
	if line.New, err = p.kept(ctx, k, c.name); err != nil {
		return err
	}
	return audit.Changed(ctx, tx, r, line)
}

// period ends what was until today and begins what is from now on.
func period(ctx context.Context, tx pgx.Tx, r change.Record, client uuid.UUID, what coreapi.ClientPeriodWhat, now *uuid.UUID) error {
	if _, err := tx.Exec(ctx, `UPDATE clients.period SET until_on = $3 WHERE client_id = $1 AND what = $2 AND until_on IS NULL`, client, what, r.BusinessDate); err != nil {
		return err
	}
	return begins(ctx, tx, r, client, what, now)
}

func begins(ctx context.Context, tx pgx.Tx, r change.Record, client uuid.UUID, what coreapi.ClientPeriodWhat, now *uuid.UUID) error {
	if now == nil {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO clients.period (client_id, what, value_id, from_on, change_id) VALUES ($1, $2, $3, $4, $5)`, client, what, now, r.BusinessDate, r.ID)
	return err
}

// fresh gives a client who is not saved yet.
func fresh(id uuid.UUID, in coreapi.ClientInput, today day.Date) facts {
	return facts{today: today, client: &client{id: id, office: in.OfficeId, staff: in.StaffId, status: coreapi.ClientPending, registeredOn: today, riskReasons: []string{}}}
}

// build reads a registration with everything that the form needs for it.
func build(ctx context.Context, q database.Querier, k *personal.Keys, today day.Date, id uuid.UUID, in coreapi.ClientRegistration) (x facts, f form, err error) {
	if f, err = newForm(ctx, q, k); err != nil {
		return x, f, err
	}
	x = fresh(id, in.Client, today)
	if whole, err := f.build(ctx, q, &x, in); err != nil || !whole {
		return x, f, err
	}
	x.derive(f.rules, f.risk)
	return x, f, f.tables(ctx, q, x, value(in.Extra))
}

// build brings a registration into a client who is not saved yet. What is
// wrong stands in the form. Without the office and the kind of the client the
// rest cannot be read.
func (f *form) build(ctx context.Context, q database.Querier, x *facts, in coreapi.ClientRegistration) (whole bool, err error) {
	f.prefix = "client."
	country, known, err := f.office(ctx, q, "office_id", x.office)
	if err != nil || !known {
		return false, err
	}
	x.country = country
	if x.staff != nil {
		if err := f.officer(ctx, q, *x.staff, x.office); err != nil {
			return false, err
		}
	}
	if err := f.fill(ctx, q, *x, in.Client); err != nil || x.kind == "" {
		return false, err
	}
	f.prefix = ""
	for n, p := range in.Papers {
		field := fmt.Sprintf("papers.%d.", n)
		if err := record.NewID(p.Id, 0); err != nil {
			f.no(field+"id", "id_form", "a new record needs a UUID of version 7")
		}
		next, err := f.paper(ctx, q, *x, field+"paper.", p.Id, p.Paper, nil)
		if err != nil {
			return false, err
		}
		if slices.ContainsFunc(x.papers, func(o paper) bool { return o.id == p.Id || o.kind == p.Paper.Kind && alone(o.kind) }) {
			f.no(field+"id", "row_twice", "this paper is there twice")
		}
		x.papers = append(x.papers, next)
	}
	return true, nil
}

// alone: a client has only one photo and one signature in use.
func alone(k coreapi.ClientPaperKind) bool {
	return k == coreapi.PaperPhoto || k == coreapi.PaperSignature
}

// tables looks whether every table of extra fields that must be filled in is
// there.
func (f *form) tables(ctx context.Context, q database.Querier, x facts, given []coreapi.ClientNewExtra) error {
	list, err := products.ClientTables(ctx, q)
	if err != nil {
		return err
	}
	fits := map[uuid.UUID]bool{}
	for _, t := range list {
		if t.Kind != "all" && t.Kind != string(x.kind) {
			continue
		}
		fits[t.Id] = true
		if t.Needed && !slices.ContainsFunc(given, func(g coreapi.ClientNewExtra) bool { return g.Table == t.Id }) {
			f.no("extra", "field_missing", "fill in "+t.Name)
		}
	}
	for n, g := range given {
		if !fits[g.Table] {
			f.no(fmt.Sprintf("extra.%d.table", n), "not_found", "this client does not have these fields")
		}
	}
	return nil
}

// Check says what a new client still needs and who may be the same. Nothing
// is saved.
func Check(ctx context.Context, q database.Querier, k *personal.Keys, today day.Date, in coreapi.ClientRegistration) (out coreapi.ClientChecked, err error) {
	x, f, err := build(ctx, q, k, today, uuid.New(), in)
	if err != nil {
		return out, err
	}
	if x.risk == nil { // nothing is known without the office and the kind
		return out, f.err()
	}
	if err := reach.Check(ctx, x.office); err != nil {
		return out, err
	}
	out = coreapi.ClientChecked{Alike: []coreapi.ClientAlike{}, Missing: x.missing(f.rules), Level: x.level, Risk: *x.risk, Reasons: ReasonsForAll(x.riskReasons)}
	_, out.NextLevel = x.reaches(f.rules)
	if x.bornOn != nil {
		out.Age = ptr(x.bornOn.YearsTo(today))
	}
	if x.normal != "" {
		if out.Alike, err = alikes(ctx, q, x); err != nil {
			return out, err
		}
		var p httpapi.Problem
		if out.Review, err = watch.Preview(ctx, q, x.subjects(x.country.Code)); errors.As(err, &p) {
			f.no("client", p.Code, p.Message)
		} else if err != nil {
			return out, err
		}
	}
	out.Wrong = append([]coreapi.ClientWrong{}, f.wrong...)
	return out, nil
}

func incomplete(missing []coreapi.ClientMissing) error {
	if len(missing) == 0 {
		return nil
	}
	list := make([]string, len(missing))
	for n, m := range missing {
		list[n] = m.Text
	}
	return httpapi.Problem{Status: http.StatusUnprocessableEntity, Code: "client_incomplete", Field: "client", Message: "something is still missing: " + strings.Join(list, "; ")}
}

// Register makes a new client with papers and extra fields. The client is
// active at once, or as soon as the compliance office has looked at a name
// like one on a watch list.
func Register(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID, in coreapi.ClientRegistration) (int, error) {
	if err := record.NewID(id, 0); err != nil {
		return 0, err
	}
	if there, err := one(ctx, tx, id); err != nil {
		return 0, err
	} else if there != nil || in.Client.Version != 0 {
		return 0, record.Changed
	}
	x, f, err := build(ctx, tx, k, r.BusinessDate, id, in)
	if err != nil {
		return 0, err
	}
	if err := f.err(); err != nil {
		return 0, err
	}
	if err := reach.Check(ctx, x.office); err != nil {
		return 0, err
	}
	if err := incomplete(x.missing(f.rules)); err != nil {
		return 0, err
	}
	if err := single(ctx, tx, x); err != nil {
		return 0, err
	}
	same, err := alikes(ctx, tx, x)
	if err != nil {
		return 0, err
	}
	for _, a := range same {
		if !slices.Contains(value(in.Seen), a.Id) {
			return 0, httpapi.Problem{Status: http.StatusConflict, Code: "likely_duplicate", Field: "seen", Message: "this may be " + a.Name + ", client " + a.Number + "; look at that client first"}
		}
	}
	state, err := watch.Check(ctx, tx, id, x.subjects(x.country.Code))
	if err != nil {
		return 0, err
	}
	if !state.Open {
		x.status, x.activeOn = coreapi.ClientActive, &r.BusinessDate
	}
	if err := x.give(ctx, tx, r); err != nil {
		return 0, err
	}
	for n, p := range x.papers {
		if err := files.Attach(ctx, tx, r, fmt.Sprintf("papers.%d.paper.files", n), Record, id, p.files); err != nil {
			return 0, err
		}
	}
	if err := x.keep(ctx, tx, r, k); err != nil {
		return 0, err
	}
	for n, e := range value(in.Extra) {
		_, err := products.SaveExtra(ctx, tx, r, products.OfClient, x.office, id, e.Table, e.Row, coreapi.ExtraInput{Content: e.Content})
		if err != nil {
			f.prefix = fmt.Sprintf("extra.%d.", n)
			return 0, errors.Join(f.note(err), f.err())
		}
	}
	return x.version, nil
}

// keep writes a new client with papers and the first periods.
func (x facts) keep(ctx context.Context, tx pgx.Tx, r change.Record, k *personal.Keys) error {
	if err := x.save(ctx, tx, r, k, nil); err != nil {
		return err
	}
	for n := range x.papers {
		if err := x.papers[n].save(ctx, tx, r, k, x.client, nil); err != nil {
			return err
		}
	}
	return errors.Join(begins(ctx, tx, r, x.id, coreapi.PeriodOffice, &x.office), begins(ctx, tx, r, x.id, coreapi.PeriodStaff, x.staff))
}

// give takes the next number. A change that is only tried uses none.
func (c *client) give(ctx context.Context, tx pgx.Tx, r change.Record) (err error) {
	if r.Trial() {
		c.number = "-"
		return nil
	}
	c.number, err = numbers.Give(ctx, tx, r, c.wants())
	return err
}

func (c *client) wants() numbers.Want {
	w := numbers.Want{Kind: coreapi.NumberClient, Record: c.id, Office: c.office}
	if c.kind == coreapi.ClientCompanyKind {
		w.Kind = coreapi.NumberCompany
	}
	return w
}

// anyVersion is for a change that does not begin with the form of a client.
const anyVersion = -1

// load reads a client for a change, with everything that level and risk
// depend on.
func load(ctx context.Context, tx pgx.Tx, r change.Record, id uuid.UUID, version int) (x facts, before client, err error) {
	c, err := held(ctx, tx, id, version)
	if err != nil {
		return x, before, err
	}
	if err := reach.Check(ctx, c.office); err != nil {
		return x, before, err
	}
	before = c
	x = facts{client: &c, today: r.BusinessDate}
	if x.papers, err = papers(ctx, tx, id); err != nil {
		return x, before, err
	}
	x.country, err = places{}.country(ctx, tx, c.office)
	return x, before, err
}

func (c client) open() bool {
	return c.status == coreapi.ClientPending || c.status == coreapi.ClientActive
}

// lost gives what was there before and is missing now. A client who came from
// another system may lack something, and can still be changed.
func lost(before, now []coreapi.ClientMissing) (out []coreapi.ClientMissing) {
	for _, m := range now {
		if !slices.ContainsFunc(before, func(b coreapi.ClientMissing) bool { return b.Need == m.Need }) {
			out = append(out, m)
		}
	}
	return out
}

// Save changes the data of a person or a company.
func (m *Module) Save(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID, in coreapi.ClientInput) (int, error) {
	x, before, err := load(ctx, tx, r, id, in.Version)
	switch {
	case err != nil:
		return 0, err
	case x.risk == nil:
		return 0, record.NotFound // a group has another form
	case !x.open():
		return 0, errOver
	case in.OfficeId != x.office:
		return 0, httpapi.Wrong("office_id", "office_stays", "move the client to change the office")
	case in.StaffId != nil && value(in.StaffId) != value(x.staff):
		return 0, httpapi.Wrong("staff_id", "staff_stays", "assign somebody else to change who looks after the client")
	}
	f, err := newForm(ctx, tx, k)
	if err != nil {
		return 0, err
	}
	was := facts{client: &before, papers: x.papers, country: x.country, today: x.today}.missing(f.rules)
	if err := f.fill(ctx, tx, x, in); err != nil {
		return 0, err
	}
	if err := f.err(); err != nil {
		return 0, err
	}
	if err := incomplete(lost(was, x.missing(f.rules))); err != nil {
		return 0, err
	}
	if now := x.subjects(x.country.Code); !reflect.DeepEqual(now, before.subjects(x.country.Code)) {
		if _, err := watch.Check(ctx, tx, id, now); err != nil {
			return 0, err
		}
	}
	x.derive(f.rules, f.risk)
	if err := x.save(ctx, tx, r, k, &before); err != nil || before.mobileSearch == nil || bytes.Equal(before.mobileSearch, x.mobileSearch) {
		return x.version, err
	}
	for _, hears := range m.Called {
		if err := hears(ctx, tx, k, r, id); err != nil {
			return 0, err
		}
	}
	return x.version, nil
}

// SavePaper adds or changes a paper, a photo or a signature. A new photo or
// signature takes the place of the one before.
func SavePaper(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id, paperID uuid.UUID, in coreapi.ClientPaperInput) (int, error) {
	x, before, err := load(ctx, tx, r, id, anyVersion)
	if err != nil {
		return 0, err
	}
	if !x.open() {
		return 0, errOver
	}
	f, err := newForm(ctx, tx, k)
	if err != nil {
		return 0, err
	}
	was := facts{client: &before, papers: slices.Clone(x.papers), country: x.country, today: x.today}.missing(f.rules)
	n := slices.IndexFunc(x.papers, func(p paper) bool { return p.id == paperID })
	var old *paper
	switch {
	case n < 0 && in.Version > 0:
		return 0, record.NotFound
	case n < 0:
		if err := record.NewID(paperID, 0); err != nil {
			return 0, err
		}
	case x.papers[n].version != in.Version:
		return 0, record.Changed
	default:
		old = ptr(x.papers[n])
	}
	now, err := f.paper(ctx, tx, x, "", paperID, in, old)
	if err != nil {
		return 0, err
	}
	if err := f.err(); err != nil {
		return 0, err
	}
	if !now.old && alone(now.kind) {
		for i := range x.papers {
			if p := &x.papers[i]; p.id != paperID && p.kind == now.kind && !p.old {
				replaced := *p
				p.old = true
				if err := p.save(ctx, tx, r, k, x.client, &replaced); err != nil {
					return 0, err
				}
			}
		}
	}
	if err := files.Attach(ctx, tx, r, "files", Record, id, now.files); err != nil {
		return 0, err
	}
	if err := now.save(ctx, tx, r, k, x.client, old); err != nil {
		return 0, err
	}
	if n < 0 {
		x.papers = append(x.papers, now)
	} else {
		x.papers[n] = now
	}
	if err := incomplete(lost(was, x.missing(f.rules))); err != nil {
		return 0, err
	}
	if !now.old {
		if err := single(ctx, tx, x); err != nil {
			return 0, err
		}
	}
	if x.derive(f.rules, f.risk); before.differs(*x.client) {
		if err := x.save(ctx, tx, r, k, &before); err != nil {
			return 0, err
		}
	}
	return now.version, nil
}
