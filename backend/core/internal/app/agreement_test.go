package app

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/google/uuid"

	"binascore.local/backend/gen/coreapi"
)

// The agreement, for comparing every answer of every test with it (A11.6).
var agreed = sync.OnceValues(func() (*openapi3.T, error) {
	d, err := openapi3.NewLoader().LoadFromData(coreapi.Spec)
	if err != nil {
		return nil, err
	}
	for _, s := range d.Components.Schemas {
		closed(s.Value)
	}
	for _, p := range d.Paths.Map() {
		for _, o := range p.Operations() {
			for _, r := range o.Responses.Map() {
				if c := r.Value.Content.Get("application/json"); c != nil && c.Schema.Ref == "" {
					closed(c.Schema.Value)
				}
			}
		}
	}
	return d, nil
})

// closed makes a field that the agreement does not tell about a mistake.
func closed(s *openapi3.Schema) {
	no := false
	if len(s.Properties) > 0 && s.AdditionalProperties.Has == nil && s.AdditionalProperties.Schema == nil {
		s.AdditionalProperties.Has = &no
	}
	for _, p := range s.Properties {
		if p.Ref == "" {
			closed(p.Value)
		}
	}
	if s.Items != nil && s.Items.Ref == "" {
		closed(s.Items.Value)
	}
}

func placeInAgreement(d *openapi3.T, path string) string {
	parts := strings.Split(path, "/")
	best, fixed := "", -1
	for template := range d.Paths.Map() {
		t := strings.Split(template, "/")
		if len(t) != len(parts) {
			continue
		}
		same := 0
		for n := range t {
			if t[n] == parts[n] {
				same++
			} else if !strings.HasPrefix(t[n], "{") {
				same = -1
				break
			}
		}
		if same > fixed {
			best, fixed = template, same
		}
	}
	return best
}

// answered holds every operation that a test got a good answer from, and
// refused every code of a refusal that a test has seen, with its operation.
var answered, refused sync.Map

// fitsAgreement compares an answer with what the agreement says about it.
func fitsAgreement(method, path string, status int, header http.Header, body []byte) error {
	d, err := agreed()
	if err != nil {
		return err
	}
	path, _, _ = strings.Cut(path, "?")
	place := placeInAgreement(d, path)
	if place == "" {
		return nil // the test asks for something that does not exist
	}
	o := d.Paths.Value(place).GetOperation(method)
	if o == nil {
		return nil
	}
	r := o.Responses.Value(strconv.Itoa(status))
	kind := "application/json"
	if r == nil {
		if status < 400 {
			return fmt.Errorf("the agreement does not know the answer %d", status)
		}
		r, kind = o.Responses.Default(), "application/problem+json"
	}
	got, _, _ := strings.Cut(header.Get("Content-Type"), ";")
	c := r.Value.Content[got]
	if c == nil || kind == "application/problem+json" && got != kind {
		return fmt.Errorf("the agreement does not know %s for the answer %d", got, status)
	}
	if status < 300 {
		answered.Store(method+" "+place, true)
	}
	if got != "application/json" && got != "application/problem+json" {
		return nil
	}
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		return err
	}
	if p, ok := value.(object); ok && kind == "application/problem+json" {
		refused.LoadOrStore(p["code"], method+" "+place)
	}
	return c.Schema.Value.VisitJSON(value, openapi3.VisitAsResponse(), openapi3.WithStringFormatValidator("uuid", openapi3.NewCallbackValidator(func(text string) error { return uuid.Validate(text) })))
}

// TestMain looks at the end whether a test got an answer of every operation,
// and whether staff read words for every refusal.
func TestMain(m *testing.M) {
	code := m.Run()
	if chosen := flag.Lookup("test.run").Value.String() + flag.Lookup("test.skip").Value.String() + flag.Lookup("test.list").Value.String(); chosen == "" && !testing.Short() {
		if neverAnswered(os.Stderr)+withoutWords(os.Stderr) > 0 {
			code = 1
		}
	}
	os.Exit(code)
}

func neverAnswered(w io.Writer) int {
	d, err := agreed()
	if err != nil {
		fmt.Fprintln(w, err)
		return 1
	}
	var list []string
	for path, p := range d.Paths.Map() {
		for method := range p.Operations() {
			if _, seen := answered.Load(method + " " + path); !seen {
				list = append(list, method+" "+path)
			}
		}
	}
	slices.Sort(list)
	for _, o := range list {
		fmt.Fprintln(w, "no test compares a good answer with the agreement:", o)
	}
	return len(list)
}

// withoutWords looks for refusals that the portals have no words for. Then
// somebody at a counter reads only a number for the administrator.
func withoutWords(w io.Writer) (missing int) {
	words, err := os.ReadFile("../../../../frontend/packages/staff-web/src/problems.ts")
	if err != nil {
		fmt.Fprintln(w, err)
		return 1
	}
	refused.Range(func(code, place any) bool {
		if !regexp.MustCompile(`\b`+code.(string)+`\b`).Match(words) && !slices.Contains(onlyForPrograms, code.(string)) {
			fmt.Fprintf(w, "staff read no words for the refusal %s of %s: write them in problems.ts\n", code, place)
			missing++
		}
		return true
	})
	return missing
}

// onlyForPrograms are refusals that a page of ours never causes.
var onlyForPrograms = []string{"id_form", "key_wrong", "request_number_missing"}

func TestTheComparisonFindsMistakes(t *testing.T) {
	d, err := agreed()
	if err == nil {
		err = d.Validate(ctx)
	}
	if err != nil {
		t.Fatal(err)
	}
	good := `{"items":[]}`
	header := http.Header{"Content-Type": {"application/json"}}
	for name, wrong := range map[string]func() error{
		"another field": func() error { return fitsAgreement("GET", "/systems", 200, header, []byte(`{"items":[],"more":1}`)) },
		"no field":      func() error { return fitsAgreement("GET", "/systems", 200, header, []byte(`{}`)) },
		"another kind": func() error {
			return fitsAgreement("GET", "/systems", 200, http.Header{"Content-Type": {"text/html"}}, []byte(good))
		},
		"another code": func() error { return fitsAgreement("GET", "/systems", 202, header, []byte(good)) },
		"deeper":       func() error { return fitsAgreement("GET", "/systems/"+newID()+"/agreement", 200, header, []byte(`[]`)) },
	} {
		if wrong() == nil {
			t.Errorf("%s is not found", name)
		}
	}
	if err := fitsAgreement("GET", "/systems", 200, header, []byte(good)); err != nil {
		t.Error(err)
	}
}
