package products

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
)

// Start lists what a new institution begins with. In the content, "@name"
// points to an earlier record of the list and "#code" to a ledger account.
type Start []struct {
	Key       string         `json:"key"`
	Kind      string         `json:"kind"`
	Name      string         `json:"name"`
	ShortName *string        `json:"short_name"`
	Content   map[string]any `json:"content"`
}

var pointer = regexp.MustCompile(`"(@[a-z0-9_]+|#[0-9A-Z.-]+)"`)

func Install(ctx context.Context, tx pgx.Tx, date day.Date, s Start) error {
	c, err := change.OnServer(ctx, tx, "products.form.install", date, change.Installation)
	if err != nil {
		return err
	}
	accounts, err := ledger.Accounts(ctx, tx)
	if err != nil {
		return err
	}
	keys := map[string]uuid.UUID{}
	for _, a := range accounts {
		keys["#"+a.Code] = a.Id
	}
	for _, i := range s {
		k := find("", i.Kind)
		if k == nil {
			return fmt.Errorf("start file: there is no kind %q", i.Kind)
		}
		raw, err := json.Marshal(i.Content)
		if err != nil {
			return err
		}
		missing := ""
		text := pointer.ReplaceAllStringFunc(string(raw), func(p string) string {
			id, known := keys[p[1:len(p)-1]]
			if !known {
				missing = p
			}
			return `"` + id.String() + `"`
		})
		if missing != "" {
			return fmt.Errorf("start file: %s points to %s, which is not there", i.Name, missing)
		}
		in := coreapi.ItemInput{Name: i.Name, ShortName: i.ShortName, Status: coreapi.ItemActive}
		if in.Content, err = plainText([]byte(text)); err != nil {
			return err
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if _, err := save(ctx, tx, c, k.Group, k.Kind, id, in, false); err != nil {
			return fmt.Errorf("start file: %s: %w", i.Name, err)
		}
		keys["@"+i.Key] = id
		if k.Kind == codeList {
			if _, err := tx.Exec(ctx, `UPDATE products.item SET key = $2 WHERE id = $1`, id, i.Key); err != nil {
				return err
			}
		}
	}
	return nil
}
