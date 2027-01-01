package payments

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/aliases"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
)

// A partner can keep the national list of aliases. We tell it those of clients
// who agree, and ask it for aliases that nobody has here.

var errListAway = httpapi.Problem{Status: 503, Code: "alias_list_away", Message: "nobody here has this alias, and the national list does not answer now"}

// asksList sends one message about an alias. open is false when the partner
// does not work for this now.
func (m *Module) asksList(ctx context.Context, i *program.Institution, keys *personal.Keys, partner uuid.UUID, name coreapi.PartnerServiceName, more map[coreapi.PartnerOurField]string) (r inside.PartnerResult, open bool, err error) {
	today, err := organisation.BusinessDate(ctx, i.Pool)
	if err != nil {
		return r, false, err
	}
	w, err := partners.Of(ctx, i.Pool, partner, 0)
	if isProblem(err) {
		return r, false, nil
	} else if err != nil {
		return r, false, err
	}
	s := partners.Service(w.Settings, name)
	if s == nil || w.Open(name, today) != nil {
		return r, false, nil
	}
	id, err := uuid.NewV7()
	if err != nil {
		return r, false, err
	}
	reference, err := newReference(ctx, i.Pool, today)
	if err != nil {
		return r, false, err
	}
	v := values(reference, more[coreapi.OursCurrency], "", "", coreapi.Bank{}, name)
	for field, text := range more {
		v[string(field)] = text
	}
	r, err = m.talk(ctx, i, w, false, id, *s, false, reference, "", v)
	if errors.Is(err, inside.ErrAway) {
		return r, false, nil
	}
	if err != nil {
		return r, false, err
	}
	return r, true, pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error { return m.went(ctx, tx, keys, w, *s, r) })
}

// FindAlias finds who is paid with an alias: here first, and then at other
// banks through the national list.
func (m *Module) FindAlias(ctx context.Context, i *program.Institution, keys *personal.Keys, who change.Actor, in coreapi.AliasSearch) (coreapi.AliasFound, error) {
	out, asked, err := aliases.Search(ctx, i.Pool, keys, who, in)
	if !errors.Is(err, aliases.ErrUnknown) || asked.Rule.PartnerId == nil {
		return out, err
	}
	r, open, wrong := m.asksList(ctx, i, keys, *asked.Rule.PartnerId, coreapi.ServiceAliasFind, map[coreapi.PartnerOurField]string{coreapi.OursToAlias: asked.Value, coreapi.OursAliasKind: string(asked.Kind), coreapi.OursCurrency: in.Currency})
	switch {
	case wrong != nil:
		return out, wrong
	case open && r.Result == inside.ResultFailed:
		return out, err
	case !open || r.Result != inside.ResultPaid:
		return out, errListAway
	}
	name, number := r.Found["name"], r.Found["number"]
	bank, there, wrong := partners.BankCoded(ctx, i.Pool, r.Found["bank"])
	if wrong != nil {
		return out, wrong
	}
	if !there || record.Texts(map[string]*string{"name": &name, "number": &number}) != nil {
		return out, httpapi.Problem{Status: 409, Code: "alias_bank_unknown", Message: "the national list found this alias at a bank that is not in our list"}
	}
	if number, wrong = partners.Number(bank, number); wrong != nil {
		return out, httpapi.Problem{Status: 409, Code: "alias_bank_unknown", Message: "the national list gave a number that this bank does not use"}
	}
	return aliases.Outside(ctx, i.Pool, keys, asked, cut(name, 200), coreapi.Named{Id: bank.Id, Name: bank.Name}, number)
}

const listAtOnce = 20

// TellList tells the national list what changed. It gives how many it told.
func (m *Module) TellList(ctx context.Context, i *program.Institution) (int, error) {
	due, err := aliases.Due(ctx, i.Pool, listAtOnce)
	if err != nil || len(due) == 0 {
		return 0, err
	}
	keys, err := i.Keys(ctx)
	if err != nil {
		return 0, err
	}
	for n, id := range due {
		if err := m.tellOne(ctx, i, keys, id); err != nil {
			return n, err
		}
	}
	return len(due), nil
}

func about(e aliases.Errand) map[coreapi.PartnerOurField]string {
	return map[coreapi.PartnerOurField]string{coreapi.OursToAlias: e.Value, coreapi.OursAliasKind: e.Kind, coreapi.OursCurrency: e.Currency, coreapi.OursToNumber: e.Number, coreapi.OursToName: e.Name, coreapi.OursFromNumber: e.Number, coreapi.OursFromName: e.Name}
}

func (m *Module) tellOne(ctx context.Context, i *program.Institution, keys *personal.Keys, id uuid.UUID) error {
	e, err := aliases.ErrandOf(ctx, i.Pool, keys, id)
	if err != nil {
		return err
	}
	var good *bool
	why := ""
	if e.Service == "" { // it knows already
		good = ptr(true)
	} else {
		r, open, err := m.asksList(ctx, i, keys, e.Partner, e.Service, about(e))
		if err != nil {
			return err
		}
		switch {
		case !open:
			why = "the partner does not work at the moment"
		case r.Result == inside.ResultPaid:
			good = ptr(true)
		case r.Result == inside.ResultFailed:
			good, why = ptr(false), r.Why
		default:
			why = "the national list gave no answer"
		}
	}
	return pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		c, err := listChange(ctx, tx)
		if err != nil {
			return err
		}
		return aliases.Told(ctx, tx, c, e, good, why)
	})
}

func listChange(ctx context.Context, tx pgx.Tx) (change.Record, error) {
	on, err := organisation.HoldBusinessDate(ctx, tx)
	if err != nil {
		return change.Record{}, err
	}
	return change.OnServer(ctx, tx, "aliases.list.tell", on, change.ServerWork)
}

// CompareList asks the list once a day what it has for our aliases. An alias
// that now pays at another institution was moved there by the client.
func (m *Module) CompareList(ctx context.Context, i *program.Institution) (int, error) {
	list, err := aliases.ToCompare(ctx, i.Pool, listAtOnce)
	if err != nil || len(list) == 0 {
		return 0, err
	}
	keys, err := i.Keys(ctx)
	if err != nil {
		return 0, err
	}
	for n, id := range list {
		e, err := aliases.ErrandOf(ctx, i.Pool, keys, id)
		if err != nil {
			return n, err
		}
		r, open, err := m.asksList(ctx, i, keys, e.Partner, coreapi.ServiceAliasFind, about(e))
		if err != nil {
			return n, err
		}
		if !open || r.Result != inside.ResultPaid || r.Found["number"] == "" || r.Found["number"] == e.Number {
			continue
		}
		if err := pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
			c, err := listChange(ctx, tx)
			if err != nil {
				return err
			}
			return aliases.Elsewhere(ctx, tx, c, e)
		}); err != nil {
			return n, err
		}
	}
	return len(list), nil
}
