package events_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/events"
	"binascore.local/backend/platform/testdb"
)

var ctx = context.Background()

func add(t *testing.T, tx pgx.Tx, name string) {
	t.Helper()
	date, _ := day.Parse("2026-12-24")
	c := change.Record{BusinessDate: date}
	if err := tx.QueryRow(ctx, `INSERT INTO platform.change (request_number, action, actor_kind, actor_id, business_date, no_approval_reason)
		VALUES (uuidv7(), 'a.b.c', 'system', $1, $2, 'installation') RETURNING id`, uuid.New(), date).Scan(&c.ID); err != nil {
		t.Fatal(err)
	}
	if err := audit.Changed(ctx, tx, change.Record{ID: c.ID, Action: "a.b.c", Actor: change.Actor{Kind: change.System}},
		audit.Line{Record: "a.b", New: map[string]string{}}); err != nil {
		t.Fatal(err)
	}
	if err := events.Append(ctx, tx, c, "sample.thing.happened", 1, map[string]string{"name": name}); err != nil {
		t.Fatal(err)
	}
}

// A slow transaction gets its position first and is saved last. A reader must
// not step over it.
func TestNoEventIsSteppedOver(t *testing.T) {
	db := testdb.New(t)
	begin := func() pgx.Tx {
		tx, err := db.App.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return tx
	}
	slow, fast := begin(), begin()
	add(t, slow, "slow")
	add(t, fast, "fast")
	if err := fast.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	read := func(c events.Cursor) []events.Event {
		list, err := events.After(ctx, db.App, c, 10)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	if list := read(events.Cursor{}); len(list) != 0 {
		t.Fatalf("read %s while an earlier one is still open", list[0].Payload)
	}
	if err := slow.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	// The oldest open transaction counts for the whole database server, so a
	// test in another database can hold the events back for a moment.
	list := read(events.Cursor{})
	for deadline := time.Now().Add(20 * time.Second); len(list) < 2 && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
		list = read(events.Cursor{})
	}
	if len(list) != 2 || string(list[0].Payload) != `{"name": "slow"}` || list[0].BusinessDate.String() != "2026-12-24" {
		t.Fatalf("got %+v", list)
	}
	if next := read(list[0].Cursor); len(next) != 1 || next[0].ID != list[1].ID {
		t.Errorf("after the first: %+v", next)
	}
	if next := read(list[1].Cursor); len(next) != 0 {
		t.Errorf("after the last: %+v", next)
	}
}

func TestNoEventWithoutItsChange(t *testing.T) {
	db := testdb.New(t)
	tx, err := db.App.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	add(t, tx, "undone")
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if n := db.Count(t, `SELECT count(*) FROM platform.event`); n != 0 {
		t.Errorf("%d events", n)
	}
}
