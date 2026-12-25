package clients

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/watch"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
)

// first are the rules until somebody changes them. The amounts are samples
// that the compliance office confirms.
var (
	firstRules = coreapi.ClientRules{AdultAge: 18, Person: []coreapi.ClientNeed{coreapi.NeedGender}, Company: []coreapi.ClientNeed{coreapi.NeedLegalForm, coreapi.NeedBusinessLine},
		LeastPerson: 1, LeastCompany: 2, OwnerShare: 25, PaperDays: 30, OldLevelDays: 365, GroupLeast: 3, GroupMost: 30,
		Levels: []coreapi.ClientLevel{
			{Name: "Phone only", Person: []coreapi.ClientNeed{coreapi.NeedPhone}, Most: ptr("30000"), MostADay: ptr("5000")},
			{Name: "ID checked", Person: []coreapi.ClientNeed{coreapi.NeedPhone, coreapi.NeedIdentity, coreapi.NeedPhoto},
				Company: ptr([]coreapi.ClientNeed{coreapi.NeedPhone, coreapi.NeedIdentity, coreapi.NeedOwners, coreapi.NeedAddress}), Most: ptr("300000"), MostADay: ptr("50000")},
			{Name: "Full check", Person: []coreapi.ClientNeed{coreapi.NeedPhone, coreapi.NeedIdentity, coreapi.NeedPhoto, coreapi.NeedSignature, coreapi.NeedAddress, coreapi.NeedIncomeSource},
				Company: ptr([]coreapi.ClientNeed{coreapi.NeedPhone, coreapi.NeedIdentity, coreapi.NeedOwners, coreapi.NeedAddress, coreapi.NeedAddressPaper, coreapi.NeedIncomeSource})},
		}}
	firstRisk = coreapi.RiskRules{Points: coreapi.RiskPoints{PublicOffice: 40, Abroad: 20, MuchCash: 15, Company: 10, NewClient: 5, AlikeName: 5},
		MediumFrom: 30, HighFrom: 60, MonthsLow: 36, MonthsMedium: 24, MonthsHigh: 12}
)

func rule[T any](ctx context.Context, q database.Querier, name string, first T) (T, int, error) {
	var version int
	var text []byte
	err := q.QueryRow(ctx, `SELECT version, content FROM clients.rule WHERE name = $1 ORDER BY version DESC LIMIT 1`, name).Scan(&version, &text)
	if errors.Is(err, pgx.ErrNoRows) {
		return first, 0, nil
	}
	if err != nil {
		return first, 0, err
	}
	var r T
	return r, version, json.Unmarshal(text, &r)
}

func Rules(ctx context.Context, q database.Querier) (r coreapi.ClientRules, err error) {
	r, r.Version, err = rule(ctx, q, "clients", firstRules)
	if r.GroupMost == 0 { // rules that were saved before there were groups
		r.GroupLeast, r.GroupMost, r.OldLevelDays = firstRules.GroupLeast, firstRules.GroupMost, firstRules.OldLevelDays
	}
	return r, err
}

func RiskRules(ctx context.Context, q database.Querier) (r coreapi.RiskRules, err error) {
	r, r.Version, err = rule(ctx, q, "risk", firstRisk)
	return r, err
}

