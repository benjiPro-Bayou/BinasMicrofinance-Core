package products

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
)

// FileField is a field of a kind that fits into one cell of a file. Tables
// inside a record do not; they are filled in on the screen.
type FileField struct {
	coreapi.ItemField
	Heading string
}

// FileFields gives them with a heading that is there once.
func FileFields(name string) (out []FileField) {
	k := find("", name)
	seen := map[string]int{}
	for _, s := range k.Sections {
		inside := map[string]int{}
		for _, f := range s.Fields {
			if inside[f.Label]++; inside[f.Label] == 1 {
				seen[f.Label]++
			}
		}
		for label, n := range inside {
			if n > 1 {
				seen[label] = -1
			}
		}
	}
	for _, s := range k.Sections {
		for _, f := range s.Fields {
			if f.Type == coreapi.FieldRows || f.Type == coreapi.FieldHidden {
				continue
			}
			heading := f.Label
			switch {
			case seen[f.Label] < 0: // twice in one section, for example "When" of loans and of savings
				heading = strings.ToUpper(f.Name[:1]) + strings.ReplaceAll(f.Name[1:], "_", " ")
			case seen[f.Label] > 1:
				heading += " (" + s.Name + ")"
			}
			out = append(out, FileField{f, heading})
		}
	}
	return out
}

// AddDraft makes a new record of the words of a file. Other records are given
// by their names, ledger accounts by their codes. It is a draft: somebody
// opens it, tries it on a sample account and makes it active. A problem names
// the heading.
func AddDraft(ctx context.Context, tx pgx.Tx, c change.Record, kind, name string, shortName *string, values map[string]string) (uuid.UUID, error) {
	k := find("", kind)
	in := coreapi.ItemInput{Name: name, ShortName: shortName, Status: coreapi.ItemDraft, Content: map[string]any{}}
	fields := FileFields(kind)
	for _, f := range fields {
		text, there := values[f.Heading]
		if !there {
			continue
		}
		v, err := fromWords(ctx, tx, f, text)
		if err != nil {
			return uuid.Nil, err
		}
		in.Content[f.Name] = v
	}
	id, err := uuid.NewV7()
	if err != nil {
		return id, err
	}
	_, err = save(ctx, tx, c, k.Group, kind, id, in, false)
	return id, err
}

// FileHeading finds the column of a problem such as "content.rate_usual".
func FileHeading(kind, field string) string {
	name, _, _ := strings.Cut(strings.TrimPrefix(field, "content."), ".")
	for _, f := range FileFields(kind) {
		if f.Name == name {
			return f.Heading
		}
	}
	return field
}

func sameWords(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

func fromWords(ctx context.Context, q database.Querier, f FileField, text string) (any, error) {
	unknown := wrong(f.Heading, "not_found", f.Label+" \""+text+"\" does not exist")
	switch f.Type {
	case coreapi.FieldYesNo:
		return text == "yes", nil
	case coreapi.FieldChoice:
		for _, c := range *f.Choices {
			if sameWords(c.Name, text) || sameWords(c.Value, text) {
				return c.Value, nil
			}
		}
		return nil, unknown
	case coreapi.FieldItem, coreapi.FieldItems:
		all, err := collect(ctx, q, `WHERE i.kind = $1 AND v.version = i.version`, *f.Of)
		if err != nil {
			return nil, err
		}
		of := func(text string) (string, error) {
			n := slices.IndexFunc(all, func(s stored) bool { return sameWords(s.Name, text) })
			if n < 0 {
				return "", wrong(f.Heading, "not_found", f.Label+" \""+strings.TrimSpace(text)+"\" does not exist")
			}
			return all[n].Id.String(), nil
		}
		if f.Type == coreapi.FieldItem {
			return of(text)
		}
		var list []any
		for _, one := range strings.Split(text, ";") {
			if strings.TrimSpace(one) == "" {
				continue
			}
			id, err := of(one)
			if err != nil {
				return nil, err
			}
			list = append(list, id)
		}
		return list, nil
	case coreapi.FieldAccount:
		all, err := ledger.Accounts(ctx, q)
		n := slices.IndexFunc(all, func(a coreapi.LedgerAccount) bool { return sameWords(a.Code, text) })
		if err != nil || n < 0 {
			return nil, unknownOr(err, unknown)
		}
		return all[n].Id.String(), nil
	case coreapi.FieldFund:
		all, err := organisation.Funds(ctx, q)
		n := slices.IndexFunc(all, func(a coreapi.Fund) bool { return sameWords(a.Name, text) })
		if err != nil || n < 0 {
			return nil, unknownOr(err, unknown)
		}
		return all[n].Id.String(), nil
	case coreapi.FieldPaymentType:
		all, err := organisation.PaymentTypes(ctx, q)
		n := slices.IndexFunc(all, func(a coreapi.PaymentType) bool { return sameWords(a.Name, text) })
		if err != nil || n < 0 {
			return nil, unknownOr(err, unknown)
		}
		return all[n].Id.String(), nil
	}
	return text, nil
}

func unknownOr(err, unknown error) error {
	if err != nil {
		return err
	}
	return unknown
}
