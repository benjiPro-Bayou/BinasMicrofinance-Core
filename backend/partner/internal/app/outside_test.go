package app

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"binascore.local/backend/partner/internal/outside"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/testvault"
)

// theirs is a partner that asks us.
type theirs struct {
	*scene
	id        uuid.UUID
	key, sign string
	from      string
	at        time.Time
	came      atomic.Int32 // payments that reached the core
}

func withTheirs(t *testing.T, access inside.PartnerAccess) *theirs {
	t.Helper()
	p := &theirs{scene: newScene(t), id: uuid.Must(uuid.NewV7()), key: strings.Repeat("k", 40), sign: strings.Repeat("s", 40), from: "203.0.113.7", at: time.Now()}
	access.ID, access.Addresses = p.id, []string{"203.0.113.0/28"}
	access.LiveSecret, access.TestSecret = "partner-"+p.in.Code+"/ETSW", "partner-"+p.in.Code+"/ETSW-test"
	testvault.Call(t, "POST", p.secret+"ETSW", map[string]any{"data": map[string]string{"their_key": p.key, "their_sign_key": p.sign}})
	door := inside.NewDoor(p.app.institutions, inside.CorePartner(), p.app.log)
	inside.Handle(door, "GET /asking/{partner}", func(_ context.Context, _ *program.Institution, r *http.Request, _ struct{}) (inside.PartnerAccess, error) {
		if r.PathValue("partner") != "ETSW" {
			return access, inside.Refusal{Status: 404, Code: "partner_unknown", Message: "no"}
		}
		return access, nil
	})
	inside.Handle(door, "POST /asking/{partner}/names", func(_ context.Context, _ *program.Institution, _ *http.Request, in inside.PartnerAsksName) (inside.PartnerHearsName, error) {
		return inside.PartnerHearsName{Name: "Bekele Worku", Currency: "ETB"}, nil
	})
	inside.Handle(door, "POST /asking/{partner}/payments", func(_ context.Context, _ *program.Institution, _ *http.Request, in inside.PartnerArrival) (inside.PartnerArrived, error) {
		p.came.Add(1)
		switch {
		case in.Test:
			return inside.PartnerArrived{Reference: "000000000000", Status: "paid"}, nil
		case in.Number == "1":
			return inside.PartnerArrived{}, inside.Refusal{Status: 422, Code: "account_unknown", Message: "no account"}
		}
		return inside.PartnerArrived{Reference: "700112345678", Status: "paid"}, nil
	})
	inside.Handle(door, "POST /asking/{partner}/returns", func(_ context.Context, _ *program.Institution, _ *http.Request, in inside.PartnerReturn) (inside.PartnerArrived, error) {
		return inside.PartnerArrived{Reference: in.FirstReference, Status: "paid"}, nil
	})
	inside.Handle(door, "GET /asking/{partner}/payment", func(_ context.Context, _ *program.Institution, r *http.Request, _ struct{}) (inside.PartnerArrived, error) {
		return inside.PartnerArrived{Reference: r.URL.Query().Get("reference"), Status: "paid"}, nil
	})
	inside.Handle(door, "POST /asking/{partner}/people", func(_ context.Context, _ *program.Institution, _ *http.Request, in inside.PartnerAsksPerson) (inside.PartnerHearsPerson, error) {
		return inside.PartnerHearsPerson{Person: p.id, Name: "Bekele Worku", Phone: in.Ticket}, nil
	})
	inside.Handle(door, "POST /asking/{partner}/orders", func(_ context.Context, _ *program.Institution, _ *http.Request, in inside.PartnerOrder) (inside.PartnerOrderState, error) {
		return inside.PartnerOrderState{Number: in.Number, State: "open", Returned: in.Amount}, nil
	})
	inside.Handle(door, "GET /asking/{partner}/order", func(_ context.Context, _ *program.Institution, r *http.Request, _ struct{}) (inside.PartnerOrderState, error) {
		return inside.PartnerOrderState{Number: r.URL.Query().Get("number"), State: "paid", Reference: r.URL.Query().Get("test"), Returned: "0.00"}, nil
	})
	h := http.Handler(door)
	p.asks.Store(&h)
	return p
}

