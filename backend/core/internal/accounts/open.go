package accounts

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

func short(id uuid.UUID, s clients.Short) coreapi.AccountClientShort {
	return coreapi.AccountClientShort{Id: id, Name: s.Name, Number: s.Number, Kind: s.Kind}
}

// holder reads a client who wants an account.
func holder(ctx context.Context, q database.Querier, id uuid.UUID) (clients.Holder, error) {
	found, err := clients.Holders(ctx, q, []uuid.UUID{id})
	if err != nil {
		return clients.Holder{}, err
	}
	h, there := found[id]
	if !there {
		return h, record.NotFound
	}
	return h, reach.Check(ctx, h.Office)
}

// whyNot says in words what keeps a client from this kind of account.
func whyNot(t products.AccountType, h clients.Holder, today day.Date) []string {
	out := []string{}
	no := func(wrong bool, text string, args ...any) {
		if wrong {
			out = append(out, fmt.Sprintf(text, args...))
		}
	}
	no(h.Status != coreapi.ClientActive, "The client is not active yet.")
	person := h.Kind == coreapi.ClientPersonKind
	no(person && !t.Person, "Not for a person.")
	no(h.Kind == coreapi.ClientCompanyKind && !t.Company, "Not for a company.")
	no((h.Kind == coreapi.ClientGroupKind || h.Kind == coreapi.ClientCenterKind) && !t.Group, "Not for a group.")
	if person && t.GuardianUntil == 0 { // the ages of a child count for the child
		no((t.AgeLeast > 0 || t.AgeMost > 0) && h.BornOn == nil, "The birth date is missing.")
		if h.BornOn != nil {
			age := h.BornOn.YearsTo(today)
			no(age < t.AgeLeast, "The client is younger than %d.", t.AgeLeast)
			no(t.AgeMost > 0 && age > t.AgeMost, "The client is older than %d.", t.AgeMost)
		}
		no(t.Gender != "" && !strings.EqualFold(t.Gender, h.Gender), "Only for clients with the gender %s.", t.Gender)
	}
	no(t.Classification != "" && !strings.EqualFold(t.Classification, h.Classification), "Only for clients with the classification %s.", t.Classification)
	no((person || h.Kind == coreapi.ClientCompanyKind) && h.Level < t.LevelLeast, "The client needs level %d.", t.LevelLeast)
	return out
}

// Form gives the products that a client can open, and why not the others.
func Form(ctx context.Context, q database.Querier, client uuid.UUID, kind coreapi.AccountKind) (out coreapi.AccountForm, err error) {
	h, err := holder(ctx, q, client)
	if err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	offices, err := organisation.OfficeNames(ctx, q, []uuid.UUID{h.Office})
	if err != nil {
		return out, err
	}
	list, err := products.AccountProducts(ctx, q, string(kind), today)
	if err != nil {
		return out, err
	}
	out = coreapi.AccountForm{Client: short(client, h.Short), Office: coreapi.Named{Id: h.Office, Name: offices[h.Office]}, Items: []coreapi.AccountChoice{}}
	for _, t := range list {
		if !t.Open {
			continue
		}
		places := int32(t.Currency.Decimals())
		x := coreapi.AccountChoice{Id: t.Product, Name: t.Name, Currency: t.Currency.Code(), WhyNot: whyNot(t.Type, h, today), Rate: t.Rule.Bands[0].Rate.String(), OpeningLeast: t.OpeningLeast.StringFixed(places),
			BalanceLeast: t.BalanceLeast.StringFixed(places), OverdraftMost: t.OverdraftMost.StringFixed(places), OwnersLeast: t.Type.OwnersLeast, OwnersMost: t.Type.OwnersMost, Signing: coreapi.SigningRule(t.Type.Signing),
			Signers: t.Type.Signers, Child: t.Type.GuardianUntil > 0, Goal: t.Type.Withdraw == "goal"}
		if t.Type.AllAbove.IsPositive() {
			x.AllAbove = ptr(t.Type.AllAbove.String())
		}
		if d := t.Deposit; d != nil {
			who := saver(h, today)
			y := coreapi.TermChoice{Usual: d.Usual.StringFixed(places), TermLeast: d.TermLeast, TermMost: d.TermMost, Unit: coreapi.AccountUnit(d.Unit), OnEnd: coreapi.TermEnd(d.Renewal), Chart: []coreapi.TermRate{}}
			if d.Least.IsPositive() {
				y.Least = ptr(d.Least.StringFixed(places))
			}
			if d.Most.IsPositive() {
				y.Most = ptr(d.Most.StringFixed(places))
			}
			if d.TermStep > 0 {
				y.TermStep = &d.TermStep
			}
			if d.Every > 0 {
				y.Every, y.EveryUnit = &d.Every, ptr(coreapi.AccountUnit(d.EveryUnit))
			}
			for _, row := range d.Chart(who) {
				z := coreapi.TermRate{TermFrom: row.TermFrom, AmountFrom: row.AmountFrom.StringFixed(places), Rate: row.Rate.String()}
				if row.TermTo > 0 {
					z.TermTo = &row.TermTo
				}
				if row.AmountTo.IsPositive() {
					z.AmountTo = ptr(row.AmountTo.StringFixed(places))
				}
				y.Chart = append(y.Chart, z)
			}
			x.Deposit = &y
		}
		if t.Description != "" {
			x.Description = &t.Description
		}
		out.Items = append(out.Items, x)
	}
	return out, nil
}