func SaveRules(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.ClientRules) (int, error) {
	texts := map[string]*string{}
	for n := range in.Levels {
		texts[wrongText("levels", n, "name")] = &in.Levels[n].Name
	}
	if err := record.Texts(texts); err != nil {
		return 0, err
	}
	for n, l := range in.Levels {
		for name, list := range map[string][]coreapi.ClientNeed{"person": l.Person, "company": value(l.Company)} {
			if need(list, name == "company") != "" {
				return 0, httpapi.Wrong(wrongText("levels", n, name), "need_wrong", "one of these belongs to the other kind of client")
			}
		}
		if n == 0 {
			continue
		}
		before := in.Levels[n-1]
		for name, both := range map[string][2]*string{"most": {before.Most, l.Most}, "most_a_day": {before.MostADay, l.MostADay}} {
			if both[1] != nil && (both[0] == nil || decimal.RequireFromString(*both[1]).LessThan(decimal.RequireFromString(*both[0]))) {
				return 0, httpapi.Wrong(wrongText("levels", n, name), "amount_wrong", "a higher level does not allow less than the one before")
			}
		}
		if before.Company != nil && l.Company == nil {
			return 0, httpapi.Wrong(wrongText("levels", n, "company"), "need_wrong", "companies can have the level before, so they can have this one too")
		}
		for _, x := range before.Person {
			if !slices.Contains(l.Person, x) {
				return 0, httpapi.Wrong(wrongText("levels", n, "person"), "need_wrong", "a higher level needs everything of the one before")
			}
		}
		for _, x := range value(before.Company) {
			if !slices.Contains(value(l.Company), x) {
				return 0, httpapi.Wrong(wrongText("levels", n, "company"), "need_wrong", "a higher level needs everything of the one before")
			}
		}
	}
	if in.GroupMost < in.GroupLeast {
		return 0, httpapi.Wrong("group_most", "order_wrong", "a group cannot have fewer members than it needs")
	}
	if in.Levels[in.LeastCompany-1].Company == nil {
		return 0, httpapi.Wrong("least_company", "need_wrong", "companies cannot have this level")
	}
	if x := need(in.Person, false); x != "" {
		return 0, httpapi.Wrong("person", "need_wrong", "one of these belongs to companies")
	}
	if x := need(in.Company, true); x != "" {
		return 0, httpapi.Wrong("company", "need_wrong", "one of these belongs to persons")
	}
	return saveRule(ctx, tx, c, "clients", "Client levels", firstRules, in.Version, in, in)
}

// forCompanies only make sense for companies, and forPersons only for persons.
var (
	forCompanies = []coreapi.ClientNeed{coreapi.NeedOwners, coreapi.NeedFoundedOn, coreapi.NeedLegalForm, coreapi.NeedBusinessLine}
	forPersons   = []coreapi.ClientNeed{coreapi.NeedMiddleName, coreapi.NeedGender, coreapi.NeedCitizenship, coreapi.NeedMaritalStatus, coreapi.NeedEducation, coreapi.NeedProfession, coreapi.NeedFamily}
)

// need gives the first one in the list that belongs to the other kind.
func need(list []coreapi.ClientNeed, company bool) coreapi.ClientNeed {
	other := forCompanies
	if company {
		other = forPersons
	}
	for _, x := range list {
		if slices.Contains(other, x) {
			return x
		}
	}
	return ""
}

func SaveRiskRules(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.RiskRules) (int, error) {
	if in.HighFrom <= in.MediumFrom {
		return 0, httpapi.Wrong("high_from", "order_wrong", "high begins above medium")
	}
	if in.MonthsHigh > in.MonthsMedium || in.MonthsMedium > in.MonthsLow {
		return 0, httpapi.Wrong("months_high", "order_wrong", "a higher risk is checked at least as often")
	}
	return saveRule(ctx, tx, c, "risk", "Risk of clients", firstRisk, in.Version, in, in)
}

func saveRule[T any](ctx context.Context, tx pgx.Tx, c change.Record, name, text string, first T, version int, in, keep T) (int, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7310042)`); err != nil {
		return 0, err
	}
	before, had, err := rule(ctx, tx, name, first)
	if err != nil {
		return 0, err
	}
	if had != version {
		return 0, record.Changed
	}
	if _, err := tx.Exec(ctx, `INSERT INTO clients.rule (name, version, content, change_id) VALUES ($1, $2, $3, $4)`, name, version+1, in, c.ID); err != nil {
		return 0, err
	}
	type line struct {
		Name  string `json:"name"`
		Rules any    `json:"rules"`
	}
	if err := audit.Changed(ctx, tx, c, audit.Line{Record: "clients.rule", Old: line{text, before}, New: line{text, keep}}); err != nil {
		return 0, err
	}
	// Every client gets level and risk by the new rules, in the background.
	if _, err := tx.Exec(ctx, `UPDATE clients.rework SET ended_at = clock_timestamp() WHERE ended_at IS NULL`); err != nil {
		return 0, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO clients.rework DEFAULT VALUES`)
	return version + 1, err
}

