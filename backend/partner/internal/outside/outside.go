// Package outside is the door through which partners ask us. It lets in only
// who stands at a known address, has the key and signed the message. What is
// asked, the core decides. The agreement for partners is
// contracts/partners/partner.yaml.
package outside

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"binascore.local/backend/partner/internal/traffic"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/program"
)

const (
	maxContent = 64 << 10
	// A signed message is taken only near its time, so a copy is soon worthless.
	// A payment that is copied earlier has a known reference and moves nothing.
	maxAge = 5 * time.Minute
	// A stop in the core also counts there, so this may be a little old.
	accessFor = 20 * time.Second
	secretFor = time.Minute
	mostShut  = 30
	// Money that comes back is taken from every partner that may ask at all.
	always = ""
)

// Door answers partners.
type Door struct {
	institutions *program.Institutions
	core         *inside.Other
	traffic      map[string]*traffic.Service
	log          *slog.Logger
	mux          *http.ServeMux
	now          func() time.Time

	mu      sync.Mutex
	access  map[string]known[inside.PartnerAccess]
	secrets map[string]known[map[string]string]
	asked   map[string]int // in the running minute
	minute  int64
}

type known[T any] struct {
	value T
	until time.Time
}

func New(all *program.Institutions, core *inside.Other, t map[string]*traffic.Service, log *slog.Logger) *Door {
	d := &Door{institutions: all, core: core, traffic: t, log: log, mux: http.NewServeMux(), now: time.Now, access: map[string]known[inside.PartnerAccess]{}, secrets: map[string]known[map[string]string]{}, asked: map[string]int{}}
	const base = "/partner/v1/{institution}/{partner}/{area}"
	d.mux.HandleFunc("POST "+base+"/names", with(d, "name_check", "name_check", func(c call, in inside.PartnerAsksName) (inside.PartnerHearsName, error) {
		in.Test = c.test
		c.asked = map[string]string{"to_number": in.Number, "currency": in.Currency}
		out, err := inside.Ask[inside.PartnerHearsName](c.ctx, d.core, c.in, "POST", c.place+"/names", in)
		return out, c.done(err, map[string]string{"name": out.Name})
	}))
	d.mux.HandleFunc("POST "+base+"/payments", with(d, "send", "receive", func(c call, in inside.PartnerArrival) (inside.PartnerArrived, error) {
		in.Test = c.test
		c.reference, c.amount, c.moves = in.Reference, in.Amount, true
		c.asked = map[string]string{"reference": in.Reference, "to_number": in.Number, "amount": in.Amount, "currency": in.Currency, "from_name": in.FromName, "from_number": in.FromNumber, "from_bank": in.FromBank, "note": in.Note}
		out, err := inside.Ask[inside.PartnerArrived](c.ctx, d.core, c.in, "POST", c.place+"/payments", in)
		return out, c.done(err, map[string]string{"reference": out.Reference})
	}))
	d.mux.HandleFunc("POST "+base+"/returns", with(d, always, "reverse", func(c call, in inside.PartnerReturn) (inside.PartnerArrived, error) {
		in.Test = c.test
		c.reference, c.amount, c.moves = in.Reference, in.Amount, true
		c.asked = map[string]string{"reference": in.Reference, "first_reference": in.FirstReference, "amount": in.Amount, "note": in.Reason}
		out, err := inside.Ask[inside.PartnerArrived](c.ctx, d.core, c.in, "POST", c.place+"/returns", in)
		return out, c.done(err, map[string]string{"reference": out.Reference})
	}))
	d.mux.HandleFunc("GET "+base+"/payments/{reference}", with(d, "status", "status", func(c call, _ struct{}) (inside.PartnerArrived, error) {
		c.reference = c.r.PathValue("reference")
		c.asked = map[string]string{"reference": c.reference}
		out, err := inside.Ask[inside.PartnerArrived](c.ctx, d.core, c.in, "GET", c.place+"/payment?reference="+url.QueryEscape(c.reference), nil)
		return out, c.done(err, map[string]string{"reference": out.Reference})
	}))
	// Who a client is goes to the company and not into our record.
	d.mux.HandleFunc("POST "+base+"/people", with(d, "order", "bill", func(c call, in inside.PartnerAsksPerson) (inside.PartnerHearsPerson, error) {
		in.Test = c.test
		c.asked = map[string]string{"question": "who opened the mini app"}
		out, err := inside.Ask[inside.PartnerHearsPerson](c.ctx, d.core, c.in, "POST", c.place+"/people", in)
		return out, c.done(err, map[string]string{"person": out.Person.String()})
	}))
	order := func(c call, out inside.PartnerOrderState, err error) (inside.PartnerOrderState, error) {
		return out, c.done(err, map[string]string{"state": out.State, "reference": out.Reference, "returned": out.Returned})
	}
	d.mux.HandleFunc("POST "+base+"/orders", with(d, "order", "bill", func(c call, in inside.PartnerOrder) (inside.PartnerOrderState, error) {
		in.Test = c.test
		c.reference, c.amount = in.Number, in.Amount
		c.asked = map[string]string{"bill_number": in.Number, "amount": in.Amount, "currency": in.Currency, "note": in.Text}
		out, err := inside.Ask[inside.PartnerOrderState](c.ctx, d.core, c.in, "POST", c.place+"/orders", in)
		return order(c, out, err)
	}))
	d.mux.HandleFunc("GET "+base+"/orders/{number}", with(d, "order", "bill", func(c call, _ struct{}) (inside.PartnerOrderState, error) {
		c.reference = c.r.PathValue("number")
		c.asked = map[string]string{"bill_number": c.reference}
		out, err := inside.Ask[inside.PartnerOrderState](c.ctx, d.core, c.in, "GET", c.place+"/order?number="+url.QueryEscape(c.reference)+"&test="+strconv.FormatBool(c.test), nil)
		return order(c, out, err)
	}))
	d.mux.HandleFunc("GET "+base+"/balance", with(d, "balance", "balance", func(c call, _ struct{}) (inside.PartnerBalance, error) {
		out, err := inside.Ask[inside.PartnerBalance](c.ctx, d.core, c.in, "GET", c.place+"/balance", nil)
		return out, c.done(err, map[string]string{"balance": out.Balance, "free": out.Free})
	}))
	return d
}

