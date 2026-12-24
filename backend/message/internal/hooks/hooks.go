// Package hooks tells other systems of the institution what happened. Each
// hook gets its events in order, at least once, signed with its own key.
package hooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/events"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/outside"
	"binascore.local/backend/platform/program"
)

type Service struct {
	in       *program.Institution
	core     *inside.Other
	cfg      config.Config
	http     *http.Client
	log      *slog.Logger
	settings func() *inside.MessageSettings
}

func New(in *program.Institution, core *inside.Other, cfg config.Config, log *slog.Logger, settings func() *inside.MessageSettings) *Service {
	return &Service{in, core, cfg, outside.Client(cfg.Reachable, 10*time.Second), log.With("institution", in.Code), settings}
}

// Send brings every hook as far as it can. One that fails waits longer each
// time, up to an hour, and the others go on.
func (s *Service) Send(ctx context.Context) error {
	var running sync.WaitGroup
	list := s.settings().Hooks
	problems := make([]error, len(list))
	places := make(chan struct{}, 4) // each one holds a connection to the database
	for n, h := range list {
		running.Go(func() {
			places <- struct{}{}
			problems[n] = s.one(ctx, h)
			<-places
		})
	}
	running.Wait()
	return errors.Join(problems...)
}

func (s *Service) one(ctx context.Context, h inside.Hook) error {
	// Two servers never send for the same hook at the same time, because the
	// events must stay in order.
	conn, err := s.in.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	var mine bool
	lock := "hook " + h.ID.String()
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1, 0))`, lock).Scan(&mine); err != nil || !mine {
		return err
	}
	defer conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, lock)

	var at inside.Place
	var tries int
	due := false
	err = conn.QueryRow(ctx, `
		SELECT transaction_number::text::bigint, position, tries, next_at <= clock_timestamp() FROM hooks.place WHERE hook_id = $1`, h.ID).
		Scan(&at.Transaction, &at.Position, &tries, &due)
	if errors.Is(err, pgx.ErrNoRows) {
		// A new hook starts with what happens from now on, not with old events.
		page, err := s.read(ctx, h, "from=now")
		if err != nil {
			return away(err)
		}
		return save(ctx, conn, h.ID, page.Now)
	}
	if err != nil || !due {
		return err
	}
	for range 20 { // then the next round
		page, err := s.read(ctx, h, "after="+url.QueryEscape(at.Text()))
		if err != nil {
			return away(err)
		}
		for _, e := range page.Items {
			if err := s.post(ctx, h, e.Event); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				wait := min(time.Hour, 5*time.Second<<min(tries, 12))
				if tries == 5 {
					s.log.Error("a hook does not take events", "alert", "hook_failing", "hook", h.ID.String(), "problem", problemOf(err))
				}
				_, err := conn.Exec(ctx, `
					UPDATE hooks.place SET tries = tries + 1, next_at = clock_timestamp() + $2::interval, problem = $3,
						failing_since = coalesce(failing_since, clock_timestamp()) WHERE hook_id = $1`, h.ID, wait, problemOf(err))
				return err
			}
			if err := save(ctx, conn, h.ID, e.Place); err != nil {
				return err
			}
			tries = 0
		}
		if page.Now == at {
			return nil
		}
		at = page.Now
		if len(page.Items) == 0 { // others happened that this hook does not want
			if _, err := conn.Exec(ctx, `UPDATE hooks.place SET transaction_number = $2, position = $3 WHERE hook_id = $1`,
				h.ID, at.Transaction, at.Position); err != nil {
				return err
			}
		}
	}
	return nil
}

type executor interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func save(ctx context.Context, q executor, hook uuid.UUID, at inside.Place) error {
	return q.QueryRow(ctx, `
		INSERT INTO hooks.place (hook_id, transaction_number, position) VALUES ($1, $2, $3)
		ON CONFLICT (hook_id) DO UPDATE SET transaction_number = $2, position = $3, tries = 0, next_at = clock_timestamp(),
			last_good = clock_timestamp(), failing_since = NULL, problem = '' RETURNING hook_id`,
		hook, at.Transaction, at.Position).Scan(&hook)
}

func away(err error) error {
	if errors.Is(err, inside.ErrAway) {
		return nil
	}
	return err
}

func (s *Service) read(ctx context.Context, h inside.Hook, from string) (inside.Events, error) {
	ask, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return inside.Ask[inside.Events](ask, s.core, s.in, "GET", "/events?"+from+"&types="+url.QueryEscape(strings.Join(h.Events, ",")), nil)
}

type problem string

func (p problem) Error() string { return string(p) }

func problemOf(err error) string {
	var p problem
	if errors.As(err, &p) {
		return string(p)
	}
	if errors.Is(err, outside.ErrInside) {
		return "address_inside"
	}
	return "no_answer"
}

// Sign makes the signature of one event. The receiver calculates it again
// with the same key over "<time>.<content>" and refuses an old time.
func Sign(key string, at time.Time, content []byte) string {
	h := hmac.New(sha256.New, []byte(key))
	fmt.Fprintf(h, "%d.", at.Unix())
	h.Write(content)
	return "t=" + strconv.FormatInt(at.Unix(), 10) + ",v1=" + hex.EncodeToString(h.Sum(nil))
}

func (s *Service) post(ctx context.Context, h inside.Hook, e events.Event) error {
	if s.cfg.Environment == "live" && !strings.HasPrefix(h.Address, "https://") {
		return problem("not_encrypted")
	}
	secret, err := s.in.Vault.Secret(ctx, inside.SecretPlace(h.Secret, s.in.Code, "hook-"+h.ID.String()))
	if err != nil || len(secret["key"]) < 16 {
		return problem("no_access")
	}
	content, err := json.Marshal(e)
	if err != nil {
		return err
	}
	r, err := http.NewRequestWithContext(ctx, "POST", h.Address, bytes.NewReader(content))
	if err != nil {
		return problem("address_wrong")
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Binas-Event", e.Type)
	r.Header.Set("Binas-Signature", Sign(secret["key"], time.Now(), content))
	w, err := s.http.Do(r)
	if err != nil {
		return err
	}
	defer w.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(w.Body, 64<<10))
	if w.StatusCode < 200 || w.StatusCode > 299 {
		return problem("status_" + strconv.Itoa(w.StatusCode))
	}
	return nil
}

// States says how the hooks are doing.
func (s *Service) States(ctx context.Context) ([]inside.HookState, error) {
	rows, err := s.in.Pool.Query(ctx, `SELECT hook_id, last_good, failing_since, problem FROM hooks.place ORDER BY hook_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[inside.HookState])
}