// facts is a client with everything that levels and risk depend on.
type facts struct {
	*client
	papers  []paper
	country coreapi.Country
	today   day.Date
}

func (f facts) company() bool { return f.kind == coreapi.ClientCompanyKind }

// identities are the papers that prove who a client is. A company needs each
// of them, a person one. Somebody from abroad needs one that is known abroad.
func (f facts) identities() (list []string) {
	abroad := f.details.Person != nil && f.details.Person.Citizenship != nil && *f.details.Person.Citizenship != f.country.Code
	var forAny []string
	for _, t := range f.country.Rules.IdTypes {
		switch {
		case (t.NeededFor == coreapi.Companies) != f.company():
		case abroad && t.NeededFor == coreapi.AnyClient:
			forAny = append(forAny, t.Name)
		default:
			list = append(list, t.Name)
		}
	}
	if list == nil {
		return forAny
	}
	return list
}

// hasPaper: a paper of which only the number is known proves nothing.
func (f facts) hasPaper(kind coreapi.ClientPaperKind, typ string) bool {
	return slices.ContainsFunc(f.papers, func(p paper) bool {
		return !p.old && len(p.files) > 0 && p.kind == kind && (typ == "" || value(p.typ) == typ)
	})
}

func (f facts) hasIdentity() bool {
	names := f.identities()
	lacks := func(name string) bool { return !f.hasPaper(coreapi.PaperIdentity, name) }
	switch {
	case names == nil:
		return f.hasPaper(coreapi.PaperIdentity, "")
	case f.company():
		return !slices.ContainsFunc(names, lacks)
	}
	return slices.ContainsFunc(names, func(name string) bool { return !lacks(name) })
}

// has says whether a client has something that a level needs.
func (f facts) has(n coreapi.ClientNeed) bool {
	d := f.details
	p, c, w := d.Person, d.Company, d.Work
	if p == nil {
		p = &coreapi.ClientPerson{}
	}
	if c == nil {
		c = &coreapi.ClientCompany{}
	}
	if w == nil {
		w = &coreapi.ClientWork{}
	}
	switch n {
	case coreapi.NeedMiddleName:
		return p.MiddleName != nil
	case coreapi.NeedLocalName:
		return f.local != nil
	case coreapi.NeedGender:
		return p.Gender != nil
	case coreapi.NeedCitizenship:
		return p.Citizenship != nil
	case coreapi.NeedMaritalStatus:
		return p.MaritalStatus != nil
	case coreapi.NeedEducation:
		return p.Education != nil
	case coreapi.NeedProfession:
		return p.Profession != nil
	case coreapi.NeedClassification:
		return d.Classification != nil
	case coreapi.NeedLanguage:
		return d.Language != nil
	case coreapi.NeedStaff:
		return f.staff != nil
	case coreapi.NeedPhone:
		return f.mobile != nil
	case coreapi.NeedEmail:
		return f.email != nil
	case coreapi.NeedAddress:
		return slices.ContainsFunc(d.Addresses, func(a coreapi.ClientAddress) bool {
			return a.Current && (len(value(a.Areas)) > 0 || a.City != nil || a.Street != nil)
		})
	case coreapi.NeedAddressPaper:
		return f.hasPaper(coreapi.PaperAddress, "")
	case coreapi.NeedIdentity:
		return f.hasIdentity()
	case coreapi.NeedPhoto:
		return f.hasPaper(coreapi.PaperPhoto, "")
	case coreapi.NeedSignature:
		return f.hasPaper(coreapi.PaperSignature, "")
	case coreapi.NeedIncomeSource:
		return w.IncomeSource != nil
	case coreapi.NeedIncomePaper:
		return f.hasPaper(coreapi.PaperIncome, "")
	case coreapi.NeedMonthlyIncome:
		return w.MonthlyIncome != nil
	case coreapi.NeedFamily:
		return len(d.Family) > 0
	case coreapi.NeedOwners:
		return len(d.Owners) > 0 // the form checks that they are the real ones
	case coreapi.NeedFoundedOn:
		return c.FoundedOn != nil
	case coreapi.NeedLegalForm:
		return c.LegalForm != nil
	case coreapi.NeedBusinessLine:
		return c.BusinessLine != nil
	}
	return false
}

