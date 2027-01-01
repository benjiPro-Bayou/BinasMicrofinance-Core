// Package line sends one message to a partner and says what came of it. It
// never sends anything twice. Its most important answer is the difference between
// "the partner surely did not get it" and "we do not know".
package line

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"binascore.local/backend/partner/internal/forms"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/outside"
)

// maxAnswer is far more than any answer about one payment.
const maxAnswer = 1 << 20

// Short words for the page of a partner. Its own words are not repeated there,
// because they can hold a name or a number.
const (
	NoConnection = "no_connection" // surely not sent
	NoAccess     = "no_access"     // the secret is missing, or the partner gave no token
	WrongSetting = "wrong_setting"
	NoAnswer     = "no_answer"
	Unreadable   = "answer_unreadable"
	StrangeCode  = "code_not_known"
)

// Secret is what the Vault holds for a partner: key, user and password,
// client_id and client_secret, certificate and certificate_key, sign_key, and
// authority when the partner has its own.
type Secret map[string]string

// Lines sends to all partners of one institution.
type Lines struct {
	reachable []netip.Prefix
	// Secret reads the secret of a partner. It is asked each time, so a new
	// key works at once.
	Secret func(ctx context.Context, l inside.PartnerLine) (Secret, error)

	mu      sync.Mutex
	clients map[string]*http.Client
	tokens  map[string]token
}

type token struct {
	value string
	until time.Time
}

func New(reachable []netip.Prefix, secret func(context.Context, inside.PartnerLine) (Secret, error)) *Lines {
	return &Lines{reachable: reachable, Secret: secret, clients: map[string]*http.Client{}, tokens: map[string]token{}}
}

