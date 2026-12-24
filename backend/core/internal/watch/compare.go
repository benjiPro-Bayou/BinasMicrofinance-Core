package watch

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/names"
)

// Subject is somebody whose name is compared: a client, or an owner of a
// client that is a company.
type Subject struct {
	Record  uuid.UUID
	Part    *uuid.UUID
	Office  uuid.UUID
	Name    string
	BornOn  *day.Date
	Country *string
	Company bool
}

// found is a name on a list that is like the name of a subject.
type found struct {
	coreapi.WatchAlike
	id uuid.UUID
}

const otherYear = 20 // so much less when no year of birth fits

// alike finds the names on the lists for each of the subjects, the best one
// first. With m it only looks at those.
func alike(ctx context.Context, q database.Querier, subjects []Subject, m *near, least int) ([][]found, error) {
	numbers, normals, sounds := make([]int, len(subjects)), make([]string, len(subjects)), make([]string, len(subjects))
	for n, s := range subjects {
		numbers[n], normals[n] = n, names.Normal(s.Name)
		sounds[n] = names.Sound(normals[n])
	}
	best := make([]map[uuid.UUID]int, len(subjects))
	var ids []uuid.UUID
	compare := func(n int, id uuid.UUID, normal string) {
		score := names.Alike(normals[n], normal)
		if score < least {
			return
		}
		if best[n] == nil {
			best[n] = map[uuid.UUID]int{}
		}
		best[n][id] = max(best[n][id], score)
		ids = append(ids, id)
	}
	if m != nil {
		for n, sound := range sounds {
			for _, s := range m.find(sound) {
				compare(n, s.name, s.normal)
			}
		}
	} else {
		rows, err := q.Query(ctx, `
			SELECT s.n, p.name_id, p.normal FROM unnest($1::integer[], $2::text[]) s(n, sound) JOIN watch.spelling p ON p.sound OPERATOR(platform.%) s.sound
			JOIN watch.name w ON w.id = p.name_id JOIN watch.list l ON l.id = w.list_id AND l.status = 'active'`, numbers, sounds)
		if err != nil {
			return nil, err
		}
		var n int
		var id uuid.UUID
		var normal string
		if _, err := pgx.ForEachRow(rows, []any{&n, &id, &normal}, func() error { compare(n, id, normal); return nil }); err != nil {
			return nil, err
		}
	}
	if ids == nil {
		return make([][]found, len(subjects)), nil
	}
	known, err := listedNames(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	out := make([][]found, len(subjects))
	for n, s := range subjects {
		for id, score := range best[n] {
			f := known[id]
			f.Percent, f.Differs = differs(s, f.Name, score)
			if f.Percent >= least {
				out[n] = append(out[n], f)
			}
		}
		slices.SortFunc(out[n], func(a, b found) int {
			if a.Percent != b.Percent {
				return b.Percent - a.Percent
			}
			return slices.Compare(a.id[:], b.id[:])
		})
	}
	return out, nil
}

func listedNames(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]found, error) {
	rows, err := q.Query(ctx, `SELECT w.id, l.id, l.name, l.kind, w.content FROM watch.name w JOIN watch.list l ON l.id = w.list_id WHERE w.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]found{}
	var f found
	var text []byte
	_, err = pgx.ForEachRow(rows, []any{&f.id, &f.List.Id, &f.List.Name, &f.ListKind, &text}, func() error {
		f.Name = coreapi.WatchName{}
		if err := json.Unmarshal(text, &f.Name); err != nil {
			return err
		}
		out[f.id] = f
		return nil
	})
	return out, err
}

// differs lowers the score when the rest does not fit, and says what a person
// should look at.
func differs(s Subject, w coreapi.WatchName, score int) (int, []coreapi.WatchAlikeDiffers) {
	out := []coreapi.WatchAlikeDiffers{}
	if score < 100 {
		out = append(out, coreapi.DiffersSpelling)
	}
	if s.BornOn != nil && !s.Company && w.Born != nil {
		// Papers and lists are often wrong by a year.
		fits := slices.ContainsFunc(*w.Born, func(b string) bool {
			year, err := strconv.Atoi(b[:min(4, len(b))])
			return err == nil && max(year-s.BornOn.Year(), s.BornOn.Year()-year) <= 1
		})
		if !fits {
			score, out = score-otherYear, append(out, coreapi.DiffersBirth)
		}
	}
	if s.Country != nil && w.Countries != nil && !slices.Contains(*w.Countries, *s.Country) {
		out = append(out, coreapi.DiffersCountry)
	}
	if w.Kind != coreapi.WatchedUnknown && (w.Kind == coreapi.WatchedCompany) != s.Company {
		score, out = score-otherYear, append(out, coreapi.DiffersKind)
	}
	return max(score, 0), out
}

// CheckName compares one name for a person who asks. Nothing is kept.
func CheckName(ctx context.Context, q database.Querier, in coreapi.WatchNameInput) (coreapi.WatchChecked, error) {
	out := coreapi.WatchChecked{Items: []coreapi.WatchAlike{}}
	r, err := rules(ctx, q)
	if err != nil {
		return out, err
	}
	s := Subject{Name: in.Name, BornOn: in.BornOn, Country: in.Country}
	// The person asks about a name that can also be the one of a company.
	list, err := alike(ctx, q, []Subject{s, {Name: in.Name, Country: in.Country, Company: true}}, nil, r.Least)
	if err != nil {
		return out, err
	}
	seen := map[uuid.UUID]bool{}
	for _, f := range slices.Concat(list[0], list[1]) {
		if !seen[f.id] {
			seen[f.id], out.Items = true, append(out.Items, f.WatchAlike)
		}
	}
	sort.SliceStable(out.Items, func(a, b int) bool { return out.Items[a].Percent > out.Items[b].Percent })
	return out, nil
}

var errMissing = problem("watch_list_missing", "a watch list that every client must be compared with has no names yet; the compliance office loads them")

// ready refuses while a needed list is empty.
func ready(ctx context.Context, q database.Querier) error {
	var empty bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT FROM watch.list WHERE needed AND status = 'active' AND load_id IS NULL)`).Scan(&empty); err != nil {
		return err
	}
	if empty {
		return errMissing
	}
	return nil
}