var needText = map[coreapi.ClientNeed]string{
	coreapi.NeedMiddleName: "Middle name", coreapi.NeedLocalName: "Name in its own letters", coreapi.NeedGender: "Gender", coreapi.NeedCitizenship: "Citizenship",
	coreapi.NeedMaritalStatus: "Marital status", coreapi.NeedEducation: "Education", coreapi.NeedProfession: "Profession", coreapi.NeedClassification: "Classification",
	coreapi.NeedLanguage: "Language", coreapi.NeedStaff: "Somebody who looks after the client", coreapi.NeedPhone: "Mobile number", coreapi.NeedEmail: "Email address",
	coreapi.NeedAddress: "Address", coreapi.NeedAddressPaper: "Proof of the address", coreapi.NeedPhoto: "Photo", coreapi.NeedSignature: "Signature",
	coreapi.NeedIncomeSource: "Source of the money", coreapi.NeedIncomePaper: "Proof of the income", coreapi.NeedMonthlyIncome: "Monthly income", coreapi.NeedFamily: "Family",
	coreapi.NeedOwners: "Real owners", coreapi.NeedFoundedOn: "Day of the foundation", coreapi.NeedLegalForm: "Legal form", coreapi.NeedBusinessLine: "Business line",
}

func (f facts) text(n coreapi.ClientNeed) string {
	if n != coreapi.NeedIdentity {
		return needText[n]
	}
	names := f.identities()
	last, end := len(names)-1, " or "
	if f.company() {
		end = " and "
	}
	switch {
	case names == nil:
		return "A paper that proves the identity"
	case last > 0:
		names = []string{strings.Join(names[:last], ", ") + end + names[last]}
	}
	return "Identity: " + names[0]
}

func (f facts) without(needs []coreapi.ClientNeed) []coreapi.ClientMissing {
	out := []coreapi.ClientMissing{}
	for _, n := range needs {
		if !f.has(n) {
			out = append(out, coreapi.ClientMissing{Need: n, Text: f.text(n)})
		}
	}
	return out
}

func levelNeeds(l coreapi.ClientLevel, company bool) ([]coreapi.ClientNeed, bool) {
	if !company {
		return l.Person, true
	}
	return value(l.Company), l.Company != nil
}

// reaches gives the highest level whose needs are there, and what the next
// one still needs.
func (f facts) reaches(r coreapi.ClientRules) (level int, next []coreapi.ClientMissing) {
	for n, l := range r.Levels {
		needs, can := levelNeeds(l, f.company())
		if !can {
			continue
		}
		if missing := f.without(needs); len(missing) > 0 {
			return level, missing
		}
		level = n + 1
	}
	return level, []coreapi.ClientMissing{}
}

// missing is what a client must have in any case.
func (f facts) missing(r coreapi.ClientRules) []coreapi.ClientMissing {
	if f.company() {
		return f.lacks(r, r.LeastCompany)
	}
	return f.lacks(r, r.LeastPerson)
}