func (d *Door) ServeHTTP(w http.ResponseWriter, r *http.Request) { d.mux.ServeHTTP(w, r) }

// call is one question of a partner that was let in.
type call struct {
	d                          *Door
	ctx                        context.Context
	r                          *http.Request
	in                         *program.Institution
	access                     inside.PartnerAccess
	place                      string // in the core
	service, reference, amount string
	moves, test                bool
	asked                      map[string]string
	began                      time.Time
}

// done writes the question and its answer into the record.
func (c call) done(err error, answered map[string]string) error {
	result, code := inside.ResultPaid, ""
	var no inside.Refusal
	switch {
	case errors.As(err, &no):
		result, code, answered = inside.ResultFailed, no.Code, nil
	case err != nil:
		result, answered = inside.ResultUnknown, nil
	}
	if kept := c.d.traffic[c.in.Code].Came(c.ctx, c.access.ID, c.service, c.moves, c.test, c.reference, c.amount, c.asked, result, code, time.Since(c.began), answered); kept != nil {
		c.d.log.Error("a question of a partner is not in the record", "alert", "partner_not_kept", "institution", c.in.Code, "error", kept.Error())
	}
	return err
}

func refuse(status int, code, message string) error {
	return inside.Refusal{Status: status, Code: code, Message: message}
}

// closed says nothing about what was wrong, so that nobody can try his way in.
var closed = refuse(http.StatusUnauthorized, "closed", "the address, the key, the time or the signature does not fit")

func with[In, Out any](d *Door, may, service string, do func(c call, in In) (Out, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		answer := func(status int, content any) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(content)
		}
		out, err := func() (out Out, err error) {
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxContent))
			if err != nil {
				return out, refuse(http.StatusRequestEntityTooLarge, "too_large", "this message is too large")
			}
			ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
			defer cancel()
			c, err := d.enter(ctx, r, body, may)
			if err != nil {
				return out, err
			}
			var in In
			if r.Method != http.MethodGet {
				read := json.NewDecoder(bytes.NewReader(body))
				read.DisallowUnknownFields()
				if read.Decode(&in) != nil || read.More() {
					return out, refuse(http.StatusBadRequest, "not_readable", "the content does not fit the agreement")
				}
			}
			c.service = service
			return do(c, in)
		}()
		var no inside.Refusal
		switch {
		case errors.As(err, &no):
			answer(no.Status, no)
		case err != nil:
			d.log.Warn("a partner got no answer", "route", r.Pattern, "error", err.Error())
			answer(http.StatusServiceUnavailable, inside.Refusal{Code: "later", Message: "nothing is known about this now; ask for the payment with its reference, or send it again with the same one"})
		default:
			answer(http.StatusOK, out)
		}
	}
}