// belong checks the other owners and the signers of an account.
func belong(ctx context.Context, q database.Querier, t products.AccountTerms, today day.Date, client uuid.UUID, in []coreapi.AccountPersonInput, was []person) error {
	ids := []uuid.UUID{}
	for _, p := range in {
		ids = append(ids, p.ClientId)
	}
	who, err := clients.Holders(ctx, q, ids)
	if err != nil {
		return err
	}
	return belongTo(who, t, today, client, in, was)
}

func belongTo(who map[uuid.UUID]clients.Holder, t products.AccountTerms, today day.Date, client uuid.UUID, in []coreapi.AccountPersonInput, was []person) error {
	seen, owners := []uuid.UUID{client}, 1
	for n, p := range in {
		field := fmt.Sprintf("people.%d.client_id", n)
		h, there := who[p.ClientId]
		had := slices.ContainsFunc(was, func(w person) bool { return w.client == p.ClientId && w.role == p.Role })
		switch {
		case slices.Contains(seen, p.ClientId):
			return httpapi.Wrong(field, "twice", "this client stands here twice")
		case !there:
			return httpapi.Wrong(field, "not_found", "this client does not exist")
		case !had && h.Status != coreapi.ClientActive:
			return httpapi.Wrong(field, "client_not_active", "this client is not active")
		case h.Kind != coreapi.ClientPersonKind:
			return httpapi.Wrong(field, "not_a_person", "only a person can be here")
		case p.Role == coreapi.RoleSigner && !t.Type.Signers && !had:
			return httpapi.Wrong(field, "no_signers", "with this account only the owners sign")
		case p.Role == coreapi.RoleOwner:
			owners++
			if why := whyNot(t.Type, h, today); len(why) > 0 && !had {
				return httpapi.Wrong(field, "client_does_not_fit", why[0])
			}
		}
		seen = append(seen, p.ClientId)
	}
	if owners < t.Type.OwnersLeast || owners > t.Type.OwnersMost {
		return httpapi.Wrong("people", "owners_number", fmt.Sprintf("this account has %d to %d owners", t.Type.OwnersLeast, t.Type.OwnersMost))
	}
	return nil
}

// rule takes the signing rule of the form. It can be stricter than the one of the
// product, never looser.
func (h *held) rule(kind coreapi.ClientKind, in *coreapi.SigningRule, above *string, people []person) error {
	order := []coreapi.SigningRule{coreapi.SignAny, coreapi.SignTwo, coreapi.SignAll}
	usual := coreapi.SigningRule(h.terms.Type.Signing)
	if h.signing = usual; in != nil {
		h.signing = *in
	}
	if slices.Index(order, h.signing) < slices.Index(order, usual) {
		return httpapi.Wrong("signing", "signing_too_loose", "the product asks for more signatures")
	}
	if h.signing == coreapi.SignTwo && len(h.signers(kind, people)) < 2 {
		return httpapi.Wrong("signing", "signers_missing", "two people must be able to sign")
	}
	h.allAbove = nil
	most := h.terms.Type.AllAbove
	if above != nil {
		d, err := h.amount("all_above", *above)
		if err != nil {
			return err
		}
		if most.IsPositive() && d.GreaterThan(most) {
			return httpapi.Wrong("all_above", "signing_too_loose", "the product asks for all signatures above "+h.money(most))
		}
		h.allAbove = &d
	} else if most.IsPositive() {
		h.allAbove = &most
	}
	return nil
}

func asPeople(in []coreapi.AccountPersonInput) (out []person) {
	for _, p := range in {
		out = append(out, person{client: p.ClientId, role: p.Role})
	}
	return out
}

func (h *held) join(ctx context.Context, tx pgx.Tx, c change.Record, on day.Date, list []person) error {
	for _, p := range list {
		if _, err := tx.Exec(ctx, `INSERT INTO accounts.person (account_id, client_id, role, from_on, change_id) VALUES ($1, $2, $3, $4, $5)`, h.id, p.client, p.role, on, c.ID); err != nil {
			return err
		}
	}
	return nil
}

