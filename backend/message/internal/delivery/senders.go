package delivery

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/outside"
)

// letter is one finished text for one person.
type letter struct {
	id          uuid.UUID // the same for every try, so a company can recognise a repeat
	to          string
	title, body string
}

// sender is one way out. A company with its own form of requests gets its own
// sender here; nothing else changes.
type sender interface {
	// send hands the message over and gives the number the company uses for it.
	send(ctx context.Context, l letter) (reference string, err error)
	// arrived asks the company what became of it.
	arrived(ctx context.Context, reference string) (state, error)
}

type state string

const (
	waiting   state = "waiting"
	sent      state = "sent"
	delivered state = "delivered"
	failed    state = "failed"
)

// refused: another try gives the same answer. Any other error may pass.
type refused struct{ problem string }

func (r refused) Error() string { return r.problem }

// Short reasons for the delivery report. The words of a company are not
// repeated there, because they can hold a phone number.
const (
	refusedByCompany = "refused_by_company"
	noAnswer         = "no_answer"
	notSetUp         = "not_set_up"
	noAccess         = "no_access"
	noAddress        = "no_address"
	noText           = "no_text"
	testIsOff        = "test_sender_off"
	interrupted      = "interrupted"
	notArrived       = "not_arrived"
	stoppedByUs      = "stopped"
)

// busy: the company answered that it did not take the message now.
type busy struct{ status int }

func (b busy) Error() string { return fmt.Sprintf("status %d", b.status) }

// before is trouble on our side, before anything went out.
type before struct{ error }

func (b before) Unwrap() error { return b.error }

// notTaken says whether it is sure that the company does not have the message:
// nobody was there, or it said so. After a silence nobody knows.
func notTaken(err error) bool {
	var b busy
	var own before
	var call *net.OpError
	return errors.As(err, &b) || errors.As(err, &own) || errors.As(err, &call) && call.Op == "dial"
}

func problemOf(err error) string {
	var r refused
	if errors.As(err, &r) {
		return r.problem
	}
	return noAnswer
}

// sender finds the way out for a connection of the settings.
func (s *Service) sender(ctx context.Context, name string) (sender, inside.Connection, error) {
	var c inside.Connection
	for _, known := range s.now().Connections {
		if known.Name == name {
			c = known
		}
	}
	if c.Sender == "test" {
		if !s.cfg.TestSender {
			return nil, c, refused{testIsOff}
		}
		return testSender{}, c, nil
	}
	if c.Sender != "gateway" && c.Sender != "smtp" {
		return nil, c, refused{notSetUp}
	}
	access, err := s.in.Vault.Secret(ctx, inside.SecretPlace(c.Secret, s.in.Code, name))
	if err != nil {
		return nil, c, refused{noAccess}
	}
	if c.Sender == "smtp" {
		return mailServer{c, access["username"], access["password"], outside.Dialer(s.cfg.Reachable)}, c, nil
	}
	if !strings.HasPrefix(c.Address, "https://") && s.cfg.Environment == "live" {
		return nil, c, refused{notSetUp}
	}
	return gateway{c, access["key"], s.http}, c, nil
}

// testSender sends nothing. Two endings of a number make it fail, so the
// second way can be tried by hand.
type testSender struct{}

func (testSender) send(_ context.Context, l letter) (string, error) {
	if strings.HasSuffix(l.to, "0000") {
		return "", refused{refusedByCompany}
	}
	if strings.HasSuffix(l.to, "0001") {
		return "never", nil
	}
	return "arrived", nil
}

func (testSender) arrived(_ context.Context, reference string) (state, error) {
	if reference == "arrived" {
		return delivered, nil
	}
	return sent, nil
}

// gateway is an SMS company with a small web interface:
//
//	POST <address>              {"id","to","from","text"}  gives {"reference"}
//	GET  <address>/<reference>  gives {"state": "sent", "delivered" or "failed"}
//
// The key goes in the header Authorization. We ask for the result, so no
// address of ours has to be open to the company.
type gateway struct {
	inside.Connection
	key  string
	http *http.Client
}

func (g gateway) send(ctx context.Context, l letter) (string, error) {
	var a struct {
		Reference string `json:"reference"`
	}
	err := g.ask(ctx, "POST", g.Address, map[string]string{"id": l.id.String(), "to": l.to, "from": g.FromName, "text": l.body}, &a)
	return a.Reference, err
}

func (g gateway) arrived(ctx context.Context, reference string) (state, error) {
	var a struct {
		State state `json:"state"`
	}
	if err := g.ask(ctx, "GET", strings.TrimSuffix(g.Address, "/")+"/"+url.PathEscape(reference), nil, &a); err != nil {
		return "", err
	}
	if a.State != delivered && a.State != failed {
		return sent, nil // whatever else a company says, it is no proof
	}
	return a.State, nil
}

