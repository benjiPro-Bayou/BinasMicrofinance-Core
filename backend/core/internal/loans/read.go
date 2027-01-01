package loans

import (
	"context"
	"errors"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
)

// within gives the offices of a list: those the person may see, and of them
// the ones below another office. Nothing means all.
func within(ctx context.Context, q database.Querier, below *uuid.UUID) ([]uuid.UUID, error) {
	offices := reach.List(ctx)
	if below == nil {
		return offices, nil
	}
	list, err := organisation.OfficesBelow(ctx, q, *below)
	if err != nil {
		return nil, err
	}
	return reach.Both(offices, append(list, *below)), nil
}

// List gives the applications, the newest first.
func List(ctx context.Context, q database.Querier, k *personal.Keys, p coreapi.ListLoanApplicationsParams) (out coreapi.LoanApplicationList, err error) {
	out.Items = []coreapi.LoanApplication{}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	offices, err := within(ctx, q, p.Below)
	if err != nil {
		return out, err
	}
	stages := open
	if p.Stage != nil {
		if !p.Stage.Valid() {
			return out, httpapi.Wrong("stage", "field_wrong", "there is no such stage")
		}
		stages = []coreapi.LoanStage{*p.Stage}
	}
	var number *int64
	var found []uuid.UUID
	if t := text(p.Search); t != nil {
		if n, err := strconv.ParseInt(*t, 10, 64); err == nil {
			number = &n
		}
		answer, err := clients.Search(ctx, q, k, *t)
		if err != nil {
			return out, err
		}
		found = []uuid.UUID{}
		for _, f := range answer.Items {
			found = append(found, f.Id)
		}
	}
	where := `WHERE a.stage = ANY($1) AND ($2::uuid[] IS NULL OR a.office_id = ANY($2)) AND ($3::uuid IS NULL OR a.owner_id = $3)
		AND ($4::uuid IS NULL OR a.client_id = $4 OR EXISTS (SELECT FROM loans.part p WHERE p.application_id = a.id AND p.client_id = $4) OR EXISTS (SELECT FROM loans.guarantor g WHERE g.application_id = a.id AND g.client_id = $4))
		AND ($5::uuid[] IS NULL OR a.number = $6 OR a.client_id = ANY($5) OR EXISTS (SELECT FROM loans.part p WHERE p.application_id = a.id AND p.client_id = ANY($5)))`
	args := []any{stages, offices, p.Owner, p.Client, found, number}
	if err := q.QueryRow(ctx, `SELECT count(*) FROM (SELECT FROM loans.application a `+where+` LIMIT $7) x`, append(args, listing.MostCounted)...).Scan(&out.Count); err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	list, err := read(ctx, q, where+` AND ($7::uuid IS NULL OR a.id < $7) ORDER BY a.id DESC LIMIT $8`, append(args, after, limit+1)...)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].id}.Text()
	}
	out.Items, err = show(ctx, q, list)
	return out, err
}

// show gives applications as a list has them.
func show(ctx context.Context, q database.Querier, list []application) ([]coreapi.LoanApplication, error) {
	out := make([]coreapi.LoanApplication, len(list))
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	var ids, who, others, items []uuid.UUID
	for _, a := range list {
		ids, who, items = append(ids, a.id), append(who, a.client), append(items, a.product)
		others = append(others, a.office, a.owner, a.officer)
	}
	known, err := clients.Shorts(ctx, q, who)
	if err != nil {
		return nil, err
	}
	names, err := organisation.RecordNames(ctx, q, others)
	if err != nil {
		return nil, err
	}
	kinds, err := products.Names(ctx, q, items)
	if err != nil {
		return nil, err
	}
	type sum struct {
		amount decimal.Decimal
		count  int
	}
	sums := map[uuid.UUID]sum{}
	rows, err := q.Query(ctx, `SELECT application_id, sum(coalesce(approved, asked)) FILTER (WHERE answer IS DISTINCT FROM 'no'), count(*) FROM loans.part WHERE application_id = ANY($1) GROUP BY application_id`, ids)
	if err != nil {
		return nil, err
	}
	var id uuid.UUID
	var amount *decimal.Decimal
	var count int
	if _, err := pgx.ForEachRow(rows, []any{&id, &amount, &count}, func() error { sums[id] = sum{value(amount), count}; return nil }); err != nil {
		return nil, err
	}
	places := map[string]int32{}
	for n, a := range list {
		if _, there := places[a.currency]; !there {
			currency, err := organisation.Currency(ctx, q, a.currency)
			if err != nil {
				return nil, err
			}
			places[a.currency] = int32(currency.Decimals())
		}
		named := func(id uuid.UUID) coreapi.Named { return coreapi.Named{Id: id, Name: names[id]} }
		c := known[a.client]
		out[n] = coreapi.LoanApplication{Id: a.id, Number: a.number, Client: coreapi.Named{Id: a.client, Name: c.Name}, Kind: c.Kind, Office: named(a.office), Product: coreapi.Named{Id: a.product, Name: kinds[a.product]},
			Currency: a.currency, Amount: sums[a.id].amount.StringFixed(places[a.currency]), Members: sums[a.id].count, Stage: a.stage, StageSince: a.stageOn, Days: a.stageOn.DaysTo(today), Owner: named(a.owner), Officer: named(a.officer), AskedOn: a.askedOn}
	}
	return out, nil
}

