package loans

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/collateral"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/groups"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// at gives a problem of a product the place where the form has the field.
func at(err error, places map[string]string) error {
	var why httpapi.Problem
	if errors.As(err, &why) {
		if place, known := places[why.Field]; known {
			why.Field = place
			return why
		}
	}
	return err
}

// text takes an empty text for none.
func text(t *string) *string {
	if t == nil || strings.TrimSpace(*t) == "" {
		return nil
	}
	return t
}

// Save makes an application or changes one that nobody decided yet.
func Save(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID, in coreapi.LoanApplicationInput) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	var before *application
	if in.Version > 0 {
		var err error
		if before, err = held(ctx, tx, id, in.Version); err != nil {
			return 0, err
		}
		if before.decided() {
			return 0, errDecided
		}
		if before.client != in.ClientId {
			return 0, httpapi.Wrong("client_id", "client_stays", "make a new application for another client")
		}
	}
	a, _, err := form(ctx, tx, k, r.BusinessDate, before, in)
	if err != nil {
		return 0, err
	}
	a.id = id
	if err := files.Attach(ctx, tx, r, "files", Record, id, a.files); err != nil {
		return 0, err
	}
	return a.save(ctx, tx, r, before, nil)
}

func value3(ids *[]uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return *ids
}

// held reads an application for a change and keeps others waiting.
func held(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int) (*application, error) {
	if _, err := tx.Exec(ctx, `SELECT FROM loans.application WHERE id = $1 FOR UPDATE`, id); err != nil {
		return nil, err
	}
	a, err := seen(ctx, tx, id)
	switch {
	case err != nil:
		return nil, err
	case a.version != version:
		return nil, record.Changed
	case !a.isOpen():
		return nil, errStage
	}
	return a, nil
}

// facts is what an application is worked out from, beside the form.
type facts struct {
	today    day.Date
	currency money.Currency
	policy   products.LoanPolicy
	rules    coreapi.LoanRules
	kind     coreapi.ClientKind
	who      map[uuid.UUID]clients.Short
	people   map[uuid.UUID]coreapi.ClientFull // the borrowers
	things   map[uuid.UUID]coreapi.Collateral // the securities
	terms    []coreapi.LoanAnswer             // for each part
	place    map[uuid.UUID]int                // of a client among the parts
	numbers  map[uuid.UUID]int                // which loan it is for each client
	olds     []*loan                          // that this one pays back
	gone     []uuid.UUID                      // applications that are over with them
}

// bureau checks what is written about the credit bureau: nobody is asked about
// without the yes of the client.
func (p part) bureau(field func(string) string, today day.Date) error {
	switch {
	case p.bureauAgreed != nil && today.Before(*p.bureauAgreed):
		return httpapi.Wrong(field("bureau_agreed_on"), "date_wrong", "this day has not come yet")
	case p.bureauAsked == nil && p.bureauSays == nil:
		return nil
	case p.bureauAgreed == nil:
		return httpapi.Wrong(field("bureau_agreed_on"), "consent_missing", "the credit bureau is asked only when the client agreed; write down the day")
	case p.bureauSays == nil:
		return httpapi.Wrong(field("bureau_says"), "field_missing", "write down what the bureau answered")
	case p.bureauAsked == nil:
		return httpapi.Wrong(field("bureau_asked_on"), "field_missing", "say on which day the bureau answered")
	case today.Before(*p.bureauAsked) || p.bureauAsked.Before(*p.bureauAgreed):
		return httpapi.Wrong(field("bureau_asked_on"), "date_wrong", "the answer comes after the yes of the client, and not after today")
	}
	return nil
}

