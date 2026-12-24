package clients

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/core/internal/watch"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/names"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
)

// Old is a client who comes from another system. Many never had what a new
// client must have today, so what is missing is only noted. What is wrong is
// refused.
type Old struct {
	Number string // there
	Since  day.Date
	Looked *day.Date // when the data were checked last
	// Level is the name of the level that the client had there. It counts for
	// a while, until the papers are here too.
	Level *string
	// Others are numbers of clients who look alike and are somebody else.
	Others []string
	In     coreapi.ClientRegistration
}

// Brought is what became of an old client: the key, or everything that is
// wrong.
type Brought struct {
	ID    uuid.UUID
	Wrong []coreapi.ClientWrong
}

// Bring adds clients from another system, hundreds in one go, because one
// after the other would take weeks for millions. A trial writes nothing. A
// name like one on a watch list is a question for the compliance office and
// stops nobody: it is the same as when a list gets new names.
func Bring(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, m *watch.Memory, trial bool, list []Old) ([]Brought, error) {
	f, err := newForm(ctx, tx, k)
	if err != nil {
		return nil, err
	}
	f.old = true
	b := bringing{form: f, r: r, trial: trial, list: list, facts: make([]facts, len(list)), out: make([]Brought, len(list))}
	for n := range list {
		if err := b.read(ctx, tx, n); err != nil {
			return nil, err
		}
	}
	for _, step := range []func(context.Context, pgx.Tx) error{b.papers, b.doubles, b.numbers} {
		if err := step(ctx, tx); err != nil {
			return nil, err
		}
	}
	if !trial {
		err = b.write(ctx, tx, m)
	}
	return b.out, err
}

type bringing struct {
	form
	r     change.Record
	trial bool
	list  []Old
	facts []facts
	out   []Brought
}

func (b *bringing) refuse(n int, field, code, text string) {
	b.out[n].Wrong = append(b.out[n].Wrong, coreapi.ClientWrong{Field: field, Code: code, Text: text})
}

// good gives those with whom nothing is wrong yet.
func (b *bringing) good() (out []int) {
	for n := range b.out {
		if len(b.out[n].Wrong) == 0 {
			out = append(out, n)
		}
	}
	return out
}

// read brings one of them from the form into a client.
func (b *bringing) read(ctx context.Context, q database.Querier, n int) (err error) {
	o, f := b.list[n], &b.form
	if b.out[n].ID, err = uuid.NewV7(); err != nil {
		return err
	}
	x := fresh(b.out[n].ID, o.In.Client, b.r.BusinessDate)
	x.registeredOn, x.lookedOn = o.Since, o.Looked
	x.status, x.activeOn = coreapi.ClientActive, &o.Since
	f.wrong = nil
	whole, err := f.build(ctx, q, &x, o.In)
	if err != nil {
		return err
	}
	f.prefix = ""
	f.past("since", &o.Since, x.today)
	f.past("looked", o.Looked, x.today)
	if x.bornOn != nil && o.Since.Before(*x.bornOn) {
		f.no("since", "date_wrong", "this day is before the client was born")
	}
	if whole {
		if o.Level != nil {
			x.level = 1 + slices.IndexFunc(f.rules.Levels, func(l coreapi.ClientLevel) bool { return l.Name == *o.Level })
			if x.level == 0 {
				f.no("level", "not_in_list", "this is not one of the choices")
			} else if _, can := levelNeeds(f.rules.Levels[x.level-1], x.company()); !can {
				f.no("level", "field_wrong", "a company cannot have this level")
			} else if f.rules.OldLevelDays > 0 {
				x.levelUntil = ptr(x.today.Add(f.rules.OldLevelDays))
			}
		}
		x.derive(f.rules, f.risk)
	}
	b.facts[n], b.out[n].Wrong = x, f.wrong
	return nil
}

