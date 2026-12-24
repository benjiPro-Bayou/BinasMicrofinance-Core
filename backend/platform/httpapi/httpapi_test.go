package httpapi

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
)

const spec = `
paths:
  /open: { get: { security: [] } }
  /list: { get: { x-action: sample.payment.list } }
  /pay: { post: { x-action: sample.payment.create } }
`

func catalogue(t *testing.T) *action.Catalogue {
	c, err := action.NewCatalogue([]action.Definition{
		{Name: "sample.payment.list", Kind: action.View, Text: "See payments"},
		{Name: "sample.payment.create", Kind: action.Money, Text: "Pay"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func server(t *testing.T, authorise Authorise, pay http.HandlerFunc) http.Handler {
	g, err := NewGuard([]byte(spec), "/v1", catalogue(t), authorise, quiet)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "reached") })
	mux.Handle("GET /v1/open", g.Wrap(ok))
	mux.Handle("GET /v1/list", g.Wrap(ok))
	mux.Handle("POST /v1/pay", g.Wrap(pay))
	mux.Handle("GET /v1/forgotten", g.Wrap(ok))
	return g.Log(mux)
}

func call(h http.Handler, method, path, body string, header ...string) (int, string, map[string]any) {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for i := 0; i < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var problem map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &problem)
	return w.Code, w.Body.String(), problem
}

func TestEverythingIsClosedWithoutAUser(t *testing.T) {
	h := server(t, NobodyYet, func(http.ResponseWriter, *http.Request) { t.Error("the operation was reached") })
	if code, body, _ := call(h, "GET", "/v1/open", ""); code != 200 || body != "reached" {
		t.Errorf("open: %d %s", code, body)
	}
	for _, c := range [][2]string{{"GET", "/v1/list"}, {"POST", "/v1/pay"}} {
		if code, _, p := call(h, c[0], c[1], ""); code != 401 || p["code"] != "not_signed_in" {
			t.Errorf("%v: %d %v", c, code, p)
		}
	}
	// A route in the program that is not in the agreement stays closed.
	if code, body, _ := call(h, "GET", "/v1/forgotten", ""); code != 404 || body == "reached" {
		t.Errorf("forgotten: %d %s", code, body)
	}
}

func TestAChangeNeedsARequestNumber(t *testing.T) {
	user := change.Actor{Kind: change.User, ID: uuid.New()}
	var got change.Request
	h := server(t, func(*http.Request, action.Definition) (change.Actor, error) { return user, nil },
		func(w http.ResponseWriter, r *http.Request) {
			var err error
			if got, err = Request(r.Context()); err != nil {
				t.Error(err)
			}
			body, _ := io.ReadAll(r.Body)
			w.Write(body)
		})
	if code, _, p := call(h, "POST", "/v1/pay", "{}"); code != 400 || p["code"] != "request_number_missing" || p["server_time"] == nil {
		t.Errorf("without a number: %d %v", code, p)
	}
	number, _ := uuid.NewV7()
	if code, body, _ := call(h, "POST", "/v1/pay", `{"x":1}`, "Request-Number", number.String()); code != 200 || body != `{"x":1}` {
		t.Errorf("with a number: %d %s", code, body)
	}
	if got.Number != number || got.Actor != user || got.Action != "sample.payment.create" || !strings.HasSuffix(string(got.Content), `{"x":1}`) {
		t.Errorf("got %+v", got)
	}
	if code, _, p := call(h, "POST", "/v1/pay", strings.Repeat("x", maxBody+1), "Request-Number", number.String()); code != 413 {
		t.Errorf("a very large request: %d %v", code, p)
	}
}

func TestAProgramErrorShowsNothing(t *testing.T) {
	h := server(t, func(*http.Request, action.Definition) (change.Actor, error) { panic("the secret is blue") }, nil)
	if code, body, p := call(h, "GET", "/v1/list", ""); code != 500 || strings.Contains(body, "blue") || p["reference"] == "" {
		t.Errorf("%d %s", code, body)
	}
}

func TestAnAgreementWithAGapIsRefused(t *testing.T) {
	for name, text := range map[string]string{
		"no action":             "paths: { /x: { get: { operationId: x } } }",
		"unknown action":        "paths: { /x: { get: { x-action: a.b.c } } }",
		"open change":           "paths: { /x: { post: { security: [] } } }",
		"change behind a GET":   "paths: { /x: { get: { x-action: sample.payment.create } } }",
		"reading behind a POST": "paths: { /x: { post: { x-action: sample.payment.list } } }",
	} {
		if _, err := NewGuard([]byte(text), "/v1", catalogue(t), NobodyYet, quiet); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
