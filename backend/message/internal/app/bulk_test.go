package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"binascore.local/backend/platform/inside"
)

// bulk puts messages of one sending to many people into the core.
func (s *scene) bulk(id uuid.UUID, from, until int) {
	s.set(func() {
		for n := from; n < until; n++ {
			s.waiting = append(s.waiting, inside.Message{ID: uuid.Must(uuid.NewV7()), Place: inside.Place{Transaction: 1, Position: int64(len(s.waiting) + 1)},
				Kind: "a.bulk", Language: "en", Phone: fmt.Sprintf("+2519%08d", n), Values: map[string]string{"text": "Bulk"}, Bulk: &id})
		}
	})
}

func (s *scene) bulkScene() {
	s.settings.Rules = append(s.settings.Rules, inside.Rule{Kind: "a.bulk", Class: inside.BulkClass, First: []string{"sms"}, Texts: []inside.Text{{Language: "en", Title: "T", Body: "[text]"}}})
}

// counted adds up what the core hears about a sending.
func (s *scene) counted(id uuid.UUID) map[string]int {
	s.Helper()
	list, err := ask[[]inside.BulkCount](s, "POST", "/bulk-counts", []uuid.UUID{id})
	if err != nil {
		s.Fatal(err)
	}
	out := map[string]int{}
	for _, c := range list {
		out[c.Connection+" "+c.State] += c.Count
	}
	return out
}

func (s *scene) twice(texts []string) {
	s.Helper()
	seen := map[string]bool{}
	for _, t := range texts {
		if seen[t] {
			s.Errorf("twice: %s", t)
		}
		seen[t] = true
	}
}

// A pause holds back what waits here, going on gives each one once, and a
// stop ends the rest (A1.20).
func TestBulkPauseAndStop(t *testing.T) {
	t.Parallel()
	s := newScene(t, nil)
	s.bulkScene()
	s.first.say(200, "delivered")
	id := uuid.New()
	s.settings.Held = []uuid.UUID{id}
	s.bulk(id, 0, 40)
	s.work()
	s.until("taken over", func() bool { return s.counted(id)["sms waiting"] == 40 })
	time.Sleep(1500 * time.Millisecond)
	if n := len(s.first.texts()); n != 0 {
		t.Fatalf("%d went out while it was paused", n)
	}
	// Other messages go on beside it.
	s.message("a.reminder", "en", "", map[string]string{"name": "me"})
	s.until("another message", func() bool { return len(s.first.texts()) == 1 })
	s.set(func() { s.settings.Held = nil })
	s.until("all after going on", func() bool { return s.counted(id)["sms delivered"] == 40 })
	s.twice(s.first.texts())

	other := uuid.New()
	s.set(func() { s.settings.Held = []uuid.UUID{other} })
	time.Sleep(3500 * time.Millisecond)
	s.bulk(other, 100, 120)
	s.until("taken over", func() bool { return s.counted(other)["sms waiting"] == 20 })
	s.set(func() { s.settings.Held, s.settings.Stopped = nil, []uuid.UUID{other} })
	s.until("stopped", func() bool { return s.counted(other)["sms failed"] == 20 })
	if n := len(s.first.texts()); n != 41 {
		t.Errorf("%d messages, 41 expected", n)
	}
}

// When nobody knows whether the company has a message, it is not sent again.
// When the company says that it is busy, it is.
func TestBulkIsNeverSentTwice(t *testing.T) {
	t.Parallel()
	s := newScene(t, nil)
	s.bulkScene()
	// A server took one and stopped before it could write down the answer.
	lost := uuid.New()
	s.settings.Held = []uuid.UUID{lost}
	s.bulk(lost, 0, 1)
	s.work()
	s.until("taken over", func() bool { return s.counted(lost)["sms waiting"] == 1 })
	s.db.Exec(t, `UPDATE delivery.sending SET taken = true WHERE bulk_id IS NOT NULL`)
	s.set(func() { s.settings.Held = nil })
	s.until("given up", func() bool { return s.ways() == "sms failed interrupted" })

	// The company takes it, but its answer never comes.
	got := 0
	var mu sync.Mutex
	silent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got++
		mu.Unlock()
		panic(http.ErrAbortHandler)
	}))
	t.Cleanup(silent.Close)
	s.set(func() { s.settings.Connections[0].Address = silent.URL })
	time.Sleep(3500 * time.Millisecond)
	quiet := uuid.New()
	s.bulk(quiet, 1, 2)
	s.until("given up", func() bool { return s.counted(quiet)["sms failed"] == 1 })
	mu.Lock()
	if got != 1 {
		t.Errorf("the silent company got it %d times", got)
	}
	mu.Unlock()

	// Busy means that it was not taken, so it waits for another try.
	s.first.say(503, "")
	s.set(func() { s.settings.Connections[0].Address = s.first.URL })
	time.Sleep(3500 * time.Millisecond)
	busy := uuid.New()
	s.bulk(busy, 2, 3)
	s.until("tried", func() bool { return strings.HasSuffix(s.ways(), "sms waiting no_answer") })
	s.first.say(200, "sent")
	s.until("sent later", func() bool { return s.counted(busy)["sms sent"] == 1 })
	if n := len(s.first.texts()); n != 1 {
		t.Errorf("%d times", n)
	}
}

// A long line of messages to many people does not slow down a code or a
// message about a payment (A1.20).
func TestBulkDoesNotSlowOthers(t *testing.T) {
	t.Parallel()
	s := newScene(t, nil)
	s.bulkScene()
	var mu sync.Mutex
	came := map[string]time.Time{}
	bulk := 0
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			_ = json.NewEncoder(w).Encode(map[string]string{"state": "sent"})
			return
		}
		var m map[string]string
		_ = json.NewDecoder(r.Body).Decode(&m)
		if m["text"] == "Bulk" {
			time.Sleep(200 * time.Millisecond)
		}
		mu.Lock()
		if m["text"] == "Bulk" {
			bulk++
		} else {
			came[m["text"]] = time.Now()
		}
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]string{"reference": "r"})
	}))
	t.Cleanup(slow.Close)
	s.settings.Connections[0].Address = slow.URL
	id := uuid.New()
	s.bulk(id, 0, 1000)
	s.work()
	s.until("the long line moves", func() bool { mu.Lock(); defer mu.Unlock(); return bulk > 10 })
	from := time.Now()
	s.message("a.reminder", "en", "", map[string]string{"name": "me"})
	if a, err := ask[inside.Sent](s, "POST", "/codes", s.code()); err != nil || !a.OK {
		t.Fatalf("%+v, %v", a, err)
	}
	s.until("both others", func() bool { mu.Lock(); defer mu.Unlock(); return len(came) == 2 })
	mu.Lock()
	defer mu.Unlock()
	for text, at := range came {
		if d := at.Sub(from); d > 3*time.Second {
			t.Errorf("%s waited %s", text, d)
		}
	}
	if bulk > 900 {
		t.Errorf("the long line was over already: %d", bulk)
	}
}
