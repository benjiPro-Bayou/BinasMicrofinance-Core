package app

import (
	"context"
	"maps"
	"regexp"

	"github.com/google/uuid"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/aliases"
	"binascore.local/backend/core/internal/bulk"
	"binascore.local/backend/core/internal/cash"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/forms"
	"binascore.local/backend/core/internal/imports"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/matching"
	"binascore.local/backend/core/internal/menus"
	"binascore.local/backend/core/internal/miniapps"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/core/internal/payments"
	"binascore.local/backend/core/internal/phoneloans"
	"binascore.local/backend/core/internal/possible"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/core/internal/provisions"
	"binascore.local/backend/core/internal/reports"
	"binascore.local/backend/core/internal/shares"
	"binascore.local/backend/core/internal/wallets"
	"binascore.local/backend/core/internal/watch"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
)

var key = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// nameKeys puts names in place of the keys of other records, because a person
// who decides must read "Bole" and not a number. The key of the record itself
// stays, and so does one that nobody knows any more.
func nameKeys(ctx context.Context, q database.Querier, lists ...[]coreapi.AuditValue) error {
	var texts []*string
	var ids []uuid.UUID
	for _, list := range lists {
		for _, v := range list {
			for _, text := range []*string{v.Old, v.New} {
				if text == nil || v.Field == "id" {
					continue
				}
				if found := key.FindAllString(*text, -1); found != nil {
					texts = append(texts, text)
					for _, f := range found {
						ids = append(ids, uuid.MustParse(f))
					}
				}
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	names, err := organisation.RecordNames(ctx, q, ids)
	if err != nil {
		return err
	}
	for _, more := range []func(context.Context, database.Querier, []uuid.UUID) (map[uuid.UUID]string, error){
		ledger.Names, products.Names, reports.Names, imports.FileNames, clients.Names, accounts.Names, shares.Names, files.Names, watch.Names, cash.Names, loans.Names, matching.Names, provisions.Names, possible.Names, partners.Names, payments.Names, forms.Names, menus.Names, miniapps.Names, wallets.Names, phoneloans.Names, bulk.Names, aliases.Names} {
		found, err := more(ctx, q, ids)
		if err != nil {
			return err
		}
		maps.Copy(names, found)
	}
	people, err := access.RecordNames(ctx, q, ids)
	if err != nil {
		return err
	}
	for _, text := range texts {
		*text = key.ReplaceAllStringFunc(*text, func(k string) string {
			id := uuid.MustParse(k)
			if name, known := names[id]; known {
				return name
			}
			if name, known := people[id]; known {
				return name
			}
			return k
		})
	}
	return nil
}

// nameUsers says about whom a request is, when only the key was kept.
func nameUsers(ctx context.Context, q database.Querier, list ...*coreapi.Approval) error {
	without := func(r *coreapi.Approval) bool {
		return r.Name == nil && r.RecordId != nil && r.Record == "access.user_account"
	}
	var ids []uuid.UUID
	for _, r := range list {
		if without(r) {
			ids = append(ids, *r.RecordId)
		}
	}
	names, err := access.Names(ctx, q, ids)
	if err != nil {
		return err
	}
	for _, r := range list {
		if without(r) {
			if name, known := names[*r.RecordId]; known {
				r.Name = &name
			}
		}
	}
	return nil
}
