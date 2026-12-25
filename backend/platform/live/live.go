// Package live tells an open page that something new is there for its user.
// It only says what to read again; the page asks for it like for anything
// else, with all checks. A message that is lost does no harm.
//
// All servers of a program hear each other through the database (LISTEN and
// NOTIFY), so it does not matter to which one a page is connected.
package live

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const channel = "binas_live"

// Message is what a page gets.
type Message struct {
	User uuid.UUID `json:"user,omitzero"`
	What string    `json:"what"` // what to read again: "notices" or "session"; "all" goes to every page at once
}

// Tell sends a message once the transaction is saved. No user stands for
// everybody.
func Tell(ctx context.Context, tx pgx.Tx, user uuid.UUID, what string) error {
	b, err := json.Marshal(Message{user, what})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `SELECT pg_notify($1, $2)`, channel, string(b))
	return err
}

// Hub holds the open pages of one institution on this server.
type Hub struct {
	log   *slog.Logger
	mu    sync.Mutex
	pages map[uuid.UUID]map[chan string]bool
	ended chan struct{}
	once  sync.Once
}

func NewHub(log *slog.Logger) *Hub {
	return &Hub{log: log, pages: map[uuid.UUID]map[chan string]bool{}, ended: make(chan struct{})}
}

// End closes all pages. They connect again to another server.
func (h *Hub) End() { h.once.Do(func() { close(h.ended) }) }

// Listen hears the other servers until the context ends. A database login
// ends after some time, so the connection is changed every few minutes.
func (h *Hub) Listen(ctx context.Context, pool *pgxpool.Pool) {
	for ctx.Err() == nil {
		if err := h.listen(ctx, pool); err != nil && ctx.Err() == nil {
			h.log.Warn("live updates wait for the database", "error", err.Error())
			select {
			case <-ctx.Done():
			case <-time.After(3 * time.Second):
			}
		}
	}
}

func (h *Hub) listen(ctx context.Context, pool *pgxpool.Pool) error {
	short, cancel := context.WithTimeout(ctx, 8*time.Minute)
	defer cancel()
	held, err := pool.Acquire(short)
	if err != nil {
		return err
	}
	conn := held.Hijack()
	defer conn.Close(context.WithoutCancel(ctx))
	if _, err := conn.Exec(short, `LISTEN `+channel); err != nil {
		return err
	}
	// Something may have been told while nobody listened.
	h.all("all")
	for {
		n, err := conn.WaitForNotification(short)
		if short.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
		var m Message
		if json.Unmarshal([]byte(n.Payload), &m) == nil {
			h.send(m.User, m.What)
		}
	}
}

func (h *Hub) all(what string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, pages := range h.pages {
		for p := range pages {
			put(p, what)
		}
	}
}

func (h *Hub) send(user uuid.UUID, what string) {
	if user == uuid.Nil {
		h.all(what)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for p := range h.pages[user] {
		put(p, what)
	}
}

// put never waits. A page that is slow reads everything again anyway.
func put(p chan string, what string) {
	select {
	case p <- what:
	default:
	}
}

func (h *Hub) add(user uuid.UUID) (chan string, func()) {
	p := make(chan string, 8)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pages[user] == nil {
		h.pages[user] = map[chan string]bool{}
	}
	h.pages[user][p] = true
	return p, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if delete(h.pages[user], p); len(h.pages[user]) == 0 {
			delete(h.pages, user)
		}
	}
}

// Serve holds the connection of one page. valid says whether the session
// still counts; it is asked regularly and when the session was touched. hosts
// are our own addresses: something in front of the entry can write another one
// into the request than the page has.
func (h *Hub) Serve(w http.ResponseWriter, r *http.Request, hosts []string, user uuid.UUID, valid func(context.Context) bool) {
	// Accept refuses a page of another site: its Origin has another host.
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: hosts})
	if err != nil {
		return
	}
	defer c.CloseNow()
	page, remove := h.add(user)
	defer remove()
	ctx := c.CloseRead(r.Context()) // a page has nothing to say here
	every := time.NewTicker(25 * time.Second)
	defer every.Stop()
	send := func(what string) error {
		b, _ := json.Marshal(Message{What: what})
		short, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		return c.Write(short, websocket.MessageText, b)
	}
	for {
		what := ""
		select {
		case <-ctx.Done():
			return
		case <-h.ended:
			_ = c.Close(websocket.StatusServiceRestart, "connect again")
			return
		case what = <-page:
		case <-every.C:
		}
		if what != "notices" && what != "all" && !valid(ctx) {
			_ = send("session")
			_ = c.Close(websocket.StatusPolicyViolation, "signed out")
			return
		}
		if what == "" {
			short, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := c.Ping(short)
			cancel()
			if err != nil {
				return
			}
			continue
		}
		if send(what) != nil {
			return
		}
	}
}