// Open opens an account. It waits for the first deposit; a product that asks
// for none begins with the first one just the same.
func (m *Module) Open(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.AccountOpening) (int, error) {
	if err := record.NewID(id, 0); err != nil {
		return 0, err
	}
	client, err := holder(ctx, tx, in.ClientId)
	if err != nil {
		return 0, err
	}
	t, open, err := products.TermsOf(ctx, tx, in.ProductId, c.BusinessDate)
	if err != nil {
		return 0, err
	}
	if !open {
		return 0, httpapi.Wrong("product_id", "item_not_active", "this product does not count today")
	}
	if why := whyNot(t.Type, client, c.BusinessDate); len(why) > 0 {
		return 0, httpapi.Wrong("client_id", "client_does_not_fit", strings.Join(why, " "))
	}
	if t.Type.Wallet {
		if err := noWallet(ctx, tx, in.ClientId, t); err != nil {
			return 0, err
		}
	}
	h := &held{terms: t, account: account{id: id, kind: coreapi.AccountKind(t.Kind), number: "-", client: in.ClientId, office: client.Office, staff: in.StaffId, product: t.Product, currency: t.Currency.Code(),
		control: t.Books.Control, status: coreapi.AccountPending, openedOn: c.BusinessDate, usedOn: c.BusinessDate}}
	if h.staff != nil {
		if err := organisation.OfficerFor(ctx, tx, "staff_id", *h.staff, h.office); err != nil {
			return 0, err
		}
	} else {
		h.staff = client.Staff
	}
	if err := belong(ctx, tx, t, c.BusinessDate, in.ClientId, in.People, nil); err != nil {
		return 0, err
	}
	people := asPeople(in.People)
	if err := h.rule(client.Kind, in.Signing, in.AllAbove, people); err != nil {
		return 0, err
	}
	if err := h.special(in, c.BusinessDate, false); err != nil {
		return 0, err
	}
	if err := h.agrees(ctx, tx, in.Deposit, saver(client, c.BusinessDate)); err != nil {
		return 0, err
	}
	if in.Overdraft != nil {
		if h.overdraft, err = h.lend(*in.Overdraft); err != nil {
			return 0, err
		}
	}
	if !c.Trial() {
		if h.number, err = numbers.Give(ctx, tx, c, numbers.Want{Kind: coreapi.NumberSavings, Record: id, Office: h.office, Product: t.Code, Currency: h.currency}); err != nil {
			return 0, err
		}
	}
	return h.save(ctx, tx, c, func() error {
		if err := ledger.OpenCustomer(ctx, tx, c, ledger.CustomerAccount{ID: id, Account: h.control, Office: h.office, Currency: h.currency}); err != nil {
			return err
		}
		if err := h.settle(ctx, tx, decimal.Zero); err != nil {
			return err
		}
		if h.term != nil {
			if err := h.writeTerm(ctx, tx); err != nil {
				return err
			}
		}
		return h.join(ctx, tx, c, c.BusinessDate, people)
	})
}

// special takes what only some accounts have. An old account can be for a child
// who is grown, or for a goal whose day is over.
func (h *held) special(in coreapi.AccountOpening, today day.Date, old bool) error {
	if t := h.terms.Type; t.GuardianUntil > 0 {
		if in.Child == nil {
			return httpapi.Wrong("child", "field_missing", "say for which child this account is")
		}
		if err := record.Texts(map[string]*string{"child.name": &in.Child.Name}); err != nil {
			return err
		}
		if today.Before(in.Child.BornOn) {
			return httpapi.Wrong("child.born_on", "date_wrong", "this day has not come yet")
		}
		age := in.Child.BornOn.YearsTo(today)
		if !old && (age >= t.GuardianUntil || age < t.AgeLeast || t.AgeMost > 0 && age > t.AgeMost) {
			return httpapi.Wrong("child.born_on", "age_wrong", "the age does not fit this account")
		}
		h.details.Child = in.Child
	} else if in.Child != nil {
		return httpapi.Wrong("child", "field_wrong", "this is no account for a child")
	}
	if h.terms.Type.Withdraw == "goal" {
		if in.Goal == nil {
			return httpapi.Wrong("goal", "field_missing", "say what the client saves for")
		}
		if err := record.Texts(map[string]*string{"goal.name": &in.Goal.Name}); err != nil {
			return err
		}
		if _, err := h.positive("goal.amount", in.Goal.Amount); err != nil {
			return err
		}
		if !old && in.Goal.Until != nil && !today.Before(*in.Goal.Until) {
			return httpapi.Wrong("goal.until", "date_wrong", "this day must come later")
		}
		h.details.Goal = in.Goal
	} else if in.Goal != nil {
		return httpapi.Wrong("goal", "field_wrong", "this account has no goal")
	}
	return nil
}

// lend reads how far an account may go below zero.
func (h *held) lend(text string) (decimal.Decimal, error) {
	d, err := h.amount("overdraft", text)
	if err == nil && d.GreaterThan(h.terms.OverdraftMost) {
		err = httpapi.Wrong("overdraft", "too_much", "the product allows at most "+h.money(h.terms.OverdraftMost))
	}
	return d, err
}
