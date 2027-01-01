package aliases

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
)

const foundPlace = "aliases.found.number"

var (
	// ErrUnknown: nobody here has this alias.
	ErrUnknown = httpapi.Problem{Status: http.StatusNotFound, Code: "alias_unknown", Field: "value", Message: "nobody has this alias"}
	errMany    = problem("alias_searches", "you searched too often today; ask for the account number")
	errOld     = httpapi.Wrong("alias_id", "alias_search_old", "search for the alias again")
	errMoney   = httpapi.Wrong("value", "alias_no_currency", "this alias takes no money in this currency")
)

// Asked is a search, with what this institution knows of it.
type Asked struct {
	Who    uuid.UUID
	Value  string
	Kind   coreapi.AliasKind // what it most likely is
	Rule   coreapi.AliasRule
	search []byte
	shown  string
}

// Search finds who is paid with an alias or an extra number. It counts each
// search first, so that nobody can go through all phone numbers. When nobody
// here has it, asked says what to ask the national list.
func Search(ctx context.Context, q database.Querier, k *personal.Keys, who change.Actor, in coreapi.AliasSearch) (out coreapi.AliasFound, asked Asked, err error) {
	ctx = reach.Without(ctx)
	text := strings.TrimSpace(in.Value)
	r, err := Rule(ctx, q)
	if err != nil {
		return out, asked, err
	}
	most := r.SearchesStaff
	if who.Kind == change.Client {
		most = r.SearchesClient
	}
	on, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, asked, err
	}
	var times int
	if err := q.QueryRow(ctx, `INSERT INTO aliases.searches AS s (who, day, times) VALUES ($1, $2, 1) ON CONFLICT (who, day) DO UPDATE SET times = s.times + 1 RETURNING times`, who.ID, on).Scan(&times); err != nil {
		return out, asked, err
	}
	if times > most {
		return out, asked, errMany
	}
	asked = Asked{Who: who.ID, Value: text, Rule: r}
	x, err := extraOf(ctx, q, text)
	if err != nil {
		return out, asked, err
	}
	if x != nil {
		b, name, err := owner(ctx, q, x.Account, r)
		if err != nil {
			return out, asked, err
		}
		if b.Currency != in.Currency {
			return out, asked, errMoney
		}
		out = coreapi.AliasFound{Shown: x.Number, Name: name, Here: true, Payer: &x.Payer}
		if x.Name != nil {
			payer := x.Payer + ", " + *x.Name
			out.Payer = &payer
		}
		return out, asked, keep(ctx, q, &out, Asked{Who: who.ID, search: k.SearchValue(place, "extra\n"+x.Number), shown: x.Number + ", " + *out.Payer}, nil, &x.ID, &b.ID, nil, nil)
	}
	if who.Kind == change.Client { // staff look for accounts on their own page
		there, err := accounts.Numbered(ctx, q, strings.ReplaceAll(text, " ", ""))
		if err != nil {
			return out, asked, err
		}
		if there != nil {
			b, name, err := owner(ctx, q, there.ID, r)
			if err != nil {
				return out, asked, err
			}
			if b.Currency != in.Currency {
				return out, asked, errMoney
			}
			out = coreapi.AliasFound{Shown: b.Number, Name: name, Here: true}
			return out, asked, keep(ctx, q, &out, Asked{Who: who.ID, search: k.SearchValue(place, "account\n"+b.Number), shown: b.Number}, nil, nil, &b.ID, nil, nil)
		}
	}
	meant, err := guesses(ctx, q, text)
	if err != nil {
		return out, asked, err
	}
	asked.Kind, asked.Value, asked.search, asked.shown = meant[0].kind, meant[0].value, meant[0].search(k), strings.ToLower(text)
	for _, v := range meant {
		list, err := read(ctx, q, `WHERE a.kind = $1 AND a.search = $2 AND a.state = 'active'`, v.kind, v.search(k))
		if err != nil {
			return out, asked, err
		}
		if len(list) == 0 || !ofKind(r, v.kind).Allowed {
			continue
		}
		var account uuid.UUID
		if err := q.QueryRow(ctx, `SELECT account_id FROM aliases.target WHERE alias_id = $1 AND currency = $2`, list[0].ID, in.Currency).Scan(&account); errors.Is(err, pgx.ErrNoRows) {
			return out, asked, errMoney
		} else if err != nil {
			return out, asked, err
		}
		b, name, err := owner(ctx, q, account, r)
		if err != nil {
			return out, asked, err
		}
		// Who searched typed it, so it is no secret for this person.
		out = coreapi.AliasFound{Shown: asked.shown, Name: name, Here: true}
		asked.search, asked.shown = v.search(k), list[0].Shown
		return out, asked, keep(ctx, q, &out, asked, &list[0].ID, nil, &b.ID, nil, nil)
	}
	return out, asked, ErrUnknown
}

