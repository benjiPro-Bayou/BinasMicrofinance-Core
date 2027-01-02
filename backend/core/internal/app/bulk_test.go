package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"binascore.local/backend/core/internal/bulk"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/program"
)

// handsOver does one step of a message to many clients, after a while.
func (s tester) handsOver(seconds string) {
	s.t.Helper()
	s.copy.db.Exec(s.t, `UPDATE bulk.pace SET at = clock_timestamp() - interval '`+seconds+` seconds'`)
	if _, err := s.app.bulk.HandOver(ctx, s.in()); err != nil {
		s.t.Fatal(err)
	}
}

// wide gives the messages to many people that left, as "phone text", and
// checks that they stand in the app too.
func (s tester) wide() []string {
	s.t.Helper()
	keys, err := s.in().Keys(ctx)
	if err != nil {
		s.t.Fatal(err)
	}
	// Outgoing leaves out what is newer than a transaction that still runs, and
	// the other tests share the server. So the older ones may end first.
	for end := time.Now().Add(time.Minute); s.copy.db.Count(s.t, `SELECT count(*) FROM messages.outgoing WHERE transaction_id >= pg_snapshot_xmin(pg_current_snapshot())`) > 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			s.t.Fatal("a transaction runs for more than a minute")
		}
	}
	out := []string{}
	for at := (inside.Place{}); ; {
		list, err := messages.Outgoing(ctx, s.in().Pool, keys, at, 500)
		if err != nil {
			s.t.Fatal(err)
		}
		for _, m := range list {
			at = m.Place
			if m.Bulk != nil {
				out = append(out, m.Phone[max(len(m.Phone)-4, 0):]+" "+m.Values["text"])
			}
		}
		if len(list) == 0 {
			slices.Sort(out)
			return out
		}
	}
}

func english(title, body string) []object {
	return []object{{"language": "en", "title": title, "body": body}}
}

