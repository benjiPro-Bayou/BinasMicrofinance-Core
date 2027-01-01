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
	"net/url"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/google/uuid"
	"go.yaml.in/yaml/v4"

	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/vault"
)

// maxBody is enough for every form. An operation that takes a file (x-file)
// reads it itself, up to maxFile, and may take fileTime for it.
const (
	maxBody  = 1 << 20
	maxLarge = 16 << 20 // for an operation marked x-large, such as one with pictures
	maxFile  = 100 << 20
	fileTime = 10 * time.Minute
)

// Problem is an answer that says what is wrong.
type Problem struct {
	Status  int
	Code    string
	Message string
	// Field says which field of the form is wrong, for example "name".
	Field string
}

func (p Problem) Error() string { return p.Code + ": " + p.Message }

// Wrong is a problem with one field of a form.
func Wrong(field, code, message string) Problem {
	return Problem{Status: http.StatusUnprocessableEntity, Code: code, Message: message, Field: field}
}

type operation struct {
	public bool
	action action.Definition
	body   *openapi3.Schema
	// numbered: the sender must give a request number. Everything with a place
	// in the role matrix does; for the rest the agreement decides.
	numbered bool
	file     bool
	large    bool
	values   []*openapi3.Parameter
}

// Authorise finds out who asks and whether they may do the action. What it
// adds to the context is there for the module. It is not asked for a guest.
type Authorise func(ctx context.Context, d action.Definition) (context.Context, change.Actor, error)

// ErrNobody: there is no session, or it is over.
var ErrNobody = Problem{Status: http.StatusUnauthorized, Code: "not_signed_in", Message: "sign in first"}

type Guard struct {
	operations map[string]operation
	authorise  Authorise
	log        *slog.Logger
}

// ForGuests says whether an address is for somebody who is not signed in.
func (g *Guard) ForGuests(pattern string) bool {
	o := g.operations[pattern]
	return !o.public && o.action.Kind == action.Guest
}