// papers refuses a paper with a number that somebody else has, here or in the
// same go.
func (b *bringing) papers(ctx context.Context, tx pgx.Tx) error {
	type place struct{ client, paper int }
	searches, countries, at, here := [][]byte{}, []string{}, []place{}, map[string]int{}
	for _, n := range b.good() {
		for i, p := range b.facts[n].papers {
			if p.numberSearch == nil {
				continue
			}
			same := hex.EncodeToString(p.numberSearch) + value(p.country)
			if first, seen := here[same]; seen && first != n {
				b.refuse(n, fmt.Sprintf("papers.%d.paper.number", i), "paper_used", "client "+b.list[first].Number+" in this file has a paper with the same number")
				continue
			}
			here[same] = n
			searches, countries, at = append(searches, p.numberSearch), append(countries, value(p.country)), append(at, place{n, i})
		}
	}
	if len(searches) == 0 {
		return nil
	}
	if !b.trial {
		if err := lockPapers(ctx, tx, searches); err != nil {
			return err
		}
	}
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT ON (n.at) n.at, c.number FROM unnest($1::bytea[], $2::text[]) WITH ORDINALITY n(search, country, at)
			JOIN clients.paper p ON p.number_search = n.search AND p.country = n.country
			JOIN clients.client c ON c.id = p.client_id AND c.status NOT IN `+over+` ORDER BY n.at, c.id`, searches, countries)
	if err != nil {
		return err
	}
	var i int
	var number string
	_, err = pgx.ForEachRow(rows, []any{&i, &number}, func() error {
		p := at[i-1]
		b.refuse(p.client, fmt.Sprintf("papers.%d.paper.number", p.paper), "paper_used", "client "+number+" has a paper with this number")
		return nil
	})
	return err
}

// like is somebody who may be the same as an old client.
type like struct {
	id                   uuid.UUID
	number, name, normal string
	phone                bool // the same phone, and not the same name in the same office
}

// doubles refuses who is likely to be there already: with the same name and
// day of birth in the same office, or with the same phone, the same day of
// birth and a name that is alike. Who knows better writes it into the file.
func (b *bringing) doubles(ctx context.Context, tx pgx.Tx) error {
	good := b.good()
	found, err := b.alike(ctx, tx, good)
	if err != nil {
		return err
	}
	others := []string{}
	for _, n := range good {
		others = append(others, b.list[n].Others...)
	}
	known, err := numbers.FindAll(ctx, tx, others)
	if err != nil {
		return err
	}
	for _, n := range good {
		o, x := b.list[n], b.facts[n]
		for _, l := range found[n] {
			another := slices.ContainsFunc(o.Others, func(number string) bool {
				return number == l.number || slices.ContainsFunc(known[number], func(f numbers.Found) bool { return f.Record == l.id })
			})
			if !another && (!l.phone || names.Alike(x.normal, l.normal) >= 80) {
				b.refuse(n, "client", "likely_duplicate", "this may be "+l.name+", client "+l.number+", who is here already")
				break
			}
		}
	}
	// The ones of this go are not in the database yet.
	type key struct {
		office uuid.UUID
		kind   coreapi.ClientKind
		text   string
		born   day.Date
	}
	here := map[key][]int{}
	for _, n := range b.good() {
		x := b.facts[n]
		keys := []key{{x.office, x.kind, x.normal, value(x.bornOn)}}
		if x.mobileSearch != nil {
			keys = append(keys, key{uuid.Nil, x.kind, string(x.mobileSearch), value(x.bornOn)})
		}
		for _, same := range keys {
			for _, first := range here[same] {
				another := func(a, b Old) bool {
					return slices.ContainsFunc(a.Others, func(number string) bool { return numbers.Same(number, b.Number) })
				}
				if len(b.out[n].Wrong) == 0 && names.Alike(x.normal, b.facts[first].normal) >= 80 && !another(b.list[n], b.list[first]) && !another(b.list[first], b.list[n]) {
					b.refuse(n, "client", "likely_duplicate", "this may be "+b.facts[first].name+", client "+b.list[first].Number+" in this file")
				}
			}
			here[same] = append(here[same], n)
		}
	}
	return nil
}

func (b *bringing) alike(ctx context.Context, q database.Querier, list []int) (map[int][]like, error) {
	offices, kinds, normals, born, phones := []uuid.UUID{}, []string{}, []string{}, []*day.Date{}, [][]byte{}
	for _, n := range list {
		x := b.facts[n]
		offices, kinds, normals, born, phones = append(offices, x.office), append(kinds, string(x.kind)), append(normals, x.normal), append(born, x.bornOn), append(phones, x.mobileSearch)
	}
	rows, err := q.Query(ctx, `
		WITH x AS MATERIALIZED (SELECT * FROM unnest($1::uuid[], $2::text[], $3::text[], $4::date[], $5::bytea[]) WITH ORDINALITY x(office, kind, normal, born, phone, n))
		SELECT x.n, c.id, c.number, c.name, c.normal, false FROM x JOIN clients.client c ON c.office_id = x.office AND c.normal = x.normal
			WHERE c.kind = x.kind AND c.born_on IS NOT DISTINCT FROM x.born AND c.status NOT IN `+over+`
		UNION ALL
		SELECT x.n, c.id, c.number, c.name, c.normal, true FROM x CROSS JOIN LATERAL
			(SELECT * FROM clients.client c WHERE c.mobile_search = x.phone AND c.status NOT IN `+over+` ORDER BY c.id LIMIT 20) c
			WHERE c.kind = x.kind AND c.born_on IS NOT DISTINCT FROM x.born`, offices, kinds, normals, born, phones)
	if err != nil {
		return nil, err
	}
	out := map[int][]like{}
	var n int
	var l like
	_, err = pgx.ForEachRow(rows, []any{&n, &l.id, &l.number, &l.name, &l.normal, &l.phone}, func() error {
		out[list[n-1]] = append(out[list[n-1]], l)
		return nil
	})
	return out, err
}

// numbers keeps the numbers of the old system, so that a client is found by
// them for ever.
func (b *bringing) numbers(ctx context.Context, tx pgx.Tx) error {
	good := b.good()
	list := make([]numbers.Before, len(good))
	for i, n := range good {
		list[i] = numbers.Before{Kind: b.facts[n].wants().Kind, Record: b.out[n].ID, Number: b.list[n].Number}
	}
	wrong, err := numbers.AddOld(ctx, tx, b.r, b.trial, list)
	for i, w := range wrong {
		if p := (httpapi.Problem{}); errors.As(w, &p) {
			b.refuse(good[i], "number", p.Code, p.Message)
		}
	}
	return err
}

// write adds the good ones, one office after the other, so that two files
// never wait for each other.
func (b *bringing) write(ctx context.Context, tx pgx.Tx, m *watch.Memory) error {
	good := b.good()
	slices.SortStableFunc(good, func(i, j int) int { return bytes.Compare(b.facts[i].office[:], b.facts[j].office[:]) })
	wants := make([]numbers.Want, len(good))
	for i, n := range good {
		wants[i] = b.facts[n].wants()
	}
	given, err := numbers.GiveMany(ctx, tx, b.r, wants)
	if err != nil {
		return err
	}
	q, subjects := &database.Queue{Tx: tx}, []watch.Subject{}
	for i, n := range good {
		x := b.facts[n]
		x.number = given[i]
		if err := x.keep(ctx, q, b.r, b.keys); err != nil {
			return err
		}
		subjects = append(subjects, x.subjects(x.country.Code)...)
	}
	if err := q.Send(ctx); err != nil {
		return err
	}
	return m.Check(ctx, tx, subjects)
}

// KeepOldNumber remembers the number that a group or a center had in another
// system, which may have counted them apart from persons.
func KeepOldNumber(ctx context.Context, tx pgx.Tx, r change.Record, b Base, number string) error {
	wrong, err := numbers.AddOld(ctx, tx, r, false, []numbers.Before{{Kind: coreapi.NumberClient, Record: b.ID, Number: number, Apart: string(b.Kind)}})
	return errors.Join(append(wrong, err)...)
}

// EndOldLevels gives those the level of their papers whose time with the level
// of the old system is over, some at a time. It says whether there is more to
// do.
func EndOldLevels(ctx context.Context, i *program.Institution, businessDate change.BusinessDate) (more bool, err error) {
	keys, err := i.Keys(ctx)
	if err != nil {
		return false, err
	}
	return more, pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		date, err := businessDate(ctx, tx)
		if err != nil {
			return err
		}
		list, err := read(ctx, tx, `WHERE c.level_until < $1 ORDER BY c.id LIMIT 200 FOR UPDATE SKIP LOCKED`, date)
		if err != nil || len(list) == 0 {
			return err
		}
		more = true
		_, err = again(ctx, tx, keys, date, list, func() (change.Record, error) {
			return change.OnServer(ctx, tx, action.Name("clients.rule.apply"), date, change.ServerWork)
		})
		return err
	})
}

// WithNumbers finds clients by their numbers, here or in an old system. Only
// some kinds count, because an old system can count groups apart. An old
// number goes before a new one that looks the same, and a joined record leads
// to the one that stays.
func WithNumbers(ctx context.Context, q database.Querier, list []string, kinds ...coreapi.ClientKind) (map[string]uuid.UUID, error) {
	found, err := numbers.FindAll(ctx, q, list)
	if err != nil {
		return nil, err
	}
	ids := []uuid.UUID{}
	for _, all := range found {
		for _, f := range all {
			ids = append(ids, f.Record)
		}
	}
	rows, err := q.Query(ctx, `SELECT id, coalesce(merged_into, id) FROM clients.client WHERE id = ANY($1) AND kind = ANY($2)`, ids, kinds)
	if err != nil {
		return nil, err
	}
	stays := map[uuid.UUID]uuid.UUID{}
	var id, into uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&id, &into}, func() error { stays[id] = into; return nil }); err != nil {
		return nil, err
	}
	out := map[string]uuid.UUID{}
	for number, all := range found {
		for _, f := range all {
			if _, there := out[number]; stays[f.Record] != uuid.Nil && (!there || f.Old) {
				out[number] = stays[f.Record]
			}
		}
	}
	return out, nil
}

// NameKey is the same for two ways to write the same name.
func NameKey(parts ...string) string { return names.Normal(parts...) }

// PaperKey is the same for two ways to write the number of the same paper.
func PaperKey(typ, country, number string) string {
	return typ + "\n" + country + "\n" + plainNumber(number)
}

// Count says how many of these clients are there.
func Count(ctx context.Context, q database.Querier, ids []uuid.UUID) (n int, err error) {
	return n, q.QueryRow(ctx, `SELECT count(*) FROM clients.client WHERE id = ANY($1)`, ids).Scan(&n)
}
