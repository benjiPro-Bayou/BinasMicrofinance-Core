package watch

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/database"
)

// near finds in memory the spellings that are worth a comparison: the same
// ones as the operator % of the database. For millions of clients that is
// much faster than one question for each.
type near struct {
	round  uuid.UUID
	list   []spelling
	having map[piece][]int32
	common []int32 // how many pieces of the text each spelling has
}

type spelling struct {
	name   uuid.UUID
	normal string
	pieces int
}

type piece [3]rune

// pieces cuts words into three letters each, the way pg_trgm does: with two
// spaces before a word and one after it, and each piece once.
func pieces(text string) (out []piece) {
	for _, w := range strings.Fields(text) {
		r := []rune("  " + w + " ")
		for n := range len(r) - 2 {
			out = append(out, piece(r[n:n+3]))
		}
	}
	slices.SortFunc(out, func(a, b piece) int { return slices.Compare(a[:], b[:]) })
	return slices.Compact(out)
}

func (m *near) add(name uuid.UUID, normal, sound string) {
	p := pieces(sound)
	for _, x := range p {
		m.having[x] = append(m.having[x], int32(len(m.list)))
	}
	m.list, m.common = append(m.list, spelling{name, normal, len(p)}), append(m.common, 0)
}

// find gives the spellings that have three tenths of all pieces in common with
// a text.
func (m *near) find(sound string) (out []spelling) {
	p := pieces(sound)
	var seen []int32
	for _, x := range p {
		for _, n := range m.having[x] {
			if m.common[n] == 0 {
				seen = append(seen, n)
			}
			m.common[n]++
		}
	}
	for _, n := range seen {
		s, both := m.list[n], int(m.common[n])
		if m.common[n] = 0; 10*both >= 3*(len(p)+s.pieces-both) {
			out = append(out, s)
		}
	}
	return out
}

// fresh reads the spellings that not everybody was compared with yet.
func fresh(ctx context.Context, q database.Querier, round uuid.UUID) (*near, error) {
	m := &near{round: round, having: map[piece][]int32{}}
	rows, err := q.Query(ctx, `
		SELECT p.name_id, p.normal, p.sound FROM watch.spelling p JOIN watch.name w ON w.id = p.name_id JOIN watch.list l ON l.id = w.list_id AND l.status = 'active' WHERE p.fresh`)
	if err != nil {
		return nil, err
	}
	var id uuid.UUID
	var normal, sound string
	_, err = pgx.ForEachRow(rows, []any{&id, &normal, &sound}, func() error { m.add(id, normal, sound); return nil })
	return m, err
}