// NewGuard reads the agreement. An operation that is neither public nor tied
// to an action of the catalogue is an error, so it can not be forgotten.
func NewGuard(spec []byte, base string, catalogue *action.Catalogue, authorise Authorise, log *slog.Logger) (*Guard, error) {
	var document struct {
		Paths map[string]map[string]struct {
			Security *[]map[string][]string `yaml:"security"`
			Action   action.Name            `yaml:"x-action"`
			// Reads: asks with a content too long for an address, and changes
			// nothing.
			Reads bool `yaml:"x-reads"`
			// File: the content is a file and not a form.
			File bool `yaml:"x-file"`
			// Large: the form holds pictures.
			Large bool `yaml:"x-large"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(spec, &document); err != nil {
		return nil, fmt.Errorf("agreement: %w", err)
	}
	agreement, err := openapi3.NewLoader().LoadFromData(spec)
	if err != nil {
		return nil, fmt.Errorf("agreement: %w", err)
	}
	if agreement.Components != nil {
		for _, s := range agreement.Components.Schemas {
			onlyKnownFields(s.Value)
		}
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
			if o.Reads && (d.Kind != action.View && d.Kind != action.Own || method != "post") {
				return nil, fmt.Errorf("%s: only a POST with an action that looks can be marked x-reads", name)
			}
			if reads := d.Kind == action.View || d.Kind == action.Own && method == "get"; (method == "get") != reads && !o.Reads {
				return nil, fmt.Errorf("%s: a %s action does not fit this method", name, d.Kind)
			}
			// A change is kept with its content until somebody approves it, and a
			// file is too large for that.
			if o.File && !o.Reads {
				return nil, fmt.Errorf("%s: a change does not take a file; upload it first", name)
			}
			var body *openapi3.Schema
			if b := agreement.Paths.Value(path).GetOperation(strings.ToUpper(method)).RequestBody; b != nil && !o.File {
				if body = b.Value.Content["application/json"].Schema.Value; body == nil {
					return nil, fmt.Errorf("%s: the form of the content is missing", name)
				}
			}
			numbered := d.Kind == action.Change || d.Kind == action.Money ||
				agreement.Paths.Value(path).GetOperation(strings.ToUpper(method)).Parameters.GetByInAndName("header", "Request-Number") != nil
			this := operation{action: d, body: body, numbered: numbered, file: o.File, large: o.Large}
			for _, p := range agreement.Paths.Value(path).GetOperation(strings.ToUpper(method)).Parameters {
				if p.Value.In == "path" || p.Value.In == "query" {
					this.values = append(this.values, p.Value)
				}
			}
			g.operations[name] = this
		}
	}
	return g, nil
}

// onlyKnownFields refuses a field that the agreement does not have, because
// a wrong spelling would otherwise be ignored without a word.
func onlyKnownFields(s *openapi3.Schema) {
	no := false
	if len(s.Properties) > 0 && s.AdditionalProperties.Has == nil && s.AdditionalProperties.Schema == nil {
		s.AdditionalProperties.Has = &no
	}
	for _, p := range s.Properties {
		if p.Ref == "" {
			onlyKnownFields(p.Value)
		}
	}
	if s.Items != nil && s.Items.Ref == "" {
		onlyKnownFields(s.Items.Value)
	}
}

var isUUID = openapi3.NewCallbackValidator(func(text string) error { return uuid.Validate(text) })

// fits compares the content with the agreement: required fields, lengths,
// known choices.
func (o operation) fits(content []byte) error {
	if o.body == nil {
		if len(content) > 0 {
			return Problem{Status: http.StatusBadRequest, Code: "not_readable", Message: "this address takes no content"}
		}
		return nil
	}
	var value any
	if err := json.Unmarshal(content, &value); err != nil {
		return Problem{Status: http.StatusBadRequest, Code: "not_readable", Message: "the content is not JSON"}
	}
	err := o.body.VisitJSON(value, openapi3.VisitAsRequest(), openapi3.WithStringFormatValidator("uuid", isUUID))
	var wrong *openapi3.SchemaError
	if errors.As(err, &wrong) {
		return inWords(wrong)
	}
	return err
}

func inWords(wrong *openapi3.SchemaError) Problem {
	field := strings.Join(wrong.JSONPointer(), ".")
	if wrong.Value == "" { // for example no office or no date chosen
		return Wrong(field, "field_missing", "this field is empty")
	}
	text := wrong.Reason
	switch {
	case wrong.SchemaField == "pattern":
		text = "this does not have the right form"
	case wrong.SchemaField == "maxLength" && wrong.Schema.MaxLength != nil:
		text = fmt.Sprintf("this has more than %d letters", *wrong.Schema.MaxLength)
	}
	return Wrong(field, "field_wrong", text)
}

// Form is one form of the agreement, for what does not come in a request, such
// as the rows of a file.
type Form struct{ schema *openapi3.Schema }

func NewForm(spec []byte, name string) (Form, error) {
	agreement, err := openapi3.NewLoader().LoadFromData(spec)
	if err != nil {
		return Form{}, fmt.Errorf("agreement: %w", err)
	}
	s := agreement.Components.Schemas[name]
	if s == nil {
		return Form{}, fmt.Errorf("agreement: there is no form %s", name)
	}
	return Form{s.Value}, nil
}

// Check gives everything that does not fit, and not only the first of it.
func (f Form) Check(content any) (out []Problem, _ error) {
	text, err := json.Marshal(content)
	if err != nil {
		return nil, err
	}
	var value any
	if err := json.Unmarshal(text, &value); err != nil {
		return nil, err
	}
	var add func(error) error
	add = func(err error) error {
		var many openapi3.MultiError
		var wrong *openapi3.SchemaError
		switch {
		case err == nil:
		case errors.As(err, &many):
			for _, e := range many {
				if err := add(e); err != nil {
					return err
				}
			}
		case errors.As(err, &wrong):
			out = append(out, inWords(wrong))
		default:
			return err
		}
		return nil
	}
	return out, add(f.schema.VisitJSON(value, openapi3.VisitAsRequest(), openapi3.MultiErrors(), openapi3.WithStringFormatValidator("uuid", isUUID)))
}

// addressFits compares the values in the address with the agreement: known
// choices, forms, smallest and largest numbers.
func (o operation) addressFits(r *http.Request) error {
	query := r.URL.Query()
	for _, p := range o.values {
		texts := query[p.Name]
		if p.In == "path" {
			texts = []string{r.PathValue(p.Name)}
		}
		for _, text := range texts {
			var value any = text
			if s := p.Schema.Value; s.Type.Is("integer") {
				n, err := strconv.ParseInt(text, 10, 64)
				if err != nil {
					return Problem{Status: http.StatusBadRequest, Code: "not_readable", Message: p.Name + " needs a number"}
				}
				value = n
			} else if !s.Type.Is("string") {
				continue
			}
			if err := p.Schema.Value.VisitJSON(value, openapi3.WithStringFormatValidator("uuid", isUUID)); err != nil {
				if p.In == "path" {
					return Problem{Status: http.StatusNotFound, Code: "not_found", Message: "this address does not exist"}
				}
				reason := "is not allowed here"
				var wrong *openapi3.SchemaError
				if errors.As(err, &wrong) {
					reason = wrong.Reason
				}
				return Problem{Status: http.StatusBadRequest, Code: "not_readable", Message: p.Name + ": " + reason}
			}
		}
	}
	return nil
}

type asked struct {
	reference string
	actor     change.Actor
	action    action.Definition
	number    uuid.UUID
	content   []byte
	note      string
	corrects  uuid.UUID
}

type key struct{}

// Request gives the change request of an operation that changes something.
// The approval is added by the module.
func Request(ctx context.Context) (change.Request, error) {
	a, ok := ctx.Value(key{}).(*asked)
	if !ok || a.number == uuid.Nil {
		return change.Request{}, errors.New("httpapi: this operation does not change anything")
	}
	return change.Request{Number: a.number, Action: a.action.Name, Kind: a.action.Kind, Actor: a.actor, Content: a.content, Note: a.note, Corrects: a.corrects}, nil
}

// Wrap goes around each operation, inside the router, so the pattern of the
// route is known.
func (g *Guard) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o, known := g.operations[r.Pattern]
		if !known {
			g.Refuse(w, r, Problem{Status: http.StatusNotFound, Code: "not_found", Message: "this address does not exist"})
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
		// A page of another site may not use the session of a person who has
		// both open. The cookie does not go along either.
		if r.Method != http.MethodGet && r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			g.Refuse(w, r, Problem{Status: http.StatusForbidden, Code: "other_site", Message: "this request comes from another site"})
			return
		}
		a.action = o.action
		if o.action.Kind != action.Guest {
			ctx, actor, err := g.authorise(r.Context(), o.action)
			if err != nil {
				g.Refuse(w, r, err)
				return
			}
			r, a.actor = r.WithContext(ctx), actor
		}
		if err := o.addressFits(r); err != nil {
			g.Refuse(w, r, err)
			return
		}
		if r.Method != http.MethodGet {
			var err error
			if a.number, err = uuid.Parse(r.Header.Get("Request-Number")); err != nil && o.numbered {
				g.Refuse(w, r, change.ErrNumberMissing)
				return
			} else if err != nil {
				if a.number, err = uuid.NewV7(); err != nil {
					g.Refuse(w, r, err)
					return
				}
			}
			// A header holds only simple letters, so the note comes encoded.
			note, err := url.QueryUnescape(r.Header.Get("Request-Note"))
			if a.note = strings.TrimSpace(note); err != nil || utf8.RuneCountInString(a.note) > 300 || strings.ContainsFunc(a.note, unicode.IsControl) {
				g.Refuse(w, r, Wrong("note", "field_wrong", "this note cannot be read or is too long"))
				return
			}
			if text := r.Header.Get("Request-Corrects"); text != "" {
				if a.corrects, err = uuid.Parse(text); err != nil {
					g.Refuse(w, r, Problem{Status: http.StatusBadRequest, Code: "not_readable", Message: "Request-Corrects needs the number of a request"})
					return
				}
			}
			if o.file {
				c := http.NewResponseController(w)
				if err := errors.Join(c.SetReadDeadline(time.Now().Add(fileTime)), c.SetWriteDeadline(time.Now().Add(fileTime))); err != nil && !errors.Is(err, http.ErrNotSupported) {
					g.Refuse(w, r, err)
					return
				}
				r.Body = http.MaxBytesReader(w, r.Body, maxFile)
				next.ServeHTTP(w, r)
				return
			}
			most := int64(maxBody)
			if o.large {
				most = maxLarge
			}
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, most))
			if err != nil {
				g.Refuse(w, r, Problem{Status: http.StatusRequestEntityTooLarge, Code: "too_large", Message: "the request is too large"})
				return
			}
			if err := o.fits(body); err != nil {
				g.Refuse(w, r, err)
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
					g.answer(rec, a.reference, Problem{Status: http.StatusInternalServerError, Code: "program_error", Message: "something went wrong here"})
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
		return Problem{Status: http.StatusBadRequest, Code: "request_number_missing", Message: "the header Request-Number needs a UUID of version 7"}
	case errors.Is(err, change.ErrNumberTime):
		return Problem{Status: http.StatusBadRequest, Code: "request_number_time", Message: "the time in the request number is too old or in the future; correct the clock with server_time, and for an old request ask for its status"}
	case errors.Is(err, change.ErrNumberReused):
		return Problem{Status: http.StatusConflict, Code: "request_number_reused", Message: "this request number was already used for something else"}
	case errors.Is(err, vault.ErrMoneyStopped):
		return Problem{Status: http.StatusServiceUnavailable, Code: "money_stopped", Message: "no money moves at this moment; try again later with the same request number"}
	case errors.Is(err, change.ErrBusy):
		return Problem{Status: http.StatusServiceUnavailable, Code: "busy", Message: "try again with the same request number"}
	}
	return Problem{Status: http.StatusInternalServerError, Code: "program_error", Message: "something went wrong here"}
}

func (g *Guard) answer(w http.ResponseWriter, reference string, p Problem) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(p.Status)
	content := map[string]any{
		"code": p.Code, "message": p.Message, "reference": reference, "server_time": time.Now().UTC(),
	}
	if p.Field != "" {
		content["field"] = p.Field
	}
	_ = json.NewEncoder(w).Encode(content)
}