// asks sends a signed message as a partner does.
func (p *theirs) send(method, path, body string, change func(*http.Request)) (int, map[string]string) {
	p.Helper()
	path = "/partner/v1/" + p.in.Code + path
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	at := strconv.FormatInt(p.at.Unix(), 10)
	r.Header.Set("X-Forwarded-For", p.from)
	r.Header.Set("Authorization", "Bearer "+p.key)
	r.Header.Set("Binas-Time", at)
	r.Header.Set("Binas-Signature", hex.EncodeToString(outside.Sign(p.sign, at, method, path, []byte(body))))
	if change != nil {
		change(r)
	}
	w := httptest.NewRecorder()
	p.app.Handler().ServeHTTP(w, r)
	var out map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

const payment = `{"reference":"T-1","number":"1000123456789","amount":"250.00","currency":"ETB","from_name":"Dawit Bekele"}`

var everything = inside.PartnerAccess{On: true, May: []string{"name_check", "send", "status", "balance"}, PerMinute: 100}

// A wrong address, key, signature or time reaches nothing (A19.15).
func TestTheDoorForPartners(t *testing.T) {
	t.Parallel()
	p := withTheirs(t, everything)
	code, out := p.send("POST", "/ETSW/live/payments", payment, nil)
	p.expect("a payment", strconv.Itoa(code)+" "+out["status"]+" "+out["reference"], "200 paid 700112345678")
	for what, change := range map[string]func(*http.Request){
		"another address":   func(r *http.Request) { r.Header.Set("X-Forwarded-For", "198.51.100.1") },
		"an invented first": func(r *http.Request) { r.Header.Set("X-Forwarded-For", "203.0.113.7, 198.51.100.1") },
		"another key":       func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+strings.Repeat("x", 40)) },
		"no key":            func(r *http.Request) { r.Header.Del("Authorization") },
		"no signature":      func(r *http.Request) { r.Header.Del("Binas-Signature") },
		"other content":     func(r *http.Request) { r.Body = http.NoBody },
		"another time":      func(r *http.Request) { r.Header.Set("Binas-Time", strconv.FormatInt(p.at.Unix()+1, 10)) },
		"another partner":   func(r *http.Request) { r.URL.Path = strings.Replace(r.URL.Path, "ETSW", "OTHER", 1) },
	} {
		if code, out := p.send("POST", "/ETSW/live/payments", payment, change); code != 401 || out["code"] != "closed" {
			t.Errorf("%s: %d %v", what, code, out)
		}
	}
	p.at = p.at.Add(-6 * time.Minute)
	code, _ = p.send("POST", "/ETSW/live/payments", payment, nil)
	p.expect("an old message", strconv.Itoa(code), "401")
	p.at = time.Now()
	// The keys for real payments open nothing in the test area.
	code, _ = p.send("POST", "/ETSW/test/payments", payment, nil)
	p.expect("the test area", strconv.Itoa(code), "401")
	p.expect("payments in the core", strconv.Itoa(int(p.came.Load())), "1")

	code, out = p.send("POST", "/ETSW/live/payments", `{"reference":"T-2","number":"1","amount":"1","currency":"ETB","from_name":"X","surprise":1}`, nil)
	p.expect("an unknown field", strconv.Itoa(code)+" "+out["code"], "400 not_readable")
	code, out = p.send("POST", "/ETSW/live/payments", `{"reference":"T-2","number":"1","amount":"1","currency":"ETB","from_name":"Dawit Bekele"}`, nil)
	p.expect("refused by the core", strconv.Itoa(code)+" "+out["code"], "422 account_unknown")
	code, out = p.send("POST", "/ETSW/live/names", `{"number":"1000123456789"}`, nil)
	p.expect("a name", strconv.Itoa(code)+" "+out["name"], "200 Bekele Worku")
	code, out = p.send("GET", "/ETSW/live/payments/T%201%2F2", "", nil)
	p.expect("a question", strconv.Itoa(code)+" "+out["reference"], "200 T 1/2")

	code, out = p.send("POST", "/ETSW/live/returns", `{"reference":"R-1","first_reference":"700112345678","amount":"10","reason":"closed"}`, nil)
	p.expect("a return", strconv.Itoa(code)+" "+out["reference"], "200 700112345678")

	// All of it is in the record, and people are hidden in it.
	m := p.messages(p.id, "")
	if len(m.Items) != 5 {
		t.Fatalf("messages: %+v", m.Items)
	}
	for _, x := range m.Items {
		if !x.Came || strings.Contains(x.Sent+x.Answered, "Bekele") || strings.Contains(x.Sent, "1000123456789") {
			t.Errorf("message: %+v", x)
		}
	}
	h, err := inside.Ask[inside.PartnerHealth](t.Context(), p.scene.core, p.in, "GET", "/partners/"+p.id.String()+"/health?since="+url.QueryEscape(time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)), nil)
	if err != nil || h.Payments != 0 {
		t.Errorf("what they ask does not count as our payments: %+v %v", h, err)
	}
}