// Form gives the lists that somebody chooses from in an application.
func Form(ctx context.Context, q database.Querier) (out coreapi.LoanApplicationForm, err error) {
	all, err := products.Choices(ctx, q)
	out.Lists = map[string][]string{}
	for _, name := range []string{"purpose", "guarantor", "business_line"} {
		if values, known := all[name]; known {
			out.Lists[name] = values
		}
	}
	return out, err
}

// Summary counts the applications in each stage that is not over.
func Summary(ctx context.Context, q database.Querier, below *uuid.UUID) (out coreapi.LoanApplicationSummary, err error) {
	out.Stages = []coreapi.LoanStageCount{}
	offices, err := within(ctx, q, below)
	if err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	for _, s := range open {
		x := coreapi.LoanStageCount{Stage: s}
		var since *day.Date
		if err := q.QueryRow(ctx, `SELECT count(*), min(stage_on) FROM (SELECT stage_on FROM loans.application WHERE stage = '`+string(s)+`' AND ($1::uuid[] IS NULL OR office_id = ANY($1)) ORDER BY id LIMIT $2) x`,
			offices, listing.MostCounted).Scan(&x.Count, &since); err != nil {
			return out, err
		}
		if since != nil {
			x.Longest = since.DaysTo(today)
		}
		out.Stages = append(out.Stages, x)
	}
	return out, nil
}

// Check works out an application that is not saved yet.
func Check(ctx context.Context, q database.Querier, k *personal.Keys, in coreapi.LoanApplicationInput) (out coreapi.LoanApplicationChecked, err error) {
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	a, f, err := form(ctx, q, k, today, nil, in)
	if err != nil {
		return out, err
	}
	l, err := look(ctx, q, &a, &f)
	if err != nil {
		return out, err
	}
	return coreapi.LoanApplicationChecked{Currency: a.currency, Amount: a.total().StringFixed(int32(f.currency.Decimals())), Members: l.members(), Checks: l.checks(), Committee: l.has(coreapi.CheckHigher) != nil}, nil
}

func (l *looker) members() []coreapi.LoanMember {
	places := int32(l.f.currency.Decimals())
	out := make([]coreapi.LoanMember, len(l.a.parts))
	for n, p := range l.a.parts {
		who := l.f.who[p.client]
		x := coreapi.LoanMember{Client: coreapi.Named{Id: p.client, Name: who.Name}, Number: who.Number, Asked: p.asked.StringFixed(places), Purpose: p.purpose, Debt: l.debt[p.client],
			Answer: p.answer, AnsweredOn: p.answeredOn, Language: p.language, ReadOut: p.readOut, BureauAgreedOn: p.bureauAgreed, BureauAskedOn: p.bureauAsked, BureauSays: p.bureauSays}
		if p.approved != nil {
			x.Approved = ptr(p.approved.StringFixed(places))
		}
		if n < len(l.f.terms) {
			x.Terms = l.f.terms[n]
		} else {
			x.Terms = coreapi.LoanAnswer{Currency: l.a.currency, Unit: coreapi.LoanMonths, Installments: []coreapi.LoanInstallment{}, Later: []string{}, StartFees: []coreapi.LoanStartFee{}}
		}
		out[n] = x
	}
	return out
}