// lacks is what a client must have in any case or for a level.
func (f facts) lacks(r coreapi.ClientRules, level int) []coreapi.ClientMissing {
	needs, least := r.Person, r.LeastPerson
	if f.company() {
		needs, least = r.Company, r.LeastCompany
	}
	needs = slices.Clone(needs)
	for _, l := range r.Levels[:min(max(level, least), len(r.Levels))] {
		more, _ := levelNeeds(l, f.company())
		for _, x := range more {
			if !slices.Contains(needs, x) {
				needs = append(needs, x)
			}
		}
	}
	return f.without(needs)
}

// reasonAlike is only for the compliance office. Others must not learn that
// there was a question (rule R35).
const reasonAlike = "A name like one on a watch list"

// byCompliance is what everybody may see of a decision about a name.
const byCompliance = "Compliance office"

// risky adds the points and names the reasons.
func (f facts) risky(r coreapi.RiskRules) (coreapi.RiskLevel, []string) {
	points, reasons := 0, []string{}
	add := func(yes bool, n int, why string) {
		if yes && n > 0 {
			points += n
			reasons = append(reasons, fmt.Sprintf("%s (%d)", why, n))
		}
	}
	d := f.details
	abroad := slices.ContainsFunc(d.Addresses, func(a coreapi.ClientAddress) bool {
		return a.Current && a.Country != nil && *a.Country != f.country.Code
	}) ||
		slices.ContainsFunc(d.Owners, func(o coreapi.ClientOwner) bool { return o.Country != nil && *o.Country != f.country.Code })
	declared := false
	if p := d.Person; p != nil {
		abroad = abroad || p.Citizenship != nil && *p.Citizenship != f.country.Code
		declared = p.PublicOffice != nil
	}
	add(f.publicOffice || declared, r.Points.PublicOffice, "Public office")
	add(abroad, r.Points.Abroad, "From abroad")
	add(d.Work != nil && value(d.Work.MuchCash), r.Points.MuchCash, "Much cash")
	add(f.company(), r.Points.Company, "Company")
	add(f.today.Before(f.registeredOn.AddMonths(12)), r.Points.NewClient, "New client")
	add(f.alike, r.Points.AlikeName, reasonAlike)
	switch {
	case f.listed:
		return coreapi.RiskHigh, append(reasons, byCompliance)
	case points >= r.HighFrom:
		return coreapi.RiskHigh, reasons
	case points >= r.MediumFrom:
		return coreapi.RiskMedium, reasons
	}
	return coreapi.RiskLow, reasons
}

func checkDay(r coreapi.RiskRules, looked day.Date, risk coreapi.RiskLevel) day.Date {
	return looked.AddMonths(map[coreapi.RiskLevel]int{coreapi.RiskLow: r.MonthsLow, coreapi.RiskMedium: r.MonthsMedium, coreapi.RiskHigh: r.MonthsHigh}[risk])
}

// derive works out everything that follows from the data: level, risk, the day
// of the next check and the first end of a paper.
func (f facts) derive(r coreapi.ClientRules, risk coreapi.RiskRules) {
	if f.kind != coreapi.ClientPersonKind && !f.company() {
		return
	}
	reached, _ := f.reaches(r)
	if f.levelUntil != nil && (reached >= f.client.level || f.levelUntil.Before(f.today)) {
		f.levelUntil = nil
	}
	if f.levelUntil == nil {
		f.client.level = reached
	}
	f.client.level = min(f.client.level, len(r.Levels))
	f.incomplete = len(f.lacks(r, f.client.level)) > 0
	level, reasons := f.risky(risk)
	if f.riskByHand == nil || f.client.risk == nil || f.listed {
		f.client.risk, f.riskByHand = &level, nil
	}
	f.riskReasons = reasons
	if f.lookedOn == nil {
		f.lookedOn = &f.registeredOn
	}
	f.checkOn = ptr(checkDay(risk, *f.lookedOn, *f.client.risk))
	f.paperUntil = nil
	for _, p := range f.papers {
		if !p.old && p.validUntil != nil && p.kind != coreapi.PaperOther && (f.paperUntil == nil || p.validUntil.Before(*f.paperUntil)) {
			f.paperUntil = p.validUntil
		}
	}
}

