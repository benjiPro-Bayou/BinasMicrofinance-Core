package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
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
  /pay:
    post:
      x-action: sample.payment.create
      requestBody: { content: { application/json: { schema: { $ref: "#/components/schemas/Pay" } } } }
components:
  schemas:
    Pay:
      type: object
      required: [amount]
      properties:
        amount: { type: string }
        office: { type: string, format: uuid }
        note: { type: string, maxLength: 5 }
        to: { type: array, items: { type: object, properties: { kind: { type: string, enum: [a, b] } } } }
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

func nobody(ctx context.Context, _ action.Definition) (context.Context, change.Actor, error) {
	return ctx, change.Actor{}, ErrNobody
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
	h := server(t, nobody, func(http.ResponseWriter, *http.Request) { t.Error("the operation was reached") })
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
	h := server(t, func(ctx context.Context, _ action.Definition) (context.Context, change.Actor, error) {
		return ctx, user, nil
	},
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
	if code, body, _ := call(h, "POST", "/v1/pay", `{"amount":"1"}`, "Request-Number", number.String()); code != 200 || body != `{"amount":"1"}` {
		t.Errorf("with a number: %d %s", code, body)
	}
	if got.Number != number || got.Actor != user || got.Action != "sample.payment.create" || !strings.HasSuffix(string(got.Content), `{"amount":"1"}`) {
		t.Errorf("got %+v", got)
	}
	if code, _, p := call(h, "POST", "/v1/pay", strings.Repeat("x", maxBody+1), "Request-Number", number.String()); code != 413 {
		t.Errorf("a very large request: %d %v", code, p)
	}
}

func TestAProgramErrorShowsNothing(t *testing.T) {
	h := server(t, func(ctx context.Context, _ action.Definition) (context.Context, change.Actor, error) {
		panic("the secret is blue")
	}, nil)
	if code, body, p := call(h, "GET", "/v1/list", ""); code != 500 || strings.Contains(body, "blue") || p["reference"] == "" {
		t.Errorf("%d %s", code, body)
	}
}

func TestAnAgreementWithAGapIsRefused(t *testing.T) {
	for name, text := range map[string]string{
		"no action":                        "paths: { /x: { get: { operationId: x } } }",
		"unknown action":                   "paths: { /x: { get: { x-action: a.b.c } } }",
		"open change":                      "paths: { /x: { post: { security: [] } } }",
		"change behind a GET":              "paths: { /x: { get: { x-action: sample.payment.create } } }",
		"reading behind a POST":            "paths: { /x: { post: { x-action: sample.payment.list } } }",
		"a file for a change":              "paths: { /x: { post: { x-action: sample.payment.create, x-file: true } } }",
		"a change that says it only reads": "paths: { /x: { post: { x-action: sample.payment.create, x-reads: true } } }",
	} {
		if _, err := NewGuard([]byte(text), "/v1", catalogue(t), nobody, quiet); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// A file is larger than a form and is not read before its operation wants it.
func TestAFileGoesThroughAsItIs(t *testing.T) {
	text := "paths: { /files: { post: { x-action: sample.payment.list, x-reads: true, x-file: true, requestBody: { content: { application/octet-stream: { schema: { type: string } } } } } } }"
	g, err := NewGuard([]byte(text), "/v1", catalogue(t), func(ctx context.Context, _ action.Definition) (context.Context, change.Actor, error) {
		return ctx, change.Actor{Kind: change.User, ID: uuid.New()}, nil
	}, quiet)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("POST /v1/files", g.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, err := io.Copy(io.Discard, r.Body)
		fmt.Fprint(w, n, err)
	})))
	if code, body, _ := call(g.Log(mux), "POST", "/v1/files", strings.Repeat("x", maxBody+5)); code != 200 || body != fmt.Sprint(maxBody+5, " <nil>") {
		t.Errorf("a large file: %d %s", code, body)
	}
	if code, _, _ := call(g.Log(mux), "POST", "/v1/files", strings.Repeat("x", maxBody+5), "Sec-Fetch-Site", "cross-site"); code != 403 {
		t.Errorf("a file from another site: %d", code)
	}
}

func TestContentMustFitTheAgreement(t *testing.T) {
	reached := 0
	h := server(t, func(ctx context.Context, _ action.Definition) (context.Context, change.Actor, error) {
		return ctx, change.Actor{Kind: change.User, ID: uuid.New()}, nil
	}, func(http.ResponseWriter, *http.Request) { reached++ })
	for body, field := range map[string]string{
		`{}`:                                  "amount",
		`{"amount":5}`:                        "amount",
		`{"amount":"5","note":"too long"}`:    "note",
		`{"amount":"5","office":""}`:          "office",
		`{"amount":"5","office":"5"}`:         "office",
		`{"amount":"5","nota":"x"}`:           "",
		`{"amount":"5","to":[{"kind":"c"}]}`:  "to.0.kind",
		`{"amount":"5","to":[{"kinds":"a"}]}`: "to.0",
	} {
		number, _ := uuid.NewV7()
		code, _, p := call(h, "POST", "/v1/pay", body, "Request-Number", number.String())
		if got, _ := p["field"].(string); code != 422 || got != field {
			t.Errorf("%s: %d %v", body, code, p)
		}
	}
	number, _ := uuid.NewV7()
	if code, _, p := call(h, "POST", "/v1/pay", `{"amount`, "Request-Number", number.String()); code != 400 || p["code"] != "not_readable" {
		t.Errorf("broken content: %d %v", code, p)
	}
	if reached != 0 {
		t.Errorf("%d wrong requests reached the work", reached)
	}
}
