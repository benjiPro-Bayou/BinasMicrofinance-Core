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

// remember reads the spellings of all lists in use, or only those that not
// everybody was compared with yet.
func remember(ctx context.Context, q database.Querier, onlyFresh bool) (*near, error) {
	m := &near{having: map[piece][]int32{}}
	rows, err := q.Query(ctx, `
		SELECT p.name_id, p.normal, p.sound FROM watch.spelling p JOIN watch.name w ON w.id = p.name_id JOIN watch.list l ON l.id = w.list_id AND l.status = 'active' WHERE p.fresh OR NOT $1`, onlyFresh)
	if err != nil {
		return nil, err
	}
	var id uuid.UUID
	var normal, sound string
	_, err = pgx.ForEachRow(rows, []any{&id, &normal, &sound}, func() error { m.add(id, normal, sound); return nil })
	return m, err
}

// Memory holds the names of all lists while many clients come from another
// system.
type Memory struct {
	near  *near
	state string
}

// Check compares many clients with all lists and keeps what it finds for the
// compliance office. They are clients already, so nobody waits for a decision:
// it is the same as when a list gets new names. A list without names stops
// nobody either, because all are compared when they come.
func (m *Memory) Check(ctx context.Context, tx pgx.Tx, subjects []Subject) error {
	if err := lockNames(ctx, tx, false); err != nil {
		return err
	}
	var state string
	if err := tx.QueryRow(ctx, `SELECT coalesce(string_agg(concat_ws(' ', id, status, load_id), ',' ORDER BY id), '') FROM watch.list`).Scan(&state); err != nil {
		return err
	}
	if m.near == nil || m.state != state {
		all, err := remember(ctx, tx, false)
		if err != nil {
			return err
		}
		m.near, m.state = all, state
	}
	r, err := rules(ctx, tx)
	if err != nil {
		return err
	}
	_, err = keep(ctx, tx, subjects, m.near, r.Least)
	return err
}