// Preview says whether the compliance office would have to look at somebody.
func Preview(ctx context.Context, q database.Querier, subjects []Subject) (bool, error) {
	if err := ready(ctx, q); err != nil {
		return false, err
	}
	r, err := rules(ctx, q)
	if err != nil {
		return false, err
	}
	list, err := alike(ctx, q, subjects, nil, r.Least)
	return slices.ContainsFunc(list, func(f []found) bool { return len(f) > 0 }), err
}

// State is what the lists mean for a client.
type State struct {
	Open         bool // a decision is missing
	Stopped      bool // it is a person or company that must be kept out
	PublicOffice bool // it is somebody with a public office
	Alike        bool // a name was like one on a list, and it is somebody else
}

func StateOf(ctx context.Context, q database.Querier, client uuid.UUID) (s State, err error) {
	return s, q.QueryRow(ctx, `
		SELECT coalesce(bool_or(h.state = 'open'), false), coalesce(bool_or(h.state = 'confirmed' AND l.kind <> 'public_office'), false),
			coalesce(bool_or(h.state = 'confirmed' AND l.kind = 'public_office'), false), coalesce(bool_or(h.state = 'cleared'), false)
		FROM watch.hit h JOIN watch.name n ON n.id = h.name_id JOIN watch.list l ON l.id = n.list_id WHERE h.record_id = $1`, client).
		Scan(&s.Open, &s.Stopped, &s.PublicOffice, &s.Alike)
}

// Check compares a client with all lists and keeps what it finds for the
// compliance office. It says nothing in the lines of the change, because the
// maker and the checker of a branch must not learn of it (rule R35).
func Check(ctx context.Context, tx pgx.Tx, client uuid.UUID, subjects []Subject) (State, error) {
	if err := errors.Join(lockNames(ctx, tx, false), ready(ctx, tx)); err != nil {
		return State{}, err
	}
	r, err := rules(ctx, tx)
	if err != nil {
		return State{}, err
	}
	if _, err := keep(ctx, tx, subjects, nil, r.Least); err != nil {
		return State{}, err
	}
	return StateOf(ctx, tx, client)
}

// keep saves new hits. What somebody decided about the same name of the same
// person counts on, also when the list only got another note, and one open
// question about a name is enough.
func keep(ctx context.Context, tx pgx.Tx, subjects []Subject, m *near, least int) (int, error) {
	list, err := alike(ctx, tx, subjects, m, least)
	if err != nil {
		return 0, err
	}
	kept := 0
	for n, s := range subjects {
		for _, f := range list[n] {
			done, err := tx.Exec(ctx, `
				INSERT INTO watch.hit (record_id, part_id, office_id, name, born_on, country, name_id, percent, differs)
				SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9 WHERE NOT EXISTS (
					SELECT FROM watch.hit h JOIN watch.name o ON o.id = h.name_id JOIN watch.name w ON w.id = $7
					WHERE h.record_id = $1 AND h.part_id IS NOT DISTINCT FROM $2 AND o.list_id = w.list_id AND o.key = w.key
						AND (h.state = 'open' OR o.content - 'note' = w.content - 'note' AND h.name = $4 AND h.born_on IS NOT DISTINCT FROM $5::date))
				ON CONFLICT DO NOTHING`,
				s.Record, s.Part, s.Office, s.Name, s.BornOn, s.Country, f.id, f.Percent, f.Differs)
			if err != nil {
				return kept, err
			}
			kept += int(done.RowsAffected())
		}
	}
	return kept, nil
}
