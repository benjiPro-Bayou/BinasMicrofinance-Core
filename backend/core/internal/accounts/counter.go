package accounts

import (
	"context"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// ToServe finds the open accounts of the client who stands at the counter. By a
// whole number it finds every client of the institution, by a name only those
// of the own offices.
func ToServe(ctx context.Context, q database.Querier, text string) ([]coreapi.Account, error) {
	found, who, err := Search(ctx, q, text, coreapi.NumberSavings)
	if err != nil {
		return nil, err
	}
	list, err := read(ctx, q, `WHERE (a.id = ANY($1) OR a.client_id = ANY($2)) AND a.status NOT IN ('closed', 'withdrawn') ORDER BY a.client_id, a.id LIMIT 50`, found, who)
	if err != nil {
		return nil, err
	}
	if !strings.ContainsFunc(text, unicode.IsDigit) {
		list = slices.DeleteFunc(list, func(a account) bool { return reach.Check(ctx, a.office) != nil })
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	all, err := look(ctx, q, list, today)
	if err != nil {
		return nil, err
	}
	return show(ctx, q, all)
}

// HoldFor holds money of an account for a payment that is not sure yet, such
// as a cheque. Only LetGo ends it.
func HoldFor(ctx context.Context, tx pgx.Tx, c change.Record, id, item uuid.UUID, amount decimal.Decimal, reason string) error {
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, id)
	if err != nil {
		return err
	}
	return all[id].stop(ctx, tx, c, stop{id: item, account: id, source: coreapi.StopPayment, what: coreapi.StopAmount, amount: &amount, reason: reason, from: c.BusinessDate})
}

// LetGo ends what HoldFor holds.
func LetGo(ctx context.Context, tx pgx.Tx, c change.Record, id, item uuid.UUID, reason string) error {
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, id)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(all[id].stops, func(s stop) bool { return s.id == item }) {
		return record.Changed
	}
	return all[id].endStop(ctx, tx, c, item, reason)
}

// Parties names accounts with their clients.
func Parties(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]coreapi.CounterParty, error) {
	list, err := read(ctx, q, `WHERE a.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	who := make([]uuid.UUID, len(list))
	for n, a := range list {
		who[n] = a.client
	}
	names, err := clients.Shorts(ctx, q, who)
	out := map[uuid.UUID]coreapi.CounterParty{}
	for _, a := range list {
		out[a.id] = coreapi.CounterParty{Id: a.id, Number: a.number, Client: a.client, Name: names[a.client].Name}
	}
	return out, err
}

// Signers are those who can sign for an account.
func Signers(ctx context.Context, q database.Querier, id uuid.UUID) ([]uuid.UUID, error) {
	list, err := read(ctx, q, `WHERE a.id = $1`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, record.NotFound
	}
	h := held{account: list[0]}
	return h.able(ctx, q)
}

// Extra is what an entry took from an account beside the payment itself.
func Extra(ctx context.Context, q database.Querier, entry, account uuid.UUID) (all decimal.Decimal, err error) {
	return all, q.QueryRow(ctx, `SELECT coalesce(-sum(amount), 0)::numeric FROM accounts.movement WHERE entry_id = $1 AND account_id = $2 AND kind IN ('charge', 'charge_tax')`, entry, account).Scan(&all)
}

// Since is a key that is older than everything booked on a business date.
func Since(d day.Date) uuid.UUID { return since(d) }
