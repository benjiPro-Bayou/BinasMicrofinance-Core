package partners

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

const copyForm = "binas-core partner settings 1"

// copied is a version of settings on its way to another system. Ledger accounts
// have other keys there, so they go by their codes. Passwords and keys are
// never in settings, and the file does not even say where they are.
type copied struct {
	Form     string                                `json:"form"`
	Code     string                                `json:"code"`
	Name     string                                `json:"name"`
	Number   int                                   `json:"number"`
	Accounts map[coreapi.PartnerAccountName]string `json:"accounts"`
	Settings coreapi.PartnerSettings               `json:"settings"`
}

// Copy writes one version of the settings into a file.
func Copy(ctx context.Context, q database.Querier, id uuid.UUID, number int, codes func(context.Context, database.Querier, []uuid.UUID) (map[uuid.UUID]string, error)) (out coreapi.PartnerSettingsCopy, err error) {
	p, err := one(ctx, q, id)
	if err != nil {
		return out, err
	}
	if p == nil {
		return out, record.NotFound
	}
	s, err := settings(ctx, q, id, number)
	if err != nil {
		return out, err
	}
	if s == nil {
		return out, record.NotFound
	}
	c := copied{Form: copyForm, Code: p.Code, Name: p.Name, Number: number, Accounts: map[coreapi.PartnerAccountName]string{}, Settings: s.Settings}
	var ids []uuid.UUID
	for _, a := range c.Settings.Money.Accounts {
		ids = append(ids, a.AccountId)
	}
	known, err := codes(ctx, q, ids)
	if err != nil {
		return out, err
	}
	for _, a := range c.Settings.Money.Accounts {
		c.Accounts[a.Name] = known[a.AccountId]
	}
	c.Settings.Money.Accounts = nil
	text, err := json.MarshalIndent(c, "", "  ")
	out.Name, out.Content = fmt.Sprintf("partner-%s-version-%d.json", strings.ToLower(p.Code), number), string(text)+"\n"
	return out, err
}

// Paste reads such a file. Nothing is saved: the settings go into the form, and
// from there the usual way with a second person.
func Paste(ctx context.Context, q database.Querier, content string, keys func(context.Context, database.Querier, []string) (map[string]uuid.UUID, error)) (out coreapi.PartnerSettingsPasted, err error) {
	var c copied
	if err := json.Unmarshal([]byte(content), &c); err != nil || c.Form != copyForm {
		return out, httpapi.Wrong("content", "copy_unreadable", "this is no file with settings of a partner")
	}
	var codes []string
	for _, code := range c.Accounts {
		codes = append(codes, code)
	}
	known, err := keys(ctx, q, codes)
	if err != nil {
		return out, err
	}
	out = coreapi.PartnerSettingsPasted{PartnerCode: c.Code, Number: c.Number, Settings: c.Settings, NotFound: []string{}}
	s := &out.Settings
	s.Money.Accounts = s.Money.Accounts[:0]
	for _, name := range slices.Sorted(maps.Keys(accountKinds)) {
		code, there := c.Accounts[name]
		if !there {
			continue
		}
		account, there := known[code]
		if !there {
			out.NotFound = append(out.NotFound, code)
			continue
		}
		a := struct {
			AccountId uuid.UUID                  `json:"account_id"`
			Name      coreapi.PartnerAccountName `json:"name"`
		}{account, name}
		s.Money.Accounts = append(s.Money.Accounts, a)
	}
	return out, nil
}