// One message to many clients: the count and the cost come first, a second
// person agrees, and nobody gets it twice whatever happens (A1.19, A1.20).
func TestBulkMessage(t *testing.T) {
	t.Parallel()
	x, h := withPaying(t)
	s := x.tester
	more := x.people(x.bole, "Selam", "Robel", "Hirut", "Dawit", "Aster")
	x.people(x.merkato, "Genet")
	content := object{"name": "Branch moves", "purpose": "notice", "to": "everyone", "offices": []any{}, "groups": []any{}, "ways": []string{"sms"}, "texts": english("We move", "Our branch moves on Monday.")}
	count := func(change object, expected string) object {
		t.Helper()
		return s.ask("POST", "/bulk-messages/count", with(content, change), expected)
	}
	count(nil, "sms_price_missing")
	s.put("/bulk-rule", object{"version": 0, "sms_price": "0.5", "currency": "ETB", "per_minute": 60}, "")
	all := count(nil, "")
	x.expect("everybody", words(all["people"], all["phones"], all["sms"], all["cost"], all["currency"]), "8 8 8 4.00 ETB")
	long := count(object{"texts": english("We move", strings.Repeat("a", 161))}, "")
	x.expect("a long text", words(long["sms"], long["cost"]), "16 8.00")
	x.expect("only the app", words(count(object{"ways": []string{}}, "")["cost"]), "0.00")
	x.expect("one branch", words(count(object{"to": "offices", "offices": []any{x.merkato}}, "")["people"]), "2")
	group := s.group(x.bole, "Three women", more[:3], nil)
	x.expect("a group", words(count(object{"to": "groups", "groups": []any{group}}, "")["people"]), "3")
	count(object{"to": "offices"}, "field_missing")
	count(object{"to": "groups", "groups": []any{x.marta}}, "field_wrong")
	count(object{"texts": english("We move", "Look at www.binas.com")}, "link")
	count(object{"texts": english("We move", "You owe [amount]")}, "field_unknown")
	count(object{"texts": []object{{"language": "zz", "title": "a", "body": "b"}}}, "language_wrong")

	id := newID()
	path := "/bulk-messages/" + id
	send := object{"content": content, "people": all["people"], "sms": all["sms"], "cost": all["cost"], "currency": "ETB"}
	s.put(path, with(send, object{"people": 5}), "bulk_grew")
	s.put(path, with(send, object{"cost": "2.00"}), "bulk_grew")
	// Nothing leaves before the second person agreed.
	request := s.waits("PUT", path, send)
	s.handsOver("60")
	if got := s.wide(); len(got) != 0 {
		t.Fatalf("before the yes: %v", got)
	}
	s.second.says(request, "approve", "", 200, "approved")

	state := func() object {
		t.Helper()
		for _, m := range s.items("/bulk-messages") {
			if m := m.(object); m["id"] == id {
				return m
			}
		}
		t.Fatal("the message is not in the list")
		return nil
	}
	s.handsOver("2")
	x.expect("the first two", words(state()["state"], state()["reached"], len(s.wide())), "sending 2 2")
	s.does(path+"/hold", object{"version": state()["version"], "stop": false, "reason": "A wrong day"}, "")
	s.handsOver("60")
	x.expect("paused", words(state()["state"], state()["reached"], state()["reason"], len(s.wide())), "paused 2 A wrong day 2")
	paused, stopped, err := bulk.Held(ctx, s.in().Pool)
	if err != nil || len(paused) != 1 || paused[0].String() != id || len(stopped) != 0 {
		t.Errorf("the sending program does not hear of the pause: %v %v %v", paused, stopped, err)
	}
	s.does(path+"/hold", object{"version": state()["version"], "stop": false, "reason": "Again"}, "bulk_over")
	s.does(path+"/go-on", object{"version": state()["version"]}, "")
	// A step that fails takes its messages back with it.
	s.copy.db.Exec(t, `ALTER TABLE bulk.message ADD CONSTRAINT broken CHECK (reached < 5)`)
	s.copy.db.Exec(t, `UPDATE bulk.pace SET at = clock_timestamp() - interval '60 seconds'`)
	if _, err := s.app.bulk.HandOver(ctx, s.in()); err == nil {
		t.Error("the broken step went through")
	}
	s.copy.db.Exec(t, `ALTER TABLE bulk.message DROP CONSTRAINT broken`)
	x.expect("after the failure", words(state()["reached"], len(s.wide())), "2 2")
	for range 4 {
		s.handsOver("60")
	}
	got := s.wide()
	x.expect("all", words(state()["state"], state()["reached"], len(got), len(slices.Compact(slices.Clone(got)))), "done 8 8 8")
	if n := s.copy.db.Count(t, `SELECT count(DISTINCT client_id) FROM messages.inbox WHERE bulk_id = '`+id+`'`); n != 8 {
		t.Errorf("%d clients have it in the app", n)
	}

	// The result for each way, with who opened it in the app.
	h.opensInbox()
	s.copy.db.Exec(t, `UPDATE bulk.message SET counted_at = NULL`)
	counting := s.counting([]inside.BulkCount{{Bulk: uuid.MustParse(id), Connection: "sms", State: "delivered", Count: 5}, {Bulk: uuid.MustParse(id), Connection: "sms", State: "sent", Count: 1}, {Bulk: uuid.MustParse(id), Connection: "sms", State: "failed", Count: 2}})
	if err := counting.CountResults(ctx, s.in()); err != nil {
		t.Fatal(err)
	}
	said := ""
	for _, r := range state()["results"].([]any) {
		r := r.(object)
		said += words(r["way"], r["waiting"], r["sent"], r["arrived"], r["opened"], r["failed"]) + "; "
	}
	x.expect("the result", said, "app 0 8 8 1 0; sms 0 6 5 0 2; ")

	// An offer goes only to who said yes, also when the yes was given later.
	deal := with(content, object{"purpose": "offer", "ways": []string{}, "texts": english("Offer", "A new deposit")})
	s.ask("POST", "/bulk-messages/count", deal, "")
	none := newID()
	s.put("/bulk-messages/"+none, object{"content": deal, "people": 8, "sms": 0, "cost": "0", "currency": "ETB"}, "bulk_nobody")
	h.says("/my-data/permission", object{"what": "offers", "given": true}, "")
	s.put("/bulk-messages/"+none, object{"content": deal, "people": 1, "sms": 0, "cost": "0", "currency": "ETB"}, "")
	h.says("/my-data/permission", object{"what": "offers", "given": false}, "")
	s.handsOver("60")
	if n := s.copy.db.Count(t, `SELECT count(*) FROM messages.inbox WHERE bulk_id = '`+none+`'`); n != 0 {
		t.Errorf("%d got an offer after they took the yes back", n)
	}

	// A start time is kept, and a stop ends it for good.
	late := newID()
	s.put("/bulk-messages/"+late, with(send, object{"start_at": time.Now().Add(time.Hour).Format(time.RFC3339)}), "")
	s.handsOver("60")
	s.does("/bulk-messages/"+late+"/hold", object{"version": 1, "stop": true, "reason": "Not needed"}, "")
	s.does("/bulk-messages/"+late+"/go-on", object{"version": 2}, "bulk_not_paused")
	if n := len(s.wide()); n != 8 {
		t.Errorf("%d messages, 8 expected", n)
	}
}

// opensInbox reads everything in the app.
func (h *handset) opensInbox() {
	h.x.t.Helper()
	h.x.copy.db.Exec(h.x.t, `UPDATE messages.inbox SET read_at = clock_timestamp() WHERE client_id = '`+h.x.marta+`'`)
}

// counting is the module with a sending program that has counted this.
func (s tester) counting(list []inside.BulkCount) bulk.Module {
	s.t.Helper()
	keys := inside.CoreMessage()
	door := inside.NewDoor(s.app.institutions, keys, quiet)
	inside.Handle(door, "POST /bulk-counts", func(context.Context, *program.Institution, *http.Request, []uuid.UUID) ([]inside.BulkCount, error) {
		return list, nil
	})
	server := httptest.NewServer(door)
	s.t.Cleanup(server.Close)
	return bulk.Module{Messages: s.app.messages, Message: inside.NewOther(server.URL, keys)}
}