// Rework gives every client level and risk by the newest rules, some at a
// time. It says whether there is more to do.
func Rework(ctx context.Context, i *program.Institution, businessDate change.BusinessDate) (more bool, err error) {
	keys, err := i.Keys(ctx)
	if err != nil {
		return false, err
	}
	return more, pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		var round uuid.UUID
		var after *uuid.UUID
		err := tx.QueryRow(ctx, `SELECT id, after_id FROM clients.rework WHERE ended_at IS NULL FOR UPDATE SKIP LOCKED`).Scan(&round, &after)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		list, err := read(ctx, tx, `WHERE ($1::uuid IS NULL OR c.id > $1) AND c.kind IN ('person', 'company') AND c.status IN ('pending', 'active') ORDER BY c.id LIMIT 200 FOR UPDATE`, after)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			_, err := tx.Exec(ctx, `UPDATE clients.rework SET ended_at = clock_timestamp() WHERE id = $1`, round)
			return err
		}
		more = true
		date, err := businessDate(ctx, tx)
		if err != nil {
			return err
		}
		changed, err := again(ctx, tx, keys, date, list, func() (change.Record, error) {
			return change.OnServer(ctx, tx, action.Name("clients.rule.apply"), date, change.ServerWork)
		})
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE clients.rework SET after_id = $2, changed = changed + $3 WHERE id = $1`, round, list[len(list)-1].id, changed)
		return err
	})
}

// again derives clients again and saves those that differ. The change is made
// only when there is one.
func again(ctx context.Context, tx pgx.Tx, keys *personal.Keys, today day.Date, list []client, start func() (change.Record, error)) (changed int, err error) {
	rules, err := Rules(ctx, tx)
	if err != nil {
		return 0, err
	}
	risk, err := RiskRules(ctx, tx)
	if err != nil {
		return 0, err
	}
	places := places{}
	var c change.Record
	for n := range list {
		now := &list[n]
		before := *now
		f := facts{client: now, today: today}
		if f.papers, err = papers(ctx, tx, now.id); err != nil {
			return changed, err
		}
		if f.country, err = places.country(ctx, tx, now.office); err != nil {
			return changed, err
		}
		f.derive(rules, risk)
		if !before.differs(*now) {
			continue
		}
		if changed == 0 {
			if c, err = start(); err != nil {
				return changed, err
			}
		}
		changed++
		if err := now.save(ctx, tx, c, keys, &before); err != nil {
			return changed, err
		}
	}
	return changed, nil
}

// differs looks only at what is derived.
func (c client) differs(o client) bool {
	date := func(d *day.Date) string { return value(d).String() }
	return c.level != o.level || date(c.levelUntil) != date(o.levelUntil) || c.incomplete != o.incomplete || value(c.risk) != value(o.risk) || !slices.Equal(c.riskReasons, o.riskReasons) || date(c.checkOn) != date(o.checkOn) || date(c.paperUntil) != date(o.paperUntil)
}

// subjects are the names that are compared with the watch lists.
func (c client) subjects(country string) []watch.Subject {
	d := c.details
	first := watch.Subject{Record: c.id, Office: c.office, Name: c.name, BornOn: c.bornOn, Country: &country, Company: c.kind == coreapi.ClientCompanyKind}
	if d.Person != nil && d.Person.Citizenship != nil {
		first.Country = d.Person.Citizenship
	}
	out := []watch.Subject{first}
	for _, o := range d.Owners {
		out = append(out, watch.Subject{Record: c.id, Part: &o.Id, Office: c.office, Name: o.Name, BornOn: o.BornOn, Country: o.Country})
	}
	return out
}

// ReasonsForAll leaves out what only the compliance office may see.
func ReasonsForAll(reasons []string) []string {
	return slices.DeleteFunc(slices.Clone(reasons), func(r string) bool { return strings.HasPrefix(r, reasonAlike) })
}