// form brings an application from the form, with its terms.
func form(ctx context.Context, q database.Querier, k *personal.Keys, today day.Date, before *application, in coreapi.LoanApplicationInput) (a application, f facts, err error) {
	texts := map[string]*string{}
	for name, t := range map[string]**string{"sector": &in.Sector, "employer": &in.Employer, "note": &in.Note} {
		if *t = text(*t); *t != nil {
			texts[name] = *t
		}
	}
	for n := range in.Members {
		if m := &in.Members[n]; text(m.Purpose) == nil {
			m.Purpose = nil
		} else {
			texts[fmt.Sprintf("members.%d.purpose", n)] = m.Purpose
		}
		if m := &in.Members[n]; text(m.BureauSays) == nil {
			m.BureauSays = nil
		} else {
			texts[fmt.Sprintf("members.%d.bureau_says", n)] = m.BureauSays
		}
	}
	if in.Note != nil {
		note := strings.ReplaceAll(*in.Note, "\n", " ") // it is one text for the second person
		in.Note, texts["note"] = &note, &note
	}
	if err := record.Texts(texts); err != nil {
		return a, f, err
	}
	who, err := clients.Open(ctx, q, in.ClientId)
	if err != nil {
		return a, f, onField(err, "client_id")
	}
	if who.Kind == coreapi.ClientCenterKind {
		return a, f, httpapi.Wrong("client_id", "kind_wrong", "a center has no loans; its groups do")
	}
	a = application{client: in.ClientId, office: who.Office, officer: in.OfficerId, owner: in.OfficerId, product: in.ProductId, count: in.Count, payoutOn: in.PayoutOn, firstOn: in.FirstOn,
		sector: in.Sector, employer: in.Employer, note: in.Note, files: in.Files, replaces: value3(in.Replaces), stage: coreapi.StageContact, stageOn: today, askedOn: today}
	if before != nil {
		a.number, a.owner, a.stage, a.stageOn, a.askedOn, a.version = before.number, before.owner, before.stage, before.stageOn, before.askedOn, before.version
	}
	if before == nil || before.officer != in.OfficerId {
		if err := organisation.OfficerFor(ctx, q, "officer_id", in.OfficerId, a.office); err != nil {
			return a, f, err
		}
	}
	if a.payoutOn.Before(today) {
		return a, f, httpapi.Wrong("payout_on", "date_wrong", "this day is over")
	}
	if today.AddMonths(12).Before(a.payoutOn) {
		return a, f, httpapi.Wrong("payout_on", "date_wrong", "this is more than a year away")
	}
	if in.Rate != nil {
		rate, err := decimal.NewFromString(*in.Rate)
		if err != nil {
			return a, f, err // the agreement has checked it
		}
		a.rate = &rate
	}
	lists, err := products.Choices(ctx, q)
	if err != nil {
		return a, f, err
	}
	choice := func(field, list string, t *string) error {
		values, known := lists[list]
		if t == nil || !known || slices.Contains(values, *t) {
			return nil
		}
		if before != nil && (before.sector != nil && *before.sector == *t || slices.ContainsFunc(before.parts, func(p part) bool { return p.purpose != nil && *p.purpose == *t }) ||
			slices.ContainsFunc(before.guarantors, func(g guarantor) bool { return g.relationship == *t })) {
			return nil // it was a choice when it was written
		}
		return httpapi.Wrong(field, "not_in_list", "this is not one of the choices")
	}
	if err := choice("sector", "business_line", a.sector); err != nil {
		return a, f, err
	}
	if f, err = factsOf(ctx, q, today, a); err != nil {
		return a, f, err
	}
	a.currency = f.currency.Code()
	amount := func(field string, t *string) (*decimal.Decimal, error) {
		if t == nil {
			return nil, nil
		}
		v, err := money.Parse(*t, f.currency)
		if err != nil {
			return nil, httpapi.Wrong(field, "too_many_decimals", fmt.Sprintf("at most %d digits after the point", f.currency.Decimals()))
		}
		return ptr(v.Decimal()), nil
	}
	more := func(field string, t string) (decimal.Decimal, error) {
		v, err := amount(field, &t)
		if err != nil {
			return decimal.Zero, err
		}
		if !v.IsPositive() {
			err = httpapi.Wrong(field, "field_wrong", "this must be more than zero")
		}
		return *v, err
	}

	// Who gets a loan.
	members := []uuid.UUID{a.client}
	if who.Kind == coreapi.ClientGroupKind {
		if members, err = groups.Members(ctx, q, a.client); err != nil {
			return a, f, err
		}
	} else if len(in.Members) != 1 {
		return a, f, httpapi.Wrong("members", "one_borrower", "a loan for a person or a company has one borrower")
	}
	for n, m := range in.Members {
		field := func(name string) string { return fmt.Sprintf("members.%d.%s", n, name) }
		if !slices.Contains(members, m.ClientId) {
			return a, f, httpapi.Wrong(field("client_id"), "not_a_member", "this client is not a member of the group now")
		}
		if slices.ContainsFunc(a.parts, func(p part) bool { return p.client == m.ClientId }) {
			return a, f, httpapi.Wrong(field("client_id"), "row_twice", "this member is there twice")
		}
		if err := choice(field("purpose"), "purpose", m.Purpose); err != nil {
			return a, f, err
		}
		p := part{client: m.ClientId, purpose: m.Purpose, bureauAgreed: m.BureauAgreedOn, bureauAsked: m.BureauAskedOn, bureauSays: m.BureauSays}
		if err := p.bureau(field, today); err != nil {
			return a, f, err
		}
		if p.asked, err = more(field("amount"), m.Amount); err != nil {
			return a, f, err
		}
		for name, x := range map[string]struct {
			from *string
			to   **decimal.Decimal
		}{"income": {m.Income, &p.income}, "expenses": {m.Expenses, &p.expenses}, "other_loans": {m.OtherLoans, &p.others}} {
			if *x.to, err = amount(field(name), x.from); err != nil {
				return a, f, err
			}
		}
		a.parts = append(a.parts, p)
	}
	for n, g := range in.Guarantors {
		field := func(name string) string { return fmt.Sprintf("guarantors.%d.%s", n, name) }
		s, err := clients.Open(ctx, q, g.ClientId)
		if err != nil {
			return a, f, onField(err, field("client_id"))
		}
		switch {
		case s.Kind != coreapi.ClientPersonKind && s.Kind != coreapi.ClientCompanyKind:
			return a, f, httpapi.Wrong(field("client_id"), "kind_wrong", "a guarantor is a person or a company")
		case slices.ContainsFunc(a.parts, func(p part) bool { return p.client == g.ClientId }):
			return a, f, httpapi.Wrong(field("client_id"), "own_guarantor", "nobody can be the guarantor of the own loan")
		case slices.ContainsFunc(a.guarantors, func(o guarantor) bool { return o.client == g.ClientId }):
			return a, f, httpapi.Wrong(field("client_id"), "row_twice", "this guarantor is there twice")
		}
		if err := choice(field("relationship"), "guarantor", &in.Guarantors[n].Relationship); err != nil {
			return a, f, err
		}
		sum, err := more(field("amount"), g.Amount)
		if err != nil {
			return a, f, err
		}
		a.guarantors = append(a.guarantors, guarantor{g.ClientId, sum, g.Relationship, g.Answer})
	}
	for n, x := range in.Security {
		field := func(name string) string { return fmt.Sprintf("security.%d.%s", n, name) }
		if _, err := clients.Open(ctx, q, x.ClientId); err != nil {
			return a, f, onField(err, field("client_id"))
		}
		if slices.ContainsFunc(a.security, func(o security) bool { return o.item == x.ItemId }) {
			return a, f, httpapi.Wrong(field("item_id"), "row_twice", "this is there twice")
		}
		thing, err := thingOf(ctx, q, x.ClientId, x.ItemId)
		if err != nil {
			return a, f, err
		}
		if thing == nil || thing.Status != coreapi.CollateralHere {
			return a, f, httpapi.Wrong(field("item_id"), "security_gone", "this is not among the securities of this client now")
		}
		if thing.Type.Currency != a.currency {
			return a, f, httpapi.Wrong(field("item_id"), "other_currency", "its value is in another currency than the loan")
		}
		sum, err := more(field("amount"), x.Amount)
		if err != nil {
			return a, f, err
		}
		a.security = append(a.security, security{x.ItemId, x.ClientId, thing.Name, sum})
	}
	if err := f.look(ctx, q, k, &a); err != nil {
		return a, f, err
	}
	if err := a.fits(f.olds); err != nil {
		return a, f, err
	}
	return a, f, f.work(ctx, q, &a, func(n int, name string) string {
		if name == "amount" {
			return fmt.Sprintf("members.%d.amount", n)
		}
		return name
	})
}

// onField says which client of a form cannot be taken.
func onField(err error, field string) error {
	var why httpapi.Problem
	if errors.As(err, &why) && why.Field == "" {
		why.Field, why.Status = field, httpapi.Wrong(field, why.Code, why.Message).Status
		return why
	}
	return err
}

func thingOf(ctx context.Context, q database.Querier, client, id uuid.UUID) (*coreapi.Collateral, error) {
	list, err := collateral.List(ctx, q, client)
	if err != nil {
		return nil, err
	}
	if n := slices.IndexFunc(list.Items, func(c coreapi.Collateral) bool { return c.Id == id }); n >= 0 {
		return &list.Items[n], nil
	}
	return nil, nil
}
