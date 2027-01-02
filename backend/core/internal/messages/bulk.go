package messages

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// Wide is a message to many people. Its words come with it, so nobody can
// change them in the list of message texts.
func Wide(kind, name string, class inside.Class) Kind {
	return Kind{Kind: kind, Name: name, Group: "Messages to many", Class: class, First: []string{inside.SMS, inside.Email}, Title: "[title]", Body: "[text]",
		Fields: []Field{{"title", "Title", "Title"}, {"text", "Text", "Text"}}, own: true}
}

// CheckWords looks at the texts of a message to many people.
func CheckWords(ctx context.Context, q database.Querier, texts []coreapi.MessageText, fields []string) error {
	languages, main, _, err := organisation.Languages(ctx, q)
	if err != nil {
		return err
	}
	k := Kind{Class: inside.BulkClass}
	for _, f := range fields {
		k.Fields = append(k.Fields, Field{Name: f})
	}
	seen := map[string]bool{}
	for n := range texts {
		t := &texts[n]
		if seen[t.Language] || !slices.ContainsFunc(languages, func(l coreapi.Language) bool { return l.Code == t.Language }) {
			return httpapi.Wrong("texts", "language_wrong", "each language of the institution can have one text")
		}
		seen[t.Language] = true
		if err := record.Texts(map[string]*string{"texts": &t.Title}); err != nil {
			return err
		}
		if t.Body == "" {
			return httpapi.Wrong("texts", "field_missing", "this field is empty")
		}
		if err := k.checkText(t.Title, t.Body); err != nil {
			return err
		}
	}
	if !seen[main] {
		return httpapi.Wrong("texts", "main_language", "the main language needs a text, because others fall back on it")
	}
	return nil
}

// Choices are the languages that a text for clients can be written in, the
// main one first.
func Choices(ctx context.Context, q database.Querier) ([]coreapi.MenuLanguage, error) {
	languages, main, _, err := organisation.Languages(ctx, q)
	if err != nil {
		return nil, err
	}
	out := []coreapi.MenuLanguage{}
	for _, l := range languages {
		x := coreapi.MenuLanguage{Language: l.Code, Name: l.Name}
		if l.Code == main {
			out = slices.Insert(out, 0, x)
		} else if l.ClientApp {
			out = append(out, x)
		}
	}
	return out, nil
}

// Said gives the words in the language of a client, or in the main one, with
// the values in their places.
func Said(texts []coreapi.MessageText, language, main string, values map[string]string) coreapi.MessageText {
	n := slices.IndexFunc(texts, func(t coreapi.MessageText) bool { return t.Language == language })
	if n < 0 {
		n = max(slices.IndexFunc(texts, func(t coreapi.MessageText) bool { return t.Language == main }), 0)
	}
	t, values := texts[n], readable(values)
	put := func(text string) string {
		return inBrackets.ReplaceAllStringFunc(text, func(f string) string {
			if v, ok := values[f[1:len(f)-1]]; ok {
				return v
			}
			return f
		})
	}
	t.Title, t.Body = put(t.Title), put(t.Body)
	return t
}

// One is the message of one client out of many.
type One struct {
	Bulk, Client uuid.UUID
	Kind         string
	To           To
	Words        coreapi.MessageText
}

// SendOne puts the message into the app, and on its way where the client can
// be reached. What the client switched off is left out.
func (m *Module) SendOne(ctx context.Context, tx pgx.Tx, k *personal.Keys, o One) error {
	id, sealed, err := closed(k, inbox, [2]string{o.Words.Title, o.Words.Body})
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO messages.inbox (id, client_id, kind, sealed, bulk_id) VALUES ($1, $2, $3, $4, $5)`, id, o.Client, o.Kind, sealed, o.Bulk); err != nil {
		return err
	}
	if o.To.Phone.IsEmpty() && o.To.Email.IsEmpty() {
		return nil
	}
	ways, err := WaysOf(ctx, tx, o.Client)
	if err != nil {
		return err
	}
	c := content{Values: map[string]string{"title": o.Words.Title, "text": o.Words.Body}}
	if ways.SMS {
		c.Phone = o.To.Phone.Reveal()
	}
	if ways.Email {
		c.Email = o.To.Email.Reveal()
	}
	if c.Phone == "" && c.Email == "" {
		return nil
	}
	if id, sealed, err = closed(k, outgoing, c); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO messages.outgoing (id, kind, language, sealed, bulk_id) VALUES ($1, $2, $3, $4, $5)`, id, o.Kind, o.Words.Language, sealed, o.Bulk)
	return err
}

func closed(k *personal.Keys, place string, content any) (id uuid.UUID, sealed []byte, err error) {
	b, err := json.Marshal(content)
	if err != nil {
		return id, nil, err
	}
	if id, err = uuid.NewV7(); err != nil {
		return id, nil, err
	}
	sealed, err = k.Seal(place, id.String(), personal.New(string(b)))
	return id, sealed, err
}

// InApp counts for some messages to many people who has them in the app, and
// who opened them.
func InApp(ctx context.Context, q database.Querier, ids []uuid.UUID) (there, opened map[uuid.UUID]int, err error) {
	there, opened = map[uuid.UUID]int{}, map[uuid.UUID]int{}
	rows, err := q.Query(ctx, `SELECT bulk_id, count(*), count(read_at) FROM messages.inbox WHERE bulk_id = ANY($1) GROUP BY bulk_id`, ids)
	if err != nil {
		return nil, nil, err
	}
	var id uuid.UUID
	var all, read int
	_, err = pgx.ForEachRow(rows, []any{&id, &all, &read}, func() error {
		there[id], opened[id] = all, read
		return nil
	})
	return there, opened, err
}
