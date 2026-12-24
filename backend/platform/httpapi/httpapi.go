// Package httpapi checks every request before a module sees it. What is not
// allowed in the agreement (contracts/api) is refused: an operation without a
// known action does not start, and one that needs a user is closed until
// somebody proves who they are.
package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.yaml.in/yaml/v4"

	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/vault"
)

// maxBody is enough for every form. Files take another way.
const maxBody = 1 << 20

// Problem is an answer that says what is wrong.
type Problem struct {
	Status  int
	Code    string
	Message string
}

func (p Problem) Error() string { return p.Code + ": " + p.Message }

type operation struct {
	public bool
	action action.Definition
}

// Authorise finds out who asks and whether they may do the action.
type Authorise func(r *http.Request, d action.Definition) (change.Actor, error)

// ErrNobody is the answer until sign in exists (piece 1F).
var ErrNobody = Problem{http.StatusUnauthorized, "not_signed_in", "sign in first"}

// NobodyYet refuses everything that needs a user.
func NobodyYet(*http.Request, action.Definition) (change.Actor, error) {
	return change.Actor{}, ErrNobody
}

type Guard struct {
	operations map[string]operation
	authorise  Authorise
	log        *slog.Logger
}

// NewGuard reads the agreement. An operation that is neither public nor tied
// to an action of the catalogue is an error, so it can not be forgotten.
func NewGuard(spec []byte, base string, catalogue *action.Catalogue, authorise Authorise, log *slog.Logger) (*Guard, error) {
	var document struct {
		Paths map[string]map[string]struct {
			Security *[]map[string][]string `yaml:"security"`
			Action   action.Name            `yaml:"x-action"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(spec, &document); err != nil {
		return nil, fmt.Errorf("agreement: %w", err)
	}
	g := &Guard{operations: map[string]operation{}, authorise: authorise, log: log}
	for path, methods := range document.Paths {
		for method, o := range methods {
			name := strings.ToUpper(method) + " " + base + path
			if o.Security != nil && len(*o.Security) == 0 {
				if o.Action != "" || method != "get" {
					return nil, fmt.Errorf("%s: only reading can be open to everybody, and then without an action", name)
				}
				g.operations[name] = operation{public: true}
				continue
			}
			d, known := catalogue.Find(o.Action)
			if !known {
				return nil, fmt.Errorf("%s: action %q is not in the catalogue", name, o.Action)
			}
			if (method == "get") != (d.Kind == action.View) {
				return nil, fmt.Errorf("%s: a %s action does not fit this method", name, d.Kind)
			}
			g.operations[name] = operation{action: d}
		}
	}
	return g, nil
}

type asked struct {
	reference string
	actor     change.Actor
	action    action.Definition
	number    uuid.UUID
	content   []byte
}

type key struct{}

// Request gives the change request of an operation that changes something.
// The approval is added by the module.
func Request(ctx context.Context) (change.Request, error) {
	a, ok := ctx.Value(key{}).(*asked)
	if !ok || a.number == uuid.Nil {
		return change.Request{}, errors.New("httpapi: this operation does not change anything")
	}
	return change.Request{Number: a.number, Action: a.action.Name, Kind: a.action.Kind, Actor: a.actor, Content: a.content}, nil
}

// Wrap goes around each operation, inside the router, so the pattern of the
// route is known.
func (g *Guard) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o, known := g.operations[r.Pattern]
		if !known {
			g.Refuse(w, r, Problem{http.StatusNotFound, "not_found", "this address does not exist"})
			return
		}
		if o.public {
			next.ServeHTTP(w, r)
			return
		}
		a, _ := r.Context().Value(key{}).(*asked)
		if a == nil {
			g.Refuse(w, r, errors.New("httpapi: Log must be the outer handler"))
			return
		}
		actor, err := g.authorise(r, o.action)
		if err != nil {
			g.Refuse(w, r, err)
			return
		}
		a.actor, a.action = actor, o.action
		if o.action.Kind != action.View {
			if a.number, err = uuid.Parse(r.Header.Get("Request-Number")); err != nil {
				g.Refuse(w, r, change.ErrNumberMissing)
				return
			}
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
			if err != nil {
				g.Refuse(w, r, Problem{http.StatusRequestEntityTooLarge, "too_large", "the request is too large"})
				return
			}
			// The method and address belong to what was asked.
			a.content = append([]byte(r.Method+" "+r.URL.RequestURI()+"\n"), body...)
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		next.ServeHTTP(w, r)
	})
}

type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(b)
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// Log goes around everything: one line for each request, without its address
// parameters or content, and an answer also when the program makes an error.
func (g *Guard) Log(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		a := &asked{reference: uuid.NewString()}
		r = r.WithContext(context.WithValue(r.Context(), key{}, a))
		w.Header().Set("X-Reference", a.reference)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		rec := &recorder{ResponseWriter: w}
		defer func() {
			if problem := recover(); problem != nil {
				g.log.Error("program error", "reference", a.reference, "problem", fmt.Sprint(problem), "stack", string(debug.Stack()))
				if rec.status == 0 {
					g.answer(rec, a.reference, Problem{http.StatusInternalServerError, "program_error", "something went wrong here"})
				}
			}
			if !strings.Contains(r.Pattern, "/health/") {
				g.log.Info("request", "reference", a.reference, "route", r.Pattern, "status", rec.status,
					"milliseconds", time.Since(start).Milliseconds())
			}
		}()
		next.ServeHTTP(rec, r)
	})
}

// Refuse answers with the problem. An error that is not a known problem is
// written to the log, and the sender only gets its reference.
func (g *Guard) Refuse(w http.ResponseWriter, r *http.Request, err error) {
	reference := ""
	if a, ok := r.Context().Value(key{}).(*asked); ok {
		reference = a.reference
	}
	p := problemOf(err)
	if p.Status >= 500 {
		g.log.Error("refused", "reference", reference, "route", r.Pattern, "error", err.Error())
	}
	g.answer(w, reference, p)
}

func problemOf(err error) Problem {
	var p Problem
	switch {
	case errors.As(err, &p):
		return p
	case errors.Is(err, change.ErrNumberMissing), errors.Is(err, change.ErrNumberForm):
		return Problem{http.StatusBadRequest, "request_number_missing", "the header Request-Number needs a UUID of version 7"}
	case errors.Is(err, change.ErrNumberTime):
		return Problem{http.StatusBadRequest, "request_number_time",
			"the time in the request number is too old or in the future; correct the clock with server_time, and for an old request ask for its status"}
	case errors.Is(err, change.ErrNumberReused):
		return Problem{http.StatusConflict, "request_number_reused", "this request number was already used for something else"}
	case errors.Is(err, vault.ErrMoneyStopped):
		return Problem{http.StatusServiceUnavailable, "money_stopped", "no money moves at this moment; try again later with the same request number"}
	case errors.Is(err, change.ErrBusy):
		return Problem{http.StatusServiceUnavailable, "busy", "try again with the same request number"}
	}
	return Problem{http.StatusInternalServerError, "program_error", "something went wrong here"}
}

func (g *Guard) answer(w http.ResponseWriter, reference string, p Problem) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"code": p.Code, "message": p.Message, "reference": reference, "server_time": time.Now().UTC(),
	})
}