// Get gives everything about one application. Until it is decided its terms
// and checks are those of now.
func Get(ctx context.Context, q database.Querier, k *personal.Keys, id uuid.UUID) (out coreapi.LoanApplicationFull, err error) {
	a, err := seen(ctx, q, id)
	if err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	short, err := show(ctx, q, []application{*a})
	if err != nil {
		return out, err
	}
	out = coreapi.LoanApplicationFull{Application: short[0], Version: a.version, Committee: a.committee, Condition: a.condition, Reason: a.reason, ApprovedOn: a.approvedOn, OfferUntil: a.offerUntil,
		Checks: []coreapi.LoanCheck{}, Guarantors: []coreapi.LoanGuarantor{}, Security: []coreapi.LoanSecurity{}, Files: []coreapi.File{}, Steps: []coreapi.LoanStep{}, MayChange: a.isOpen() && !a.decided()}
	f := facts{today: today}
	if f.currency, err = organisation.Currency(ctx, q, a.currency); err != nil {
		return out, err
	}
	if f.rules, err = Rules(ctx, q); err != nil {
		return out, err
	}
	kept := make([]part, len(a.parts))
	copy(kept, a.parts)
	if err := f.look(ctx, q, k, a); err != nil {
		return out, err
	}
	l := &looker{ctx: ctx, q: q, a: a, f: &f, debt: map[uuid.UUID]*coreapi.LoanDebt{}, used: map[uuid.UUID]decimal.Decimal{}}
	if out.MayChange {
		now, err := factsOf(ctx, q, today, *a)
		if err == nil {
			f.policy = now.policy
			err = f.work(ctx, q, a, func(_ int, name string) string { return name })
		}
		var why httpapi.Problem
		switch {
		case errors.As(err, &why):
			f.terms, out.Problem = nil, &why.Message
			a.parts = kept
		case err != nil:
			return out, err
		default:
			if l, err = look(ctx, q, a, &f); err != nil {
				return out, err
			}
			out.Checks, out.Committee = l.checks(), l.has(coreapi.CheckHigher) != nil
		}
	} else if a.parts = kept; a.parts[0].contract != nil {
		for _, p := range a.parts {
			terms, err := products.Explain(*p.contract, *p.from)
			if err != nil {
				return out, err
			}
			f.terms = append(f.terms, terms)
		}
		if err := errors.Join(l.income(), l.taken()); err != nil {
			return out, err
		}
	}
	if out.Replaces, err = f.shownOlds(ctx, q); err != nil {
		return out, err
	}
	out.Members = l.members()
	out.Details = a.input()
	places := int32(f.currency.Decimals())
	for _, g := range a.guarantors {
		who := f.who[g.client]
		out.Guarantors = append(out.Guarantors, coreapi.LoanGuarantor{Client: coreapi.Named{Id: g.client, Name: who.Name}, Number: who.Number, Amount: g.amount.StringFixed(places), Relationship: g.relationship, Answer: g.answer})
	}
	for _, s := range a.security {
		x := coreapi.LoanSecurity{Owner: coreapi.Named{Id: s.client, Name: f.who[s.client].Name}, ItemId: s.item, Name: s.name, Amount: s.amount.StringFixed(places), OtherLoans: l.used[s.item].StringFixed(places)}
		if thing, there := f.things[s.item]; there {
			x.Name, x.Type, x.Value, x.Lending, x.InsuredUntil, x.ValueUntil = thing.Name, thing.Type.Name, thing.Value, thing.Lending, thing.InsuredUntil, thing.ValueUntil
		}
		out.Security = append(out.Security, x)
	}
	ids := a.files
	for _, p := range a.parts {
		ids = append(ids, p.files...)
	}
	known, err := files.Facts(ctx, q, ids)
	if err != nil {
		return out, err
	}
	for _, id := range ids {
		out.Files = append(out.Files, known[id])
	}
	out.Steps, err = steps(ctx, q, id)
	return out, err
}

// input gives an application back as the form has it.
func (a application) input() coreapi.LoanApplicationInput {
	in := coreapi.LoanApplicationInput{Version: a.version, ClientId: a.client, ProductId: a.product, OfficerId: a.officer, Count: a.count, PayoutOn: a.payoutOn, FirstOn: a.firstOn, Sector: a.sector, Employer: a.employer, Note: a.note,
		Files: a.files, Members: []coreapi.LoanMemberInput{}, Guarantors: []coreapi.LoanGuarantorInput{}, Security: []coreapi.LoanSecurityInput{}}
	written := func(d *decimal.Decimal) *string {
		if d == nil {
			return nil
		}
		return ptr(d.String())
	}
	if len(a.replaces) > 0 {
		in.Replaces = &a.replaces
	}
	in.Rate = written(a.rate)
	for _, p := range a.parts {
		in.Members = append(in.Members, coreapi.LoanMemberInput{ClientId: p.client, Amount: p.asked.String(), Purpose: p.purpose, Income: written(p.income), Expenses: written(p.expenses), OtherLoans: written(p.others),
			BureauAgreedOn: p.bureauAgreed, BureauAskedOn: p.bureauAsked, BureauSays: p.bureauSays})
	}
	for _, g := range a.guarantors {
		in.Guarantors = append(in.Guarantors, coreapi.LoanGuarantorInput{ClientId: g.client, Amount: g.amount.String(), Relationship: g.relationship, Answer: g.answer})
	}
	for _, s := range a.security {
		in.Security = append(in.Security, coreapi.LoanSecurityInput{ClientId: s.client, ItemId: s.item, Amount: s.amount.String()})
	}
	return in
}

// steps gives each stage with who worked on it. By holds the key of the user.
func steps(ctx context.Context, q database.Querier, id uuid.UUID) ([]coreapi.LoanStep, error) {
	rows, err := q.Query(ctx, `SELECT stage, owner_id, on_day, user_id::text, reason FROM loans.step WHERE application_id = $1 ORDER BY id DESC LIMIT 200`, id)
	if err != nil {
		return nil, err
	}
	var owners []uuid.UUID
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (s coreapi.LoanStep, err error) {
		err = r.Scan(&s.Stage, &s.Owner.Id, &s.On, &s.By, &s.Reason)
		owners = append(owners, s.Owner.Id)
		return s, err
	})
	if err != nil {
		return nil, err
	}
	names, err := organisation.RecordNames(ctx, q, owners)
	for n := range out {
		out[n].Owner.Name = names[out[n].Owner.Id]
	}
	return out, err
}

// HasFile says whether a paper belongs to an application that the person may
// see.
func HasFile(ctx context.Context, q database.Querier, id, file uuid.UUID) (bool, error) {
	if _, err := seen(ctx, q, id); err != nil {
		return false, err
	}
	return files.Belongs(ctx, q, Record, id, file)
}
