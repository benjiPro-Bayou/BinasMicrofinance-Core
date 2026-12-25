package collections

import (
	"cmp"
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/cash"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/groups"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/reach"
)

// whose says from whom a sheet collects: a group, the groups of a center, or
// the clients of a loan officer.
type whose struct {
	group, officer *uuid.UUID
	office         uuid.UUID
	groups         []uuid.UUID
	member         map[uuid.UUID]uuid.UUID // the group of each client on the day
}

func (w whose) has(client uuid.UUID) bool {
	_, member := w.member[client]
	return w.officer != nil || member || client == *w.group || slices.Contains(w.groups, client)
}

func find(ctx context.Context, q database.Querier, group, officer *uuid.UUID, d day.Date) (w whose, err error) {
	w = whose{group: group, officer: officer, member: map[uuid.UUID]uuid.UUID{}}
	switch {
	case (group == nil) == (officer == nil):
		return w, httpapi.Wrong("group_id", "field_missing", "choose a group, a center or a loan officer")
	case officer != nil:
		name, office, err := organisation.EmployeePlace(ctx, q, *officer)
		if err == nil && name == "" {
			err = httpapi.Wrong("officer_id", "not_found", "there is no such member of staff")
		}
		if err != nil {
			return w, err
		}
		w.office = office
		return w, reach.Check(ctx, office)
	}
	b, err := clients.GetBase(ctx, q, *group)
	if err != nil {
		return w, err
	}
	w.office, w.groups = b.Office, []uuid.UUID{b.ID}
	if b.IsCenter() {
		if w.groups, err = groups.MembersOn(ctx, q, b.ID, d); err != nil {
			return w, err
		}
	}
	for _, g := range w.groups {
		members, err := groups.MembersOn(ctx, q, g, d)
		if err != nil {
			return w, err
		}
		for _, m := range members {
			w.member[m] = g
		}
	}
	if len(w.member) > mostClients {
		return w, errLarge
	}
	return w, nil
}

// texts writes amounts of a currency.
func texts(ctx context.Context, q database.Querier, code string) (func(decimal.Decimal) string, error) {
	c, err := organisation.Currency(ctx, q, code)
	return func(d decimal.Decimal) string { return d.StringFixed(int32(c.Decimals())) }, err
}

// Start gives what is to be collected on a day.
func Start(ctx context.Context, q database.Querier, p coreapi.StartCollectionSheetParams) (out coreapi.CollectionStart, err error) {
	out.Clients = []coreapi.CollectionClient{}
	if out.Day, err = organisation.BusinessDate(ctx, q); err != nil {
		return out, err
	}
	if p.Day != nil {
		out.Day = *p.Day
	}
	w, err := find(ctx, q, p.Group, p.Officer, out.Day)
	if err != nil {
		return out, err
	}
	if p.Currency != nil {
		out.Currency = *p.Currency
	} else if out.Currency, err = organisation.OfficeCurrency(ctx, q, w.office); err != nil {
		return out, err
	}
	text, err := texts(ctx, q, out.Currency)
	if err != nil {
		return out, err
	}
	step, err := cash.Step(ctx, q, out.Currency)
	if err != nil {
		return out, err
	}
	if step != nil {
		s := step.String()
		out.CashStep = &s
	}
	at, err := organisation.OfficeNames(ctx, q, []uuid.UUID{w.office})
	if err != nil {
		return out, err
	}
	out.Office = &coreapi.Named{Id: w.office, Name: at[w.office]}

	var who []uuid.UUID
	var lent []loans.ToCollect
	if w.officer != nil {
		if lent, err = loans.CollectFor(ctx, q, *w.officer, out.Day, out.Currency, mostClients+1); err != nil {
			return out, err
		}
		if len(lent) > mostClients {
			return out, errLarge
		}
		for _, l := range lent {
			who = append(who, l.Client)
		}
	} else {
		who = append(who, w.groups...)
		if !slices.Contains(who, *w.group) {
			who = append(who, *w.group)
		}
		for m := range w.member {
			who = append(who, m)
		}
		if lent, err = loans.CollectFrom(ctx, q, who, out.Day, out.Currency); err != nil {
			return out, err
		}
	}
	saved, err := accounts.SavingsOf(ctx, q, who, out.Currency)
	if err != nil {
		return out, err
	}
	s := newSheet(who)
	for _, l := range lent {
		x := s.of(l.Client)
		x.Loans = append(x.Loans, coreapi.CollectionLoan{Id: l.ID, Number: l.Number, Due: text(l.Due), LateDays: l.LateDays, Balance: text(l.Balance)})
	}
	for _, b := range saved {
		x := s.of(b.Client)
		x.Savings = append(x.Savings, coreapi.CollectionSaving{Id: b.ID, Number: b.Number, Product: b.Product})
	}
	for _, g := range w.groups {
		came, _, err := groups.Came(ctx, q, g, out.Day)
		if err != nil {
			return out, err
		}
		for client, how := range came {
			if x := s.of(client); x != nil {
				x.Came = &how
			}
		}
	}
	out.Clients, err = s.named(ctx, q, w.member, func(x *coreapi.CollectionClient) bool {
		_, member := w.member[x.Client.Id]
		return member || len(x.Loans)+len(x.Savings) > 0
	})
	return out, err
}

// sheet is the clients of a sheet by their keys.
type sheet map[uuid.UUID]*coreapi.CollectionClient

func newSheet(who []uuid.UUID) sheet {
	s := sheet{}
	for _, id := range who {
		s[id] = &coreapi.CollectionClient{Client: coreapi.Named{Id: id}, Loans: []coreapi.CollectionLoan{}, Savings: []coreapi.CollectionSaving{}}
	}
	return s
}

func (s sheet) of(id uuid.UUID) *coreapi.CollectionClient { return s[id] }

// named gives the clients of a sheet by group and name. The group itself
// comes after its members.
func (s sheet) named(ctx context.Context, q database.Querier, member map[uuid.UUID]uuid.UUID, wanted func(*coreapi.CollectionClient) bool) ([]coreapi.CollectionClient, error) {
	var ids []uuid.UUID
	for id := range s {
		ids = append(ids, id)
	}
	for _, g := range member {
		ids = append(ids, g)
	}
	who, err := clients.Shorts(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	out := []coreapi.CollectionClient{}
	for id, x := range s {
		if !wanted(x) {
			continue
		}
		x.Client.Name, x.Number = who[id].Name, who[id].Number
		if g, there := member[id]; there {
			x.Group = &coreapi.Named{Id: g, Name: who[g].Name}
		}
		out = append(out, *x)
	}
	group := func(x coreapi.CollectionClient) string {
		if x.Group != nil {
			return x.Group.Name
		}
		return x.Client.Name
	}
	slices.SortFunc(out, func(a, b coreapi.CollectionClient) int {
		if member != nil && len(member) > 0 {
			if n := cmp.Compare(group(a), group(b)); n != 0 {
				return n
			}
			if (a.Group == nil) != (b.Group == nil) {
				if a.Group == nil {
					return 1
				}
				return -1
			}
		}
		return cmp.Or(cmp.Compare(a.Client.Name, b.Client.Name), cmp.Compare(a.Number, b.Number))
	})
	return out, nil
}
