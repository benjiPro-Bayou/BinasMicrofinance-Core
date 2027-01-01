package line

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"binascore.local/backend/partner/internal/forms"
	"binascore.local/backend/platform/inside"
)

var here = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}

var send = inside.PartnerService{Service: "send", Method: "POST", Path: "/pay", Fields: []inside.PartnerField{{Ours: "reference", Theirs: "ref"}},
	Reads: []inside.PartnerRead{{What: "code", Theirs: "code"}}, Answers: []inside.PartnerAnswer{{Theirs: "00", Result: "paid"}, {Theirs: "14", Result: "failed"}}}

// partner answers as do says, and counts the payments that reached it.
func partner(t *testing.T, do http.HandlerFunc) (*httptest.Server, *atomic.Int32, *Lines, inside.PartnerLine) {
	t.Helper()
	var got atomic.Int32
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pay" {
			got.Add(1)
			// Read at once, or the server does not notice that we went away.
			body, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		do(w, r)
	}))
	t.Cleanup(s.Close)
	authority := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw}))
	l := New(here, func(context.Context, inside.PartnerLine) (Secret, error) {
		return Secret{"authority": authority, "key": "k-1", "user": "u", "password": "p", "client_id": "c", "client_secret": "s", "sign_key": "shared"}, nil
	})
	return s, &got, l, inside.PartnerLine{Code: "P", Type: "json", Address: s.URL, SignIn: "key", WaitSeconds: 1}
}

func says(text string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, text) }
}

func expect(t *testing.T, what string, r inside.PartnerResult, want string) {
	t.Helper()
	if got := r.Result + " " + r.Problem; got != want {
		t.Errorf("%s: %q, want %q", what, got, want)
	}
}

// Whatever happens after the connection, the money may have moved: nothing is
// sent again and nothing counts as failed (R20).
func TestUnknownIsNeitherFailedNorSentAgain(t *testing.T) {
	for name, x := range map[string]struct {
		do   http.HandlerFunc
		want string
	}{
		"paid":                 {says(`{"code":"00"}`), "paid "},
		"refused":              {func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(400); says(`{"code":"14"}`)(w, r) }, "failed "},
		"a code nobody set":    {says(`{"code":"77"}`), "unknown code_not_known"},
		"a page of a server":   {func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(502); says(`<html>`)(w, r) }, "unknown answer_unreadable"},
		"no answer in time":    {func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, "unknown no_answer"},
		"the connection broke": {func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, "unknown no_answer"},
		"an endless answer":    {says(strings.Repeat("x", maxAnswer+10)), "unknown no_answer"},
		"sent elsewhere":       {func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/other", 307) }, "unknown answer_unreadable"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, got, l, to := partner(t, x.do)
			expect(t, name, l.Send(t.Context(), to, send, forms.Values{"reference": "1"}), x.want)
			if got.Load() != 1 {
				t.Errorf("the partner got it %d times", got.Load())
			}
		})
	}
}

// The Go library repeats a request by itself when an open connection turns out
// to be closed. For a payment that must not happen.
func TestAnOpenConnectionThatBreaks(t *testing.T) {
	var n atomic.Int32
	_, got, l, to := partner(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 2 {
			panic(http.ErrAbortHandler)
		}
		says(`{"code":"00"}`)(w, r)
	})
	expect(t, "first", l.Send(t.Context(), to, send, forms.Values{"reference": "1"}), "paid ")
	expect(t, "second", l.Send(t.Context(), to, send, forms.Values{"reference": "2"}), "unknown no_answer")
	if got.Load() != 2 {
		t.Errorf("the partner got %d, not 2", got.Load())
	}
}