func (g gateway) ask(ctx context.Context, method, address string, in, out any) error {
	var content io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		content = bytes.NewReader(b)
	}
	r, err := http.NewRequestWithContext(ctx, method, address, content)
	if err != nil {
		return refused{notSetUp}
	}
	r.Header.Set("Authorization", "Bearer "+g.key)
	r.Header.Set("Content-Type", "application/json")
	w, err := g.http.Do(r)
	if err != nil {
		return err
	}
	defer w.Body.Close()
	switch {
	case w.StatusCode == http.StatusUnauthorized || w.StatusCode == http.StatusForbidden:
		return refused{noAccess}
	case w.StatusCode == http.StatusTooManyRequests || w.StatusCode == http.StatusServiceUnavailable:
		return busy{w.StatusCode}
	case w.StatusCode >= 500:
		return fmt.Errorf("status %d", w.StatusCode)
	case w.StatusCode >= 300:
		return refused{refusedByCompany}
	}
	return json.NewDecoder(io.LimitReader(w.Body, 64<<10)).Decode(out)
}

// mailServer sends email. A mail server says that it took a message, never
// that somebody got it.
type mailServer struct {
	inside.Connection
	user, password string
	dialer         *net.Dialer
}

func (m mailServer) arrived(context.Context, string) (state, error) { return sent, nil }

func (m mailServer) send(ctx context.Context, l letter) (string, error) {
	to, err := mail.ParseAddress(l.to)
	if err != nil {
		return "", refused{noAddress}
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	settings := &tls.Config{ServerName: m.Address, MinVersion: tls.VersionTLS12}
	conn, err := m.dialer.DialContext(ctx, "tcp", net.JoinHostPort(m.Address, strconv.Itoa(m.Port)))
	if err != nil {
		return "", err
	}
	defer conn.Close()
	end, _ := ctx.Deadline()
	_ = conn.SetDeadline(end)
	if m.Encryption == "tls" {
		conn = tls.Client(conn, settings)
	}
	c, err := smtp.NewClient(conn, m.Address)
	if err != nil {
		return "", err
	}
	defer c.Close()
	if m.Encryption == "starttls" {
		if err := c.StartTLS(settings); err != nil {
			return "", err
		}
	}
	if m.user != "" {
		// The package refuses to send a password without encryption, except to
		// this machine itself.
		if err := c.Auth(smtp.PlainAuth("", m.user, m.password, m.Address)); err != nil {
			return "", refused{noAccess}
		}
	}
	if err := c.Mail(m.FromAddress); err != nil {
		return "", smtpProblem(err)
	}
	if err := c.Rcpt(to.Address); err != nil {
		return "", smtpProblem(err)
	}
	w, err := c.Data()
	if err != nil {
		return "", smtpProblem(err)
	}
	if _, err := w.Write(m.content(l, to.Address)); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", smtpProblem(err)
	}
	_ = c.Quit()
	return l.id.String(), nil
}

// smtpProblem: a code from 500 on is final, one from 400 on is not.
func smtpProblem(err error) error {
	if len(err.Error()) > 0 && err.Error()[0] == '5' {
		return refused{refusedByCompany}
	}
	if len(err.Error()) > 0 && err.Error()[0] == '4' {
		return busy{}
	}
	return err
}

func (m mailServer) content(l letter, to string) []byte {
	_, domain, _ := strings.Cut(m.FromAddress, "@")
	var b bytes.Buffer
	for _, h := range [][2]string{
		{"From", (&mail.Address{Name: m.FromName, Address: m.FromAddress}).String()},
		{"To", (&mail.Address{Address: to}).String()},
		{"Subject", mime.QEncoding.Encode("utf-8", l.title)},
		{"Date", time.Now().UTC().Format(time.RFC1123Z)},
		{"Message-ID", "<" + l.id.String() + "@" + domain + ">"},
		{"Auto-Submitted", "auto-generated"},
		{"MIME-Version", "1.0"},
		{"Content-Type", "text/plain; charset=utf-8"},
		{"Content-Transfer-Encoding", "base64"},
	} {
		// A line break in a value would start a header of its own.
		b.WriteString(h[0] + ": " + strings.NewReplacer("\r", "", "\n", "").Replace(h[1]) + "\r\n")
	}
	b.WriteString("\r\n")
	text := base64.StdEncoding.EncodeToString([]byte(l.body))
	for len(text) > 76 {
		b.WriteString(text[:76] + "\r\n")
		text = text[76:]
	}
	b.WriteString(text + "\r\n")
	return b.Bytes()
}