// enter lets a partner in, or says no without a reason.
func (d *Door) enter(ctx context.Context, r *http.Request, body []byte, may string) (c call, err error) {
	code, area := r.PathValue("partner"), r.PathValue("area")
	from := address(r)
	shut := func(why string) (call, error) {
		d.count("shut/" + from.String())
		d.log.Warn("the door for partners stays closed", "alert", "partner_refused", "partner", code, "from", from.String(), "why", why)
		return c, closed
	}
	// Who was refused this often in a minute is not looked at any more.
	if d.counted("shut/"+from.String()) >= mostShut {
		return c, closed
	}
	i, there := d.institutions.ByCode(r.PathValue("institution"))
	if !there || area != "live" && area != "test" || len(code) > 30 || strings.ContainsAny(code, "/?#%. ") {
		return shut("unknown")
	}
	c = call{d: d, ctx: ctx, r: r, in: i, place: "/asking/" + code, test: area == "test", began: time.Now()}
	if c.access, err = d.accessOf(ctx, i, code); err != nil {
		var no inside.Refusal
		if errors.As(err, &no) && no.Status == http.StatusNotFound {
			return shut("unknown")
		}
		return c, err
	}
	// Counted before the key is looked at, so that nobody can try many keys.
	if d.count(i.Code+"/"+code+"/"+from.String()) > max(c.access.PerMinute, 1) {
		return c, refuse(http.StatusTooManyRequests, "too_many", "too many requests in this minute")
	}
	if !slices.ContainsFunc(c.access.Addresses, func(text string) bool {
		p, err := netip.ParsePrefix(text)
		return err == nil && p.Contains(from)
	}) {
		return shut("address")
	}
	at, err := strconv.ParseInt(r.Header.Get("Binas-Time"), 10, 64)
	if age := d.now().Sub(time.Unix(at, 0)); err != nil || age > maxAge || age < -maxAge {
		return shut("time")
	}
	place := c.access.LiveSecret
	if c.test {
		place = c.access.TestSecret
	}
	given, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	signature, _ := hex.DecodeString(r.Header.Get("Binas-Signature"))
	fits := func(s map[string]string) bool {
		if len(s["their_key"]) < 32 || len(s["their_sign_key"]) < 32 {
			return false
		}
		a, b := sha256.Sum256([]byte(given)), sha256.Sum256([]byte(s["their_key"]))
		return subtle.ConstantTimeCompare(a[:], b[:]) == 1 && hmac.Equal(signature, Sign(s["their_sign_key"], r.Header.Get("Binas-Time"), r.Method, r.URL.EscapedPath(), body))
	}
	secret, fresh, err := d.secretOf(ctx, i, place, false)
	if err == nil && !fits(secret) && !fresh {
		secret, _, err = d.secretOf(ctx, i, place, true) // perhaps it was changed just now
	}
	if err != nil {
		return shut("no secret")
	}
	if !fits(secret) {
		return shut("key or signature")
	}
	if len(c.access.May) == 0 || may != always && !slices.Contains(c.access.May, may) || !c.test && !c.access.On && may != "status" {
		return c, refuse(http.StatusForbidden, "service_off", "this service is switched off")
	}
	return c, nil
}

// Sign makes the signature of a message: the time, the method, the address and
// the content, each on its own line.
func Sign(key, at, method, path string, body []byte) []byte {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(at + "\n" + method + "\n" + path + "\n"))
	m.Write(body)
	return m.Sum(nil)
}

// address is where the partner stands. Only the entry reaches this program, and
// it writes the address of who asks at the end.
func address(r *http.Request) netip.Addr {
	if list := r.Header.Values("X-Forwarded-For"); len(list) > 0 {
		all := strings.Split(list[len(list)-1], ",")
		a, _ := netip.ParseAddr(strings.TrimSpace(all[len(all)-1]))
		return a.Unmap()
	}
	a, _ := netip.ParseAddrPort(r.RemoteAddr)
	return a.Addr().Unmap()
}

// count adds one in the running minute and gives the sum.
func (d *Door) count(what string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.turn()
	d.asked[what]++
	return d.asked[what]
}

func (d *Door) counted(what string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.turn()
	return d.asked[what]
}

func (d *Door) turn() {
	if now := d.now().Unix() / 60; now != d.minute {
		d.minute, d.asked = now, map[string]int{}
	}
}

func (d *Door) accessOf(ctx context.Context, i *program.Institution, code string) (inside.PartnerAccess, error) {
	key := i.Code + "/" + code
	d.mu.Lock()
	k, there := d.access[key]
	d.mu.Unlock()
	if there && d.now().Before(k.until) {
		return k.value, nil
	}
	a, err := inside.Ask[inside.PartnerAccess](ctx, d.core, i, "GET", "/asking/"+code, nil)
	if err != nil {
		return a, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.access[key] = known[inside.PartnerAccess]{a, d.now().Add(accessFor)}
	return a, nil
}

// secretOf reads the keys of a partner. A wrong key makes it look again, but
// not more often than every two seconds.
func (d *Door) secretOf(ctx context.Context, i *program.Institution, place string, again bool) (values map[string]string, fresh bool, err error) {
	d.mu.Lock()
	k, there := d.secrets[place]
	d.mu.Unlock()
	if left := k.until.Sub(d.now()); there && left > 0 && (!again || left > secretFor-2*time.Second) {
		return k.value, false, nil
	}
	if values, err = i.Vault.Secret(ctx, place); err != nil {
		return nil, true, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.secrets[place] = known[map[string]string]{values, d.now().Add(secretFor)}
	return values, true, nil
}