// Messages that go out by themselves: once for each event or date, whatever
// is changed in between (A5.9).
func TestAutomaticMessages(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	s := x.tester
	l, _, loan, _ := x.borrows()
	facts := l.read("/loans/" + loan)["loan"].(object)
	on := s.copy.db.Count(t, `SELECT next_on - DATE '2026-12-24' FROM loans.account WHERE id = '`+loan+`'`)
	plan := func() {
		t.Helper()
		noon, err := time.Parse(time.DateOnly+" 15:04", s.businessDate()+" 12:00")
		if err != nil {
			t.Fatal(err)
		}
		if err := bulk.Plan(ctx, s.in(), noon); err != nil {
			t.Fatal(err)
		}
		for range 8 {
			s.handsOver("60")
		}
	}
	due := object{"version": 0, "name": "Payment due", "when": "before_payment", "days": 3, "at": "00:00", "purpose": "notice", "ways": []string{"sms"},
		"texts": english("Payment due", "Please pay [amount] on [date] for your loan ending in [loan]."), "active": true}
	id := newID()
	path := "/automatic-messages/" + id
	s.put(path, with(due, object{"texts": english("Due", "Dear [name]")}), "field_unknown")
	s.put(path, with(due, object{"weekday": 1}), "field_wrong")
	s.put(path, with(due, object{"when": "each_week", "texts": english("a", "b")}), "field_missing")
	s.put(path, due, "")
	plan()
	if got := s.wide(); len(got) != 0 {
		t.Fatalf("too early: %v", got)
	}
	day := func(after int) string {
		return time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC).AddDate(0, 0, after).Format(time.DateOnly)
	}
	s.moveBusinessDate(day(on - 3))
	// In the evening the books can have the day of tomorrow. Nobody hears of it before the morning.
	if err := bulk.Plan(ctx, s.in(), time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	s.handsOver("60")
	x.expect("the evening before", words(len(s.wide())), "0")
	plan()
	got := s.wide()
	number := facts["number"].(string)
	if len(got) != 2 || !strings.Contains(strings.Join(got, "|"), " Please pay ETB ") || !strings.Contains(strings.Join(got, "|"), "for your loan ending in "+number[len(number)-4:]) {
		t.Fatalf("payment due: %v", got)
	}
	// The same day again, the next day, more days before and another text: nobody hears it twice.
	plan()
	s.put(path, with(due, object{"version": 1, "days": 5}), "")
	plan()
	s.moveBusinessDate(day(on - 2))
	plan()
	s.does(path+"/stop", object{"reason": "We look at it"}, "")
	s.put(path, with(due, object{"version": 3, "days": 2, "texts": english("Due", "Again")}), "")
	plan()
	if now := s.wide(); !slices.Equal(now, got) {
		t.Errorf("twice: %v", now)
	}

	// Each week, also when the day was a closed one.
	start, _ := time.Parse(time.DateOnly, day(on-2))
	weekday := (int(start.AddDate(0, 0, 2).Weekday())+6)%7 + 1
	week := newID()
	s.put("/automatic-messages/"+week, object{"version": 0, "name": "Weekly", "when": "each_week", "days": 0, "weekday": weekday, "at": "00:00", "purpose": "notice", "ways": []string{}, "texts": english("Hello", "A new week"), "active": true}, "")
	plan()
	hears := func(rule string) int {
		return s.copy.db.Count(t, `SELECT count(*) FROM messages.inbox i JOIN bulk.message m ON m.id = i.bulk_id WHERE m.automatic_id = '`+rule+`'`)
	}
	x.expect("before the day", words(hears(week)), "0")
	s.moveBusinessDate(day(on + 1))
	plan()
	plan()
	clients := s.copy.db.Count(t, `SELECT count(*) FROM clients.client WHERE status = 'active' AND kind IN ('person', 'company')`)
	x.expect("the week", words(hears(week)), words(clients))

	// A birthday offer goes only to who said yes to offers.
	born := s.copy.db.Count(t, `SELECT count(*) FROM clients.client WHERE born_on IS NOT NULL`)
	if born == 0 {
		t.Fatal("nobody has a birthday")
	}
	s.copy.db.Exec(t, `UPDATE clients.client SET born_on = DATE '`+day(on+1)+`' - interval '30 years' WHERE born_on IS NOT NULL`)
	change := s.copy.db.Change(t)
	s.copy.db.Exec(t, `INSERT INTO clients.permission (client_id, what, given, on_day, change_id) VALUES ('`+x.marta+`', 'offers', true, '2026-12-24', '`+change.String()+`')`)
	gift := newID()
	s.put("/automatic-messages/"+gift, object{"version": 0, "name": "Birthday", "when": "birthday", "days": 0, "at": "00:00", "purpose": "offer", "ways": []string{}, "texts": english("Happy birthday", "A present waits"), "active": true}, "")
	plan()
	x.expect("birthday", words(hears(gift)), "1")
	for _, a := range s.items("/automatic-messages") {
		if a := a.(object); a["id"] == gift {
			x.expect("in the list", words(a["reached"], a["last_on"]), "1 "+day(on+1))
		}
	}
}