func TestSurelyNotSent(t *testing.T) {
	s, got, l, to := partner(t, says(`{"code":"00"}`))
	ask := func(what, want string, change func(*Lines, *inside.PartnerLine, *inside.PartnerService)) {
		t.Helper()
		line, service := to, send
		other := New(here, l.Secret)
		change(other, &line, &service)
		expect(t, what, other.Send(t.Context(), line, service, forms.Values{"reference": "1"}), want)
	}
	ask("no secret", "not_sent no_access", func(l *Lines, _ *inside.PartnerLine, _ *inside.PartnerService) {
		l.Secret = func(context.Context, inside.PartnerLine) (Secret, error) { return nil, errors.New("away") }
	})
	ask("an empty secret", "not_sent no_access", func(l *Lines, _ *inside.PartnerLine, _ *inside.PartnerService) {
		l.Secret = func(context.Context, inside.PartnerLine) (Secret, error) { return Secret{}, nil }
	})
	ask("a certificate that nobody knows", "not_sent no_connection", func(l *Lines, _ *inside.PartnerLine, _ *inside.PartnerService) {
		l.Secret = func(context.Context, inside.PartnerLine) (Secret, error) { return Secret{"key": "k"}, nil }
	})
	ask("our own network", "not_sent no_connection", func(l *Lines, _ *inside.PartnerLine, _ *inside.PartnerService) { l.reachable = nil })
	ask("a wrong setting", "not_sent wrong_setting", func(_ *Lines, _ *inside.PartnerLine, s *inside.PartnerService) { s.Path = "/{to_alias}" })
	ask("no token", "not_sent no_access", func(_ *Lines, to *inside.PartnerLine, _ *inside.PartnerService) {
		to.SignIn, to.TokenPath = "oauth2", "/token"
	})
	s.Close()
	ask("nobody there", "not_sent no_connection", func(*Lines, *inside.PartnerLine, *inside.PartnerService) {})
	if got.Load() != 0 {
		t.Errorf("the partner got %d", got.Load())
	}
}

func TestSignIn(t *testing.T) {
	var tokens atomic.Int32
	_, _, l, to := partner(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		user, password, _ := r.BasicAuth()
		moment := r.Header.Get("X-Signature-Time")
		switch {
		case r.URL.Path == "/token" && user == "c" && password == "s":
			says(`{"access_token":"t`+strconv.Itoa(int(tokens.Add(1)))+`","expires_in":3600}`)(w, r)
		case r.Header.Get("X-Key") == "k-1", user == "u" && password == "p", r.Header.Get("Authorization") == "Bearer t1",
			moment != "" && r.Header.Get("X-Signature") == Signature("POST", "/pay", body, "shared", moment):
			says(`{"code":"00"}`)(w, r)
		default:
			w.WriteHeader(401)
			says(`{"code":"14"}`)(w, r)
		}
	})
	for name, change := range map[string]func(*inside.PartnerLine){
		"key":      func(to *inside.PartnerLine) { to.KeyHeader = "X-Key" },
		"password": func(to *inside.PartnerLine) { to.SignIn = "password" },
		"oauth2":   func(to *inside.PartnerLine) { to.SignIn, to.TokenPath = "oauth2", "/token" },
		"signed":   func(to *inside.PartnerLine) { to.SignIn, to.Signed = "none", true },
	} {
		line := to
		change(&line)
		for range 2 {
			expect(t, name, l.Send(t.Context(), line, send, forms.Values{"reference": "1"}), "paid ")
		}
	}
	if tokens.Load() != 1 {
		t.Errorf("signed in %d times", tokens.Load())
	}
}

func TestCard(t *testing.T) {
	s, _, l, to := partner(t, says("")) // only for its certificate
	answers := make(chan string, 2)
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: s.TLS.Certificates})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			c, err := listener.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(3 * time.Second))
				var size [2]byte
				if _, err := io.ReadFull(c, size[:]); err != nil {
					return
				}
				_, _ = io.ReadFull(c, make([]byte, int(size[0])<<8|int(size[1])))
				answer := <-answers
				_, _ = c.Write(append([]byte{byte(len(answer) >> 8), byte(len(answer))}, answer...))
			}(c)
		}
	}()
	to.Type, to.SignIn, to.Address = "iso8583", "none", listener.Addr().String()
	to.SignIn = "certificate"
	expect(t, "without a certificate", l.Send(t.Context(), to, card, forms.Values{"reference": "1"}), "not_sent no_access")
	to.SignIn = "key" // the secret still brings the authority
	answers <- "0210" + "0000000002000000" + "00"
	expect(t, "paid", l.Send(t.Context(), to, card, forms.Values{"reference": "1"}), "paid ")
	answers <- "0210"
	expect(t, "a short answer", l.Send(t.Context(), to, card, forms.Values{"reference": "1"}), "unknown answer_unreadable")
}

var card = inside.PartnerService{Service: "send", Method: "0200", Fields: []inside.PartnerField{{Ours: "reference", Theirs: "37"}},
	Reads: []inside.PartnerRead{{What: "code", Theirs: "39"}}, Answers: []inside.PartnerAnswer{{Theirs: "00", Result: "paid"}}}