// owner names whom an account belongs to, as a sender sees it.
func owner(ctx context.Context, q database.Querier, account uuid.UUID, r coreapi.AliasRule) (b accounts.Brief, name string, err error) {
	all, err := accounts.Briefs(ctx, q, []uuid.UUID{account})
	if err != nil {
		return b, "", err
	}
	if b = all[account]; b.Status != coreapi.AccountActive && b.Status != coreapi.AccountDormant {
		return b, "", ErrUnknown
	}
	who, err := clients.Shorts(ctx, q, []uuid.UUID{b.Client})
	return b, partly(who[b.Client].Name, who[b.Client].Kind, r.Shown), err
}

func keep(ctx context.Context, q database.Querier, out *coreapi.AliasFound, a Asked, alias, extra, account, bank *uuid.UUID, number []byte) (err error) {
	if out.Id == uuid.Nil {
		if out.Id, err = uuid.NewV7(); err != nil {
			return err
		}
	}
	// As long as a name check: the second person may look in the evening.
	_, err = q.Exec(ctx, `INSERT INTO aliases.found (id, who, search, shown, name, alias_id, extra_id, account_id, bank_id, number, ends_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, now() + interval '24 hours')`,
		out.Id, a.Who, a.search, a.shown, out.Name, alias, extra, account, bank, number)
	return err
}

// Outside keeps what the national list found at another bank. The name comes
// as the list gives it and is hidden here.
func Outside(ctx context.Context, q database.Querier, k *personal.Keys, a Asked, name string, bank coreapi.Named, number string) (out coreapi.AliasFound, err error) {
	if out.Id, err = uuid.NewV7(); err != nil {
		return out, err
	}
	out.Shown, out.Bank = a.shown, &bank
	out.Name = partly(name, coreapi.ClientPersonKind, a.Rule.Shown)
	if strings.Contains(name, "*") || strings.Contains(name, "•") {
		out.Name = name // the list hides it itself
	}
	sealed, err := k.Seal(foundPlace, out.Id.String(), personal.New(number))
	if err != nil {
		return out, err
	}
	a.shown = known{kind: a.Kind, value: a.Value}.shown()
	return out, keep(ctx, q, &out, a, nil, nil, nil, &bank.Id, sealed)
}

// Found is who gets a payment.
type Found struct {
	Shown, Name string
	Account     uuid.UUID // here
	Bank        uuid.UUID // or there, with its number
	Number      string
	extra       *uuid.UUID
}

// Through is how the receipt names the receiver.
func (f Found) Through() string { return f.Shown + ", " + f.Name }

// Use gives what a search found, to whoever searched. An alias that was paused
// or pays somewhere else since is not used.
func Use(ctx context.Context, q database.Querier, k *personal.Keys, who, id uuid.UUID) (f Found, err error) {
	var alias, account, bank *uuid.UUID
	var number []byte
	err = q.QueryRow(ctx, `SELECT shown, name, alias_id, extra_id, account_id, bank_id, number FROM aliases.found WHERE id = $1 AND who = $2 AND ends_at > now()`, id, who).Scan(&f.Shown, &f.Name, &alias, &f.extra, &account, &bank, &number)
	if errors.Is(err, pgx.ErrNoRows) {
		return f, errOld
	}
	if err != nil {
		return f, err
	}
	if bank != nil {
		t, err := k.Open(ctx, foundPlace, id.String(), number)
		f.Bank, f.Number = *bank, t.Reveal()
		return f, err
	}
	f.Account = *account
	good := false
	switch {
	case alias != nil:
		err = q.QueryRow(ctx, `SELECT EXISTS (SELECT FROM aliases.alias a JOIN aliases.target t ON t.alias_id = a.id WHERE a.id = $1 AND a.state = 'active' AND t.account_id = $2)`, *alias, f.Account).Scan(&good)
	case f.extra == nil: // the number of the account itself
		good = true
	default:
		err = q.QueryRow(ctx, `SELECT EXISTS (SELECT FROM aliases.extra WHERE id = $1 AND active)`, *f.extra).Scan(&good)
	}
	if err == nil && !good {
		err = errOld
	}
	return f, err
}

// Forget deletes searches of days before, each night.
func Forget(ctx context.Context, tx pgx.Tx) error {
	for _, sql := range []string{`DELETE FROM aliases.found WHERE ends_at < now() - interval '6 days'`, `DELETE FROM aliases.searches WHERE day < (SELECT max(day) FROM aliases.searches) - 1`} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
	}
	return nil
}

// Names gives aliases, and what a search found, in words.
func Names(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `SELECT id, shown FROM aliases.alias WHERE id = ANY($1) UNION ALL SELECT id, shown || ', ' || name FROM aliases.found WHERE id = ANY($1)`, ids)
}