var (
	pemStart = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]+-----`)
	pemEnd   = regexp.MustCompile(`-----END [A-Z0-9 ]+-----`)
)

// secret reads the secret of a partner. The page on which people write it hides
// what they write, and such a field joins all lines. Keys and certificates need
// their first and last line for themselves.
func (l *Lines) secret(ctx context.Context, to inside.PartnerLine) (Secret, error) {
	kept, err := l.Secret(ctx, to)
	if err != nil {
		return nil, err
	}
	whole := make(Secret, len(kept))
	for name, text := range kept {
		whole[name] = pemEnd.ReplaceAllString(pemStart.ReplaceAllString(text, "$0\n"), "\n$0\n")
	}
	return whole, nil
}

func notSent(problem string) inside.PartnerResult {
	return inside.PartnerResult{Result: inside.ResultNotSent, Problem: problem}
}

// Send hands over one message and waits for its answer, once.
func (l *Lines) Send(ctx context.Context, to inside.PartnerLine, s inside.PartnerService, values forms.Values) inside.PartnerResult {
	began := time.Now()
	r := l.send(ctx, to, s, values)
	r.TookMs = int(time.Since(began).Milliseconds())
	return r
}

func (l *Lines) send(ctx context.Context, to inside.PartnerLine, s inside.PartnerService, values forms.Values) inside.PartnerResult {
	m, err := forms.Build(to.Type, s, values)
	if err != nil {
		return notSent(WrongSetting)
	}
	secret := Secret{}
	if to.SignIn != "none" || to.Signed {
		if secret, err = l.secret(ctx, to); err != nil {
			return notSent(NoAccess)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(max(to.WaitSeconds, 1))*time.Second)
	defer cancel()
	var body []byte
	var sent bool
	if to.Type == forms.FILES {
		var answer forms.Message
		if s.AnswerPath != "" && forms.Leaves(s.Service) {
			if answer, err = forms.Build(to.Type, inside.PartnerService{Path: s.AnswerPath}, values); err != nil {
				return notSent(WrongSetting)
			}
		}
		body, sent, err = l.files(ctx, to, secret, s, m, answer)
	} else if to.Type == forms.ISO8583 {
		body, sent, err = l.card(ctx, to, secret, m)
	} else {
		body, sent, err = l.web(ctx, to, secret, m)
	}
	switch {
	case !sent && errors.Is(err, errAccess):
		return notSent(NoAccess)
	case !sent && errors.Is(err, errAddress):
		return notSent(WrongSetting)
	case !sent:
		return notSent(NoConnection)
	case err != nil:
		return inside.PartnerResult{Result: inside.ResultUnknown, Problem: NoAnswer}
	}
	a := forms.Read(to.Type, s, body)
	r := inside.PartnerResult{Result: a.Result, Code: a.Code, Why: a.Why, Found: a.Found}
	if a.Result == inside.ResultUnknown {
		if r.Problem = StrangeCode; a.Code == "" {
			r.Problem = Unreadable
		}
	}
	return r
}

var (
	errAccess  = errors.New("line: the secret does not fit")
	errAddress = errors.New("line: this address is wrong")
)

func (l *Lines) web(ctx context.Context, to inside.PartnerLine, secret Secret, m forms.Message) (answer []byte, sent bool, err error) {
	client, err := l.client(to, secret)
	if err != nil {
		return nil, false, err
	}
	r, err := http.NewRequestWithContext(ctx, m.Method, strings.TrimSuffix(to.Address, "/")+m.Path, bytes.NewReader(m.Body))
	if err != nil {
		return nil, false, errAddress
	}
	if m.Type != "" {
		r.Header.Set("Content-Type", m.Type)
		r.Header.Set("Accept", m.Type)
	}
	switch to.SignIn {
	case "key":
		if secret["key"] == "" {
			return nil, false, errAccess
		}
		header := to.KeyHeader
		if header == "" {
			header = "Authorization"
		}
		r.Header.Set(header, secret["key"])
	case "password":
		if secret["user"] == "" || secret["password"] == "" {
			return nil, false, errAccess
		}
		r.SetBasicAuth(secret["user"], secret["password"])
	case "oauth2":
		value, err := l.token(ctx, client, to, secret)
		if err != nil {
			return nil, false, err
		}
		r.Header.Set("Authorization", "Bearer "+value)
	}
	if to.Signed {
		if secret["sign_key"] == "" {
			return nil, false, errAccess
		}
		Sign(r, m.Body, secret["sign_key"], time.Now())
	}
	// From the moment that a connection is there, part of the message may have
	// arrived, whatever goes wrong afterwards.
	var mu sync.Mutex
	connected := false
	r = r.WithContext(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) {
		mu.Lock()
		defer mu.Unlock()
		connected = true
	}}))
	// A second try of the Go library on a broken connection would be a second
	// payment. Without a way to read the content again it makes none.
	r.GetBody = nil
	response, err := client.Do(r)
	mu.Lock()
	sent = connected
	mu.Unlock()
	if err != nil {
		return nil, sent, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized {
		l.forget(to)
	}
	answer, err = io.ReadAll(io.LimitReader(response.Body, maxAnswer+1))
	if err == nil && len(answer) > maxAnswer {
		err = errors.New("line: the answer is too long")
	}
	// The code in the answer decides, not the status: many partners refuse a
	// payment with 400 and say why, and a server between us may say 500 after
	// the payment went through.
	return answer, true, err
}

func key(to inside.PartnerLine) string { return to.Code + " " + strconv.FormatBool(to.Test) }

// Sign puts the time and a signature on a request: HMAC with SHA-256 over the
// time, the method, the path and the content, each on its own line.
func Sign(r *http.Request, body []byte, with string, at time.Time) {
	moment := strconv.FormatInt(at.Unix(), 10)
	r.Header.Set("X-Signature-Time", moment)
	r.Header.Set("X-Signature", Signature(r.Method, r.URL.RequestURI(), body, with, moment))
}

func Signature(method, path string, body []byte, with, moment string) string {
	h := hmac.New(sha256.New, []byte(with))
	h.Write([]byte(moment + "\n" + method + "\n" + path + "\n"))
	h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}

func encryption(to inside.PartnerLine, secret Secret) (*tls.Config, error) {
	c := &tls.Config{MinVersion: tls.VersionTLS12}
	if text := secret["authority"]; text != "" {
		c.RootCAs = x509.NewCertPool()
		if !c.RootCAs.AppendCertsFromPEM([]byte(text)) {
			return nil, errAccess
		}
	}
	if to.SignIn == "certificate" {
		pair, err := tls.X509KeyPair([]byte(secret["certificate"]), []byte(secret["certificate_key"]))
		if err != nil {
			return nil, errAccess
		}
		c.Certificates = []tls.Certificate{pair}
	}
	return c, nil
}

// client keeps the connections to a partner open, as long as its address and
// its certificate stay the same.
func (l *Lines) client(to inside.PartnerLine, secret Secret) (*http.Client, error) {
	sum := sha256.Sum256([]byte(secret["authority"] + "\n" + secret["certificate"] + "\n" + secret["certificate_key"]))
	name := key(to) + " " + to.SignIn + " " + hex.EncodeToString(sum[:])
	l.mu.Lock()
	defer l.mu.Unlock()
	if c := l.clients[name]; c != nil {
		return c, nil
	}
	c := outside.Client(l.reachable, 0) // each message brings its own time
	secure, err := encryption(to, secret)
	if err != nil {
		return nil, err
	}
	c.Transport.(*http.Transport).TLSClientConfig = secure
	l.clients[name] = c
	return c, nil
}

func (l *Lines) forget(to inside.PartnerLine) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.tokens, key(to))
}

// token signs in with OAuth 2 and keeps the token until shortly before it ends.
func (l *Lines) token(ctx context.Context, client *http.Client, to inside.PartnerLine, secret Secret) (string, error) {
	l.mu.Lock()
	known := l.tokens[key(to)]
	l.mu.Unlock()
	if time.Now().Before(known.until) {
		return known.value, nil
	}
	if secret["client_id"] == "" || secret["client_secret"] == "" {
		return "", errAccess
	}
	form := url.Values{"grant_type": {"client_credentials"}}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(to.Address, "/")+to.TokenPath, strings.NewReader(form.Encode()))
	if err != nil {
		return "", errAddress
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetBasicAuth(url.QueryEscape(secret["client_id"]), url.QueryEscape(secret["client_secret"]))
	response, err := client.Do(r)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	var got struct {
		Token   string      `json:"access_token"`
		Seconds json.Number `json:"expires_in"`
	}
	if response.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(response.Body, maxAnswer)).Decode(&got) != nil || got.Token == "" {
		return "", errAccess
	}
	seconds, _ := got.Seconds.Int64()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.tokens[key(to)] = token{got.Token, time.Now().Add(time.Duration(seconds)*time.Second - time.Minute)}
	return got.Token, nil
}

// card sends a card message on its own encrypted connection. Two bytes in front
// say how long it is.
func (l *Lines) card(ctx context.Context, to inside.PartnerLine, secret Secret, m forms.Message) (answer []byte, sent bool, err error) {
	secure, err := encryption(to, secret)
	if err != nil {
		return nil, false, err
	}
	host, _, err := net.SplitHostPort(to.Address)
	if err != nil {
		return nil, false, errAddress
	}
	if len(m.Body) > 0xffff {
		return nil, false, errAddress
	}
	secure.ServerName = host
	d := tls.Dialer{NetDialer: outside.Dialer(l.reachable), Config: secure}
	c, err := d.DialContext(ctx, "tcp", to.Address)
	if err != nil {
		return nil, false, err
	}
	defer c.Close()
	if end, ok := ctx.Deadline(); ok {
		if err := c.SetDeadline(end); err != nil {
			return nil, false, err
		}
	}
	if _, err := c.Write(append([]byte{byte(len(m.Body) >> 8), byte(len(m.Body))}, m.Body...)); err != nil {
		return nil, true, err
	}
	var size [2]byte
	if _, err := io.ReadFull(c, size[:]); err != nil {
		return nil, true, err
	}
	answer = make([]byte, int(size[0])<<8|int(size[1]))
	_, err = io.ReadFull(c, answer)
	return answer, true, err
}
