package watch

import (
	"context"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"binascore.local/backend/platform/names"
	"binascore.local/backend/platform/testdb"
)

// What is compared in memory must be what the database would find.
func TestNearFindsWhatTheDatabaseFinds(t *testing.T) {
	t.Parallel()
	ctx, db := context.Background(), testdb.New(t)
	db.Exec(t, `CREATE EXTENSION pg_trgm`)
	parts := strings.Fields("mohammed mohamed muhammad ahmed ahmad abebe abeba ababa bekele kebede tesfaye tesfay girma germa haile hailu michael mikael charles sharif yusuf youssouf al ibn abdul abdullah 1970 o sample trading")
	name := func() string {
		list := make([]string, 1+rand.IntN(4))
		for n := range list {
			list[n] = parts[rand.IntN(len(parts))]
		}
		return strings.Join(list, " ")
	}
	m := &near{having: map[piece][]int32{}}
	ids, sounds := []uuid.UUID{}, []string{}
	for range 400 {
		id, sound := uuid.New(), names.Sound(name())
		m.add(id, "", sound)
		ids, sounds = append(ids, id), append(sounds, sound)
	}
	for range 200 {
		text := names.Sound(name())
		var want []uuid.UUID
		if err := db.Owner.QueryRow(ctx, `SELECT array_agg(id ORDER BY id) FROM unnest($1::uuid[], $2::text[]) x(id, sound) WHERE sound % $3`, ids, sounds, text).Scan(&want); err != nil {
			t.Fatal(err)
		}
		var got []uuid.UUID
		for _, s := range m.find(text) {
			got = append(got, s.name)
		}
		slices.SortFunc(got, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
		if !slices.Equal(got, want) {
			t.Fatalf("%q: %d in memory, %d in the database", text, len(got), len(want))
		}
	}
}
