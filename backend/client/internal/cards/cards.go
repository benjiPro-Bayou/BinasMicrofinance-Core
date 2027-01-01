// Package cards keeps how a client arranged the own accounts in the app, and
// which one pays by itself. None of it goes to the core or to anybody else.
package cards

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
)

const namePlace = "cards.card.name"

var (
	errTwice   = httpapi.Problem{Status: http.StatusUnprocessableEntity, Code: "card_twice", Message: "an account is there twice"}
	errForeign = httpapi.Problem{Status: http.StatusUnprocessableEntity, Code: "card_unknown", Message: "this is no account of the client"}
	errChoice  = httpapi.Problem{Status: http.StatusUnprocessableEntity, Code: "card_cannot_pay", Message: "this account cannot pay by itself: it has to be an open savings account in the currency of the institution, and payments with it have to be on"}
)

// isCard: a loan is owed and not owned, so it has no card.
func isCard(a clientapi.Account) bool { return a.Kind != clientapi.AccountKindLoan }

func mayPay(a clientapi.Account, currency string) bool {
	return a.Kind == clientapi.AccountKindSavings && a.State == clientapi.AccountState("active") && a.Currency == currency
}

type kept struct {
	place        int
	name         string
	color        *clientapi.CardColor
	hidden, pays bool
}

// Of puts the accounts that the core gave into the order of the client. An
// account that the client never touched stands at the end and can pay. A
// default that cannot pay any more is taken away, and stays lost until the
// client chooses again.
func Of(ctx context.Context, pool *pgxpool.Pool, k *personal.Keys, client uuid.UUID, currency string, accounts []clientapi.Account) (out clientapi.Cards, err error) {
	out.Items = []clientapi.Card{}
	rows, err := pool.Query(ctx, `SELECT account_id, place, name, color, hidden, pays FROM cards.card WHERE client_id = $1`, client)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	mine := map[uuid.UUID]kept{}
	for rows.Next() {
		var id uuid.UUID
		var x kept
		var name []byte
		if err := rows.Scan(&id, &x.place, &name, &x.color, &x.hidden, &x.pays); err != nil {
			return out, err
		}
		if name != nil {
			text, err := k.Open(ctx, namePlace, id.String(), name)
			if err != nil {
				return out, err
			}
			x.name = text.Reveal()
		}
		mine[id] = x
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	places := map[uuid.UUID]int{}
	for n, a := range accounts {
		if !isCard(a) {
			continue
		}
		x, there := mine[a.Id]
		places[a.Id] = x.place
		if !there {
			x.pays, places[a.Id] = true, 1000+n
		}
		c := clientapi.Card{Account: a, Color: x.color, Hidden: x.hidden, Pays: x.pays, MayPay: mayPay(a, currency)}
		if x.name != "" {
			c.Name = &x.name
		}
		out.Items = append(out.Items, c)
	}
	slices.SortStableFunc(out.Items, func(a, b clientapi.Card) int { return places[a.Account.Id] - places[b.Account.Id] })

	err = pool.QueryRow(ctx, `SELECT account_id, lost FROM cards.chosen WHERE client_id = $1`, client).Scan(&out.DefaultId, &out.Lost)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil || out.DefaultId == nil || pays(out.Items, *out.DefaultId) {
		return out, err
	}
	// Only if nobody chose another one in the meantime.
	if _, err = pool.Exec(ctx, `UPDATE cards.chosen SET account_id = NULL, lost = true, changed_at = clock_timestamp() WHERE client_id = $1 AND account_id = $2`, client, *out.DefaultId); err != nil {
		return out, err
	}
	out.DefaultId, out.Lost = nil, true
	return out, nil
}

func pays(list []clientapi.Card, id uuid.UUID) bool {
	return slices.ContainsFunc(list, func(c clientapi.Card) bool { return c.Account.Id == id && c.MayPay && c.Pays })
}

// Save keeps the whole arrangement.
func Save(ctx context.Context, pool *pgxpool.Pool, k *personal.Keys, client uuid.UUID, currency string, accounts []clientapi.Account, in clientapi.CardsInput) error {
	own := map[uuid.UUID]clientapi.Account{}
	for _, a := range accounts {
		if isCard(a) {
			own[a.Id] = a
		}
	}
	seen := map[uuid.UUID]bool{}
	possible := in.DefaultId == nil
	for _, x := range in.Items {
		a, there := own[x.AccountId]
		switch {
		case !there:
			return errForeign
		case seen[x.AccountId]:
			return errTwice
		}
		seen[x.AccountId] = true
		possible = possible || *in.DefaultId == x.AccountId && x.Pays && mayPay(a, currency)
	}
	if !possible {
		return errChoice
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO cards.chosen (client_id, account_id) VALUES ($1, $2) ON CONFLICT (client_id) DO UPDATE SET account_id = excluded.account_id, lost = false, changed_at = clock_timestamp()`, client, in.DefaultId); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM cards.card WHERE client_id = $1`, client); err != nil {
			return err
		}
		for n, x := range in.Items {
			var name []byte
			if x.Name != nil && strings.TrimSpace(*x.Name) != "" {
				var err error
				if name, err = k.Seal(namePlace, x.AccountId.String(), personal.New(strings.TrimSpace(*x.Name))); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `INSERT INTO cards.card (client_id, account_id, place, name, color, hidden, pays) VALUES ($1, $2, $3, $4, $5, $6, $7)`, client, x.AccountId, n, name, x.Color, x.Hidden, x.Pays); err != nil {
				return err
			}
		}
		return nil
	})
}