// The server of a mini app asks who opened it and sends its orders. What it
// hears of a client is not in the record (A24.7).
func TestTheDoorForMiniApps(t *testing.T) {
	t.Parallel()
	const order = `{"number":"R-1","amount":"250.00","currency":"ETB","text":"Ride"}`
	p := withTheirs(t, everything)
	code, out := p.send("POST", "/ETSW/live/orders", order, nil)
	p.expect("without the right", strconv.Itoa(code)+" "+out["code"], "403 service_off")
	p = withTheirs(t, inside.PartnerAccess{On: true, May: []string{"order"}, PerMinute: 100})
	code, out = p.send("POST", "/ETSW/live/orders", order, nil)
	p.expect("an order", strconv.Itoa(code)+" "+out["number"]+" "+out["state"]+" "+out["returned"], "200 R-1 open 250.00")
	code, out = p.send("GET", "/ETSW/live/orders/R-1", "", nil)
	p.expect("what became of it", strconv.Itoa(code)+" "+out["number"]+" "+out["state"]+" "+out["reference"], "200 R-1 paid false")
	code, out = p.send("POST", "/ETSW/live/people", `{"ticket":"0911223344"}`, nil)
	p.expect("who it is", strconv.Itoa(code)+" "+out["person"]+" "+out["name"]+" "+out["phone"], "200 "+p.id.String()+" Bekele Worku 0911223344")
	m := p.messages(p.id, "")
	if len(m.Items) != 3 {
		t.Fatalf("messages: %+v", m.Items)
	}
	for _, x := range m.Items {
		if strings.Contains(x.Sent+x.Answered, "Bekele") || strings.Contains(x.Sent+x.Answered, "0911223344") {
			t.Errorf("message: %+v", x)
		}
	}
}

// A partner asks only for what it may, and not too often.
func TestWhatAPartnerMay(t *testing.T) {
	t.Parallel()
	p := withTheirs(t, inside.PartnerAccess{May: []string{"send", "status"}, PerMinute: 4})
	code, out := p.send("POST", "/ETSW/live/names", `{"number":"1"}`, nil)
	p.expect("not allowed", strconv.Itoa(code)+" "+out["code"], "403 service_off")
	code, out = p.send("POST", "/ETSW/live/payments", payment, nil)
	p.expect("switched off", strconv.Itoa(code)+" "+out["code"], "403 service_off")
	code, _ = p.send("GET", "/ETSW/live/payments/T-1", "", nil)
	p.expect("a question is always possible", strconv.Itoa(code), "200")
	p.send("GET", "/ETSW/live/payments/T-1", "", nil)
	code, out = p.send("GET", "/ETSW/live/payments/T-1", "", nil)
	if code != 429 && time.Now().Second() > 2 { // a new minute counts anew
		t.Errorf("too many: %d %v", code, out)
	}
}

// Who was refused often is not looked at any more, also with the right key.
func TestManyTries(t *testing.T) {
	t.Parallel()
	p := withTheirs(t, everything)
	for time.Now().Second() > 50 {
		time.Sleep(time.Second)
	}
	for range 30 {
		p.send("POST", "/NOBODY/live/payments", payment, nil)
	}
	code, _ := p.send("POST", "/ETSW/live/payments", payment, nil)
	p.expect("after many tries", strconv.Itoa(code), "401")
	p.from = "203.0.113.8"
	code, _ = p.send("POST", "/ETSW/live/payments", payment, nil)
	p.expect("from another address", strconv.Itoa(code), "200")
}
