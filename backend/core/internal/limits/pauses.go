package limits

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
)

// Borrower is a client with a loan.
type Borrower struct{ Client, Product uuid.UUID }

// Paused gives those borrowers whose late days do not count today, because a
// block with a pause of penalties counts for them now or did so within the last
// day. The day end asks it.
func Paused(ctx context.Context, q database.Querier, list []Borrower) (map[Borrower]bool, error) {
	some, err := blocks(ctx, q, `b WHERE pause_penalties AND starts_at <= clock_timestamp() AND ends_at > clock_timestamp() - interval '24 hours' AND ends_at > starts_at ORDER BY id`)
	if err != nil || len(some) == 0 {
		return nil, err
	}
	ids := make([]uuid.UUID, len(list))
	for n, b := range list {
		ids[n] = b.Client
	}
	who, err := clients.Holders(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	kept := map[uuid.UUID]map[uuid.UUID]bool{} // whom each block leaves alone
	for _, b := range some {
		out, err := leftList(ctx, q, b.id)
		if err != nil {
			return nil, err
		}
		kept[b.id] = map[uuid.UUID]bool{}
		for _, x := range out {
			kept[b.id][x.client] = true
		}
	}
	ways := map[uuid.UUID][]uuid.UUID{}
	out := map[Borrower]bool{}
	for _, x := range list {
		h, there := who[x.Client]
		if !there {
			continue
		}
		way, known := ways[h.Office]
		if !known {
			if way, err = around(ctx, q, h.Office); err != nil {
				return nil, err
			}
			ways[h.Office] = way
		}
		for _, b := range some {
			if kept[b.id][x.Client] || !slices.ContainsFunc(b.offices, func(id uuid.UUID) bool { return slices.Contains(way, id) }) {
				continue
			}
			counts := true
			switch b.who {
			case coreapi.BlockCompanies:
				counts = h.Kind == coreapi.ClientCompanyKind
			case coreapi.BlockClientLevel:
				counts = h.Level == *b.clientLevel
			case coreapi.BlockProduct:
				if counts = x.Product == *b.product; !counts {
					has, err := accounts.Has(ctx, q, x.Client, []uuid.UUID{*b.product})
					if err != nil {
						return nil, err
					}
					counts = len(has) > 0
				}
			}
			if counts {
				out[x] = true
			}
		}
	}
	return out, nil
}
