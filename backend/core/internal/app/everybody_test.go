package app

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/google/uuid"

	"go.yaml.in/yaml/v4"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
)

type address struct {
	method, path string
	kind         action.Kind
	values       openapi3.Parameters
}

// addresses are all operations of the agreement that need a user.
func addresses(t testing.TB) (out []address) {
	t.Helper()
	var d struct {
		Paths map[string]map[string]struct {
			Action action.Name `yaml:"x-action"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(coreapi.Spec, &d); err != nil {
		t.Fatal(err)
	}
	catalogue, err := Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	agreement, err := agreed()
	if err != nil {
		t.Fatal(err)
	}
	for path, methods := range d.Paths {
		for method, o := range methods {
			method = strings.ToUpper(method)
			if o.Action != "" { // the others say that the program runs
				is, _ := catalogue.Find(o.Action)
				out = append(out, address{method, path, is.Kind, agreement.Paths.Value(path).GetOperation(method).Parameters})
			}
		}
	}
	slices.SortFunc(out, func(a, b address) int { return strings.Compare(a.path+" "+a.method, b.path+" "+b.method) })
	return out
}

// whole has a value in each place that needs one.
func (a address) whole() string {
	path, query := a.path, url.Values{}
	for _, p := range a.values {
		switch p := p.Value; {
		case p.In == "path":
			path = strings.Replace(path, "{"+p.Name+"}", sample(p.Schema.Value), 1)
		case p.In == "query" && p.Required:
			query.Set(p.Name, sample(p.Schema.Value))
		}
	}
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	return path
}

// raw sends one request and takes any answer, also a file.
func (s tester) raw(method, path string) (int, string) {
	s.t.Helper()
	r := httptest.NewRequest(method, "http://"+s.copy.config.Hosts[0]+"/v1"+path, strings.NewReader("{}"))
	r.Header.Set("X-Forwarded-For", "10.0.0.7")
	r.Header.Set("Request-Number", newID())
	r.Header.Set("Proof-Code", "123456")
	for name, value := range s.header {
		r.Header.Set(name, value)
	}
	for name, value := range s.cookies {
		r.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	w := httptest.NewRecorder()
	s.app.Handler().ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

// Every operation of the agreement refuses a person who did not sign in, a key
// that does not exist, and a user without any role.
func TestEveryOperationAsksForARight(t *testing.T) {
	t.Parallel()
	s, _ := withStaff(t, "2026-12-24")
	_, code := s.newUser("without.role", nil)
	nobody, plain, system := s.browser(), s.begin("without.role", code), s.browser()
	system.header = map[string]string{"Authorization": "Bearer " + strings.Repeat("a", 43)}
	seen := 0
	for _, a := range addresses(t) {
		path := a.whole()
		if a.kind == action.Guest {
			continue // the sign in itself
		}
		seen++
		for who, x := range map[string]tester{"nobody": nobody, "a wrong key": system} {
			if code, text := x.raw(a.method, path); code != 401 {
				t.Errorf("%s %s as %s: %d %.200s", a.method, a.path, who, code, text)
			}
		}
		if a.kind == action.Own {
			continue // everybody has an own account, own files and saved forms
		}
		if code, text := plain.raw(a.method, path); code != 403 || !strings.Contains(text, `"not_allowed"`) {
			t.Errorf("%s %s without a role: %d %.200s", a.method, a.path, code, text)
		}
	}
	if seen < 400 {
		t.Errorf("only %d operations were looked at", seen)
	}
}

// ofEverybody are rules, names and lists that are the same for the whole
// institution. An address that is not in here may never show something of
// another office, so a new one has to be thought about.
var ofEverybody = map[string]bool{
	"/access-review":           true, // when, and how many answers; its users are kept apart
	"/deliveries":              true, // with hidden receivers, and the text only in a test
	"/alias-list":              true, // only how many, and the partner
	"/alias-rule":              true,
	"/approval-rules":          true,
	"/approval-times":          true,
	"/block-rules":             true,
	"/bulk-rule":               true,
	"/client-phones/rule":      true,
	"/client-risk-rules":       true,
	"/client-rules":            true,
	"/complaints/rule":         true,
	"/connections":             true,
	"/counter/rules":           true,
	"/currencies":              true,
	"/field-rule":              true,
	"/institution":             true,
	"/jobs":                    true,
	"/late-loans/rule":         true,
	"/ledger/accounts":         true,
	"/ledger/accounts/{id}":    true,
	"/ledger/activities":       true,
	"/levels":                  true,
	"/loan-applications/form":  true,
	"/loan-calculator":         true,
	"/loan-limits":             true,
	"/loan-rules":              true,
	"/menus":                   true,
	"/message-kinds":           true,
	"/monitoring/days":         true,
	"/monitoring/rules":        true,
	"/my-drawer":               true,
	"/number-formats":          true,
	"/office-names":            true,
	"/online-banking/rule":     true,
	"/offices":                 true,
	"/payment-types":           true,
	"/provisions/rule":         true,
	"/quiet-hours":             true,
	"/remittance-rules":        true,
	"/report-definitions":      true,
	"/report-definitions/{id}": true,
	"/report-schedules":        true,
	"/report-sources":          true,
	"/reports":                 true,
	"/role-matrix":             true,
	"/secrets":                 true,
	"/settings":                true,
	"/unclaimed-money/rule":    true,
	"/vault-keys":              true,
	"/watch-lists":             true,
	"/watch-lists/{id}/loads":  true,
}

// numbersIn gives the numbers of all records in an answer.
func numbersIn(v any, out map[string]bool) {
	switch v := v.(type) {
	case object:
		for name, x := range v {
			if text, is := x.(string); is && name == "id" {
				if _, err := uuid.Parse(text); err == nil {
					out[text] = true
				}
			}
			numbersIn(x, out)
		}
	case []any:
		for _, x := range v {
			numbersIn(x, out)
		}
	}
}

// lookedAt is one address that reads, with what the administrator got.
type lookedAt struct {
	template, path, answer string
	records                map[string]bool
}

// everywhere reads all lists, and the pages of the records in them.
func (s tester) everywhere() (out []lookedAt) {
	s.t.Helper()
	records := map[string][]string{} // of each list
	look := func(template, path string) {
		code, text := s.raw("GET", path)
		if code != 200 {
			return
		}
		l := lookedAt{template, path, text, map[string]bool{}}
		var a any
		if json.Unmarshal([]byte(text), &a) == nil {
			numbersIn(a, l.records)
		}
		records[template] = slices.Sorted(maps.Keys(l.records))
		out = append(out, l)
	}
	var pages []string
	for _, a := range addresses(s.t) {
		switch {
		case a.method != "GET" || a.kind == action.Own || a.path == "/live":
		case strings.Contains(a.path, "{"):
			pages = append(pages, a.path)
		default:
			look(a.path, a.path)
		}
	}
	for _, template := range pages {
		list, rest, _ := strings.Cut(template, "/{")
		if _, rest, _ = strings.Cut(rest, "}"); strings.Contains(rest, "{") {
			continue
		}
		for _, id := range records[list][:min(len(records[list]), 40)] {
			look(template, list+"/"+id+rest)
		}
	}
	return out
}

// strangerFinds: a person with all rights, but only at another office, sees no
// record of the offices that were there before.
func (s tester) strangerFinds(addresses int) {
	t := s.t
	t.Helper()
	mine := s.everywhere()
	far, role := s.office("Far away", "FAR", "Branch", s.top()), newID()
	s.put("/roles/"+role, with(roleForm, object{"name": "Everything at one office", "offices": "own", "exports": true}), "")
	matrix := s.read("/role-matrix")
	var cells []object
	for _, a := range matrix["actions"].([]any) {
		a := a.(object)
		cells = append(cells, object{"role_id": role, "action": a["action"], "level": a["levels"].([]any)[0]})
	}
	s.put("/role-matrix", object{"version": matrix["version"], "cells": cells}, "")
	_, code := s.newUser("from.far", object{"office_id": far, "roles": []any{object{"role_id": role, "starts_on": "2020-01-01", "office_id": far}}})
	stranger := s.begin("from.far", code)

	looked := map[string]bool{}
	for _, l := range mine {
		looked[l.template] = true
		code, text := stranger.raw("GET", l.path)
		if code >= 500 {
			t.Errorf("GET %s from another office: %d %s", l.path, code, text)
		}
		if code != 200 || ofEverybody[l.template] {
			continue
		}
		var a any
		theirs := map[string]bool{}
		if json.Unmarshal([]byte(text), &a) == nil {
			numbersIn(a, theirs)
		}
		same := text == l.answer && strings.ContainsAny(text, "123456789") && !strings.Contains(text, `"items":[]`)
		for id := range theirs {
			same = same || l.records[id]
		}
		if same {
			t.Errorf("GET %s shows another office: %.300s", l.template, text)
		}
	}
	if len(looked) < addresses {
		t.Errorf("only %d addresses were looked at: %v", len(looked), slices.Sorted(maps.Keys(looked)))
	}
}

func TestAnotherOfficeAtTheCounter(t *testing.T) {
	t.Parallel()
	withServed(t).strangerFinds(140)
}

func TestAnotherOfficeAndLoans(t *testing.T) {
	t.Parallel()
	l := pays(t)
	almaz, account := l.saver("Almaz")
	l.lendsTo(almaz, account, "40000", nil)
	tigist, _ := l.saver("Tigist")
	l.asks(l.form(tigist, "20000", nil))
	l.strangerFinds(145)
}
