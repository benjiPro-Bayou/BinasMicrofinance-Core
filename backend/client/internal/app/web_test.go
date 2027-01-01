package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"binascore.local/backend/platform/inside"
)

// browses asks as a browser does, with the cookie if there is one.
func (s *scene) browses(method, path, token, cookie, body string, more ...string) *httptest.ResponseRecorder {
	s.Helper()
	r := httptest.NewRequest(method, "http://app.test/app/v1"+path, strings.NewReader(body))
	r.Header.Set("X-Forwarded-For", "196.188.1.2")
	r.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0) Firefox/140.0")
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: "__Host-binas_client", Value: cookie})
	}
	for n := 0; n < len(more); n += 2 {
		r.Header.Set(more[n], more[n+1])
	}
	w := httptest.NewRecorder()
	s.app.Handler().ServeHTTP(w, r)
	return w
}

// The session of online banking is in a cookie that no page can read, and no
// other site can use it (A9.1, A23.8).
func TestSessionInTheBrowser(t *testing.T) {
	s := newScene(t)
	w := s.browses("POST", "/web/sign-in", "", "old", `{"username":"marta.1","password":"green-Coffee-41"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"by":"sms"`) {
		t.Fatalf("the password: %d %s", w.Code, w.Body)
	}
	if got := s.got("/web/sign-in").(inside.WebSignIn); got.Browser != "Firefox on Windows" || got.Origin != "196.188.1.2" {
		t.Errorf("the core hears: %+v", got)
	}
	w = s.browses("POST", "/web/code", "try-1", "", `{"code":"123456"}`)
	set := w.Header().Get("Set-Cookie")
	if w.Code != 200 || strings.Contains(w.Body.String(), "session-1") {
		t.Errorf("the page hears the token: %d %s", w.Code, w.Body)
	}
	for _, part := range []string{"__Host-binas_client=session-1", "Path=/", "HttpOnly", "Secure", "SameSite=Strict"} {
		if !strings.Contains(set, part) {
			t.Errorf("the cookie %q has no %s", set, part)
		}
	}
	w = s.browses("GET", "/accounts", "", "session-1", "")
	got, _ := json.Marshal(s.got("/accounts"))
	if w.Code != 200 || string(got) != `{"in":null,"token":"session-1"}` {
		t.Errorf("with the cookie: %d, the core heard %s", w.Code, got)
	}
	if w = s.browses("POST", "/me/code", "", "session-1", "", "Sec-Fetch-Site", "cross-site"); w.Code != 403 {
		t.Errorf("another site uses the cookie: %d", w.Code)
	}
	w = s.browses("POST", "/sign-out", "", "session-1", "")
	if set = w.Header().Get("Set-Cookie"); w.Code != 200 || !strings.Contains(set, "Max-Age=0") {
		t.Errorf("signing out: %d %q", w.Code, set)
	}
}

// A made up token does not save anybody from being counted.
func TestMadeUpTokenIsCounted(t *testing.T) {
	s := newScene(t)
	s.refuse.Store(&inside.Refusal{Status: 401, Code: "sign_in_wrong", Message: "no"})
	wrong := func() int {
		return s.browses("POST", "/web/sign-in", "", "made-up", `{"username":"marta.1","password":"wrong"}`).Code
	}
	s.expect("the first", strconv.Itoa(wrong()), "401")
	if _, err := s.in.Pool.Exec(t.Context(), `UPDATE guard.asked SET refused = 1000`); err != nil {
		t.Fatal(err)
	}
	s.expect("after too many", strconv.Itoa(wrong()), "429")
}

// The paper for the tax office opens with the password and says what it must.
func TestYearAsAFile(t *testing.T) {
	s := newScene(t)
	s.expect("letters of another script", s.problem("POST", "/year/file", "session-1", `{"year":2026,"password":"ሰላም123"}`), "422 password_letters")
	status, text := s.ask("POST", "/year/file", "session-1", `{"year":2026,"password":"blue-Cup-7","language":"am"}`)
	var file struct {
		Number, Name string
		Content      []byte
	}
	if err := json.Unmarshal([]byte(text), &file); err != nil || status != 200 || file.Name != "tax-2026.pdf" {
		t.Fatalf("%d %.200s", status, text)
	}
	s.expect("the check page", s.looks(file.Number, file.Content), "This file is ours and nobody changed it.")
	var open bytes.Buffer
	if err := api.Decrypt(t.Context(), bytes.NewReader(file.Content), &open, model.NewAESConfiguration("blue-Cup-7", "", 256)); err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("KEEP_YEAR"); dir != "" {
		_ = os.WriteFile(dir, open.Bytes(), 0o600)
	}
	words := s.reads(open.Bytes())
	if words == "" {
		return // no reader on this computer
	}
	for _, part := range []string{"70.00", "3.50", "1,234.50", "910.00", "2026-12-31"} {
		if !strings.Contains(words, part) {
			t.Errorf("the paper does not say %s: %s", part, words)
		}
	}
}
