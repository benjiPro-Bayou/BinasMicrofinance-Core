package app

import (
	"cmp"
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"binascore.local/backend/core/internal/payments"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/program"
)

// partnerProgram stands in for the partner program. It remembers each message
// by its number, as the real one does, and says what the test wants.
type partnerProgram struct {
	mu    sync.Mutex
	calls []inside.PartnerCall
	said  map[uuid.UUID]inside.PartnerResult
	next  func(c inside.PartnerCall) inside.PartnerResult
	lost  int // answers that never reach the core
	files map[string]string
}

// at are the real payments that a partner heard of.
func (p *partnerProgram) at(code, service string) (list []inside.PartnerCall) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.calls {
		if c.Line.Code == code && c.Service.Service == service && !c.Line.Test {
			list = append(list, c)
		}
	}
	return list
}

func (p *partnerProgram) answer(next func(inside.PartnerCall) inside.PartnerResult) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.next = next
}

// says gives the same answer to everything but the question for a name.
func says(result string) func(inside.PartnerCall) inside.PartnerResult {
	return func(c inside.PartnerCall) inside.PartnerResult {
		if c.Service.Service == "name_check" {
			return plays(c, inside.ResultPaid)
		}
		return plays(c, result)
	}
}

func plays(c inside.PartnerCall, result string) inside.PartnerResult {
	r := inside.PartnerResult{Result: result, Found: map[string]string{}}
	switch {
	case result == inside.ResultPaid:
		r.Code, r.Found["partner_reference"] = "00", "THEIRS-"+c.Reference
	case result == inside.ResultFailed:
		r.Code, r.Why = "14", "The account does not exist"
	case result == inside.ResultUnknown:
		r.Problem = "no_answer"
	}
	if c.Service.Service == "name_check" {
		r.Found["name"] = "Dawit Bekele"
	}
	return r
}

func withPartnerProgram(s tester) *partnerProgram {
	p := &partnerProgram{said: map[uuid.UUID]inside.PartnerResult{}, next: says(inside.ResultPaid)}
	keys := inside.CorePartner()
	door := inside.NewDoor(s.app.institutions, keys, quiet)
	inside.Handle(door, "POST /calls", func(_ context.Context, _ *program.Institution, _ *http.Request, c inside.PartnerCall) (inside.PartnerResult, error) {
		p.mu.Lock()
		defer p.mu.Unlock()
		r, known := p.said[c.ID]
		if !known {
			r = p.next(c)
			p.calls, p.said[c.ID] = append(p.calls, c), r
		}
		if p.lost > 0 && !c.Line.Test && c.MovesMoney {
			p.lost--
			return r, inside.Refusal{Status: 503, Code: "gone", Message: "the answer got lost"}
		}
		return r, nil
	})
	inside.Handle(door, "POST /previews", func(_ context.Context, _ *program.Institution, _ *http.Request, v inside.PartnerPreview) (inside.PartnerPreviewed, error) {
		if len(v.Service.Fields) == 0 {
			return inside.PartnerPreviewed{}, inside.Refusal{Status: 422, Code: "message_wrong", Message: "no fields"}
		}
		return inside.PartnerPreviewed{Head: v.Service.Method + " " + v.Service.Path, Body: v.Values["amount"]}, nil
	})
	inside.Handle(door, "POST /files", func(_ context.Context, _ *program.Institution, _ *http.Request, f inside.PartnerFetch) (inside.PartnerFile, error) {
		content, there := p.files[f.Line.Address+f.Path]
		if !there {
			return inside.PartnerFile{Problem: "not_there"}, nil
		}
		return inside.PartnerFile{Content: []byte(content)}, nil
	})
	inside.Handle(door, "GET /partners/{id}/messages", func(context.Context, *program.Institution, *http.Request, struct{}) (inside.PartnerMessages, error) {
		paid := inside.ResultPaid
		return inside.PartnerMessages{Items: []inside.PartnerMessage{{ID: uuid.Must(uuid.NewV7()), At: time.Now(), Service: "send", Reference: "700112345678", Result: &paid, Sent: "xxx"}}, More: true}, nil
	})
	inside.Handle(door, "GET /partners/{id}/health", func(context.Context, *program.Institution, *http.Request, struct{}) (inside.PartnerHealth, error) {
		return inside.PartnerHealth{Payments: 3, Paid: 2, Unknown: 1, Hours: map[int]int{0: 3}}, nil
	})
	server := httptest.NewServer(door)
	s.t.Cleanup(server.Close)
	s.app.payments.Partner = inside.NewOther(server.URL, keys)
	return p
}

// work does what the background work does, until nothing is due.
func (x *sending) work() {
	x.t.Helper()
	s := x.app.payments.NewSender(x.in(), func(err error) { x.t.Errorf("a payment did not go on: %v", err) })
	for {
		some, err := s.Look(ctx)
		if err != nil {
			x.t.Fatal(err)
		}
		if s.Wait(); !some {
			return
		}
	}
}

// due makes questions due that would be asked later.
func (x *sending) due() {
	x.t.Helper()
	x.sql(`UPDATE payments.payment SET next_at = now() WHERE next_at IS NOT NULL`)
	x.work()
}

func (x *sending) sql(text string, args ...any) {
	x.t.Helper()
	if _, err := x.in().Pool.Exec(ctx, text, args...); err != nil {
		x.t.Fatal(err)
	}
}

// sending is a counter whose clients can pay to another bank.
type sending struct {
	*served
	program *partnerProgram
	partner string
	bank    string
	status  object
	backs   bool // the partner also gives money back
}

const theirNumber = "10001234567890"

func withSending(t *testing.T) *sending {
	t.Helper()
	x := &sending{served: withServed(t), bank: newID()}
	x.program = withPartnerProgram(x.tester)
	x.status = with(service("status", "none", nil), object{"fields": []object{{"ours": "first_reference", "theirs": "payment.id"}}})
	x.partner = x.newPartner("FIRST", object{}, x.status)
	x.put("/banks/"+x.bank, object{"version": 0, "name": "Awash Bank", "short_name": "Awash", "kind": "bank", "code": "AWINETAA", "country": "ET", "number_least": 14, "number_most": 14, "number_signs": "digits", "check_digit": "none", "alias": false, "active": true}, "")
	x.choose(x.partner, "")
	return x
}

func (x *sending) choose(first, second string) {
	x.t.Helper()
	line := object{"service": "send", "to": "banks", "first": first}
	if second != "" {
		line["second"] = second
	}
	x.put("/partner-choices", object{"version": x.read("/partner-choices")["version"], "items": []object{line}}, "")
}

// played is a partner that we play ourselves, without secrets.
func (x *sending) played(more ...object) object {
	s := partOf(x.settingsOf(), "connection", object{"type": "simulator", "sign_in": "none", "signed": false})
	list := append([]object{}, s["services"].([]object)...)
	s = with(s, object{"services": append(list, more...)})
	s = partOf(s, "money", object{"warn_at": "400", "load_at": "200", "stop_at": "0"})
	return partOf(s, "limits", object{"stop_after": 3})
}

// newPartner is tested and takes real payments.
func (x *sending) newPartner(code string, money object, more ...object) string {
	x.t.Helper()
	id := newID()
	path := "/partners/" + id
	x.put(path, object{"version": 0, "code": code, "name": "Switch " + code, "type": "national_switch", "country": "ET", "contact_technical": "x", "contact_money": "x", "contract_from": "2026-01-01", "contract_until": "2030-01-01"}, "")
	x.does(path+"/settings", object{"number": 0, "note": "First", "settings": partOf(x.played(more...), "money", money)}, "")
	x.tested(path, nil)
	x.does(path+"/start", object{"version": 0}, "")
	return id
}

func (x *sending) tested(path string, settings object) {
	x.t.Helper()
	for _, kind := range []struct{ name, result string }{{"name_check", inside.ResultPaid}, {"accepted", inside.ResultPaid}, {"refused", inside.ResultFailed}, {"no_answer", inside.ResultUnknown}} {
		x.program.answer(says(kind.result))
		form := object{"kind": kind.name, "number": "1000111"}
		if settings != nil {
			form["settings"] = settings
		}
		if done := x.does(path+"/tests", form, ""); done["ok"] != true {
			x.t.Fatalf("the test %s: %v", kind.name, done)
		}
	}
	x.program.answer(says(inside.ResultPaid))
	form := object{"kind": "received", "number": "1"}
	if settings != nil {
		form["settings"] = settings
	} else if x.read(path)["settings"].(object)["connection"].(object)["type"] != "simulator" {
		x.does(path+"/tests", form, "partner_sends_it")
		return
	}
	for _, kind := range []string{"received", "returned"} {
		if form["kind"] = kind; kind == "returned" && !x.backs {
			continue
		}
		if done := x.does(path+"/tests", form, ""); done["ok"] != true {
			x.t.Fatalf("the test %s: %v", kind, done)
		}
	}
}

func (x *sending) loads(partner, amount, reference, expected string) object {
	x.t.Helper()
	return x.does("/partners/"+partner+"/loads", object{"amount": amount, "reference": reference}, expected)
}

// quote asks as the teller does.
func (x *sending) quote(amount, expected string) object {
	x.t.Helper()
	return x.abel.does("/partner-payments/quotes", object{"account_id": x.savings, "bank_id": x.bank, "number": "1000 1234 5678 90", "amount": amount}, expected)
}

func (x *sending) pay(amount string, more object, expected string) object {
	x.t.Helper()
	q := x.quote(amount, "")
	return x.abel.does("/partner-payments", with(object{"account_id": x.savings, "bank_id": x.bank, "number": theirNumber, "amount": amount, "total": q["cost"].(object)["total"], "check_id": q["check_id"], "seen": true}, more), expected)
}

// sends pays and lets the background work run.
func (x *sending) sends(amount string) string {
	x.t.Helper()
	id := x.pay(amount, nil, "")["id"].(string)
	x.work()
	return id
}

func (x *sending) state(id string) string {
	x.t.Helper()
	return words(x.read("/partner-payments/" + id)["state"])
}

func (x *sending) has() string {
	x.t.Helper()
	return words(x.read("/accounts/" + x.savings)["account"].(object)["balance"])
}

func (x *sending) pot(partner string) string {
	x.t.Helper()
	p := x.read("/partners/" + partner + "/money")["pots"].([]any)[0].(object)
	return words(p["balance"], p["reserved"], p["free"], p["level"])
}

func (x *sending) steps(id string) string {
	x.t.Helper()
	var list []string
	for _, s := range x.read("/partner-payments/" + id)["steps"].([]any) {
		list = append(list, words(s.(object)["what"]))
	}
	return strings.Join(list, " ")
}

// A partner starts only when everything is there and its tests passed, and
// stops at once (A19.4, A19.5, A19.11, A25.12).
func TestPartnerStartsAndStops(t *testing.T) {
	t.Parallel()
	x := &sending{served: withServed(t)}
	x.program = withPartnerProgram(x.tester)
	id := newID()
	path := "/partners/" + id
	x.put(path, object{"version": 0, "code": "PLAY", "name": "Played", "type": "other", "country": "ET", "contact_technical": "x", "contact_money": "x", "contract_from": "2026-01-01", "contract_until": "2030-01-01"}, "")
	good := x.played()
	accounts := good["money"].(object)["accounts"].([]object)
	x.does(path+"/settings", object{"number": 0, "note": "First", "settings": partOf(good, "money", object{"accounts": accounts[1:]})}, "")
	x.does(path+"/start", object{"version": 0}, "partner_not_ready")
	x.does(path+"/settings", object{"number": 1, "note": "All accounts", "settings": good}, "")
	x.does(path+"/start", object{"version": 0}, "partner_not_tested")
	x.does(path+"/stop", object{"reason": "x"}, "partner_off")

	x.program.answer(says(inside.ResultFailed))
	if r := x.does(path+"/tests", object{"kind": "accepted", "number": "1"}, ""); r["ok"] != false || r["what"] != "refused, code 14" {
		t.Errorf("a payment that should be accepted: %v", r)
	}
	x.does(path+"/start", object{"version": 0}, "partner_not_tested")
	x.tested(path, nil)
	for _, c := range x.program.calls {
		if !c.Line.Test || c.Line.Secret == "" || !strings.HasSuffix(c.Line.Secret, "/PLAY-test") {
			t.Errorf("a test went out as %+v", c.Line)
		}
	}
	preview := x.does(path+"/message", object{"service": "send", "settings": good}, "")
	x.expect("the message", words(preview["head"], preview["body"]), "POST /payments/{reference} 100.00")
	x.does(path+"/message", object{"service": "bill", "settings": good}, "service_missing")

	x.waits("POST", path+"/start", object{"version": 0})
	x.does(path+"/start", object{"version": 0}, "")
	p := x.read(path)["partner"].(object)
	x.expect("it works", words(p["state"], p["run"], len(p["services_stopped"].([]any))), "on 1 0")
	x.does(path+"/start", object{"version": 1}, "partner_on")

	// A partner in use takes new services only after new tests.
	list := good["services"].([]object)
	other := with(good, object{"services": []object{list[0], with(list[1], object{"path": "/new"}), list[2]}})
	x.does(path+"/settings", object{"number": 2, "note": "New path", "settings": other}, "partner_not_tested")
	x.tested(path, other)
	x.does(path+"/settings", object{"number": 2, "note": "New path", "settings": other}, "")
	x.does(path+"/settings", object{"number": 3, "note": "Other limit", "settings": partOf(other, "limits", object{"least": "2"})}, "")

	x.does(path+"/stop", object{"reason": "They do not answer"}, "")
	p = x.read(path)["partner"].(object)
	x.expect("it stopped", words(p["state"], p["run"], p["stop_reason"]), "stopped 2 They do not answer")
	x.does(path+"/start", object{"version": 1}, "changed_meanwhile")
	x.does(path+"/start", object{"version": 2, "starts_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}, "")
	x.expect("it starts later", words(x.read(path)["partner"].(object)["state"]), "waits_for_start")

	h := x.read(path + "/health")
	x.expect("today", words(h["away"], h["payments"], h["paid"], h["unknown"], h["hours"].([]any)[0].(object)["count"]), "false 3 2 1 3")
	m := x.read(path + "/messages?reference=700112345678&result=paid")
	if m["next"] == nil || len(m["items"].([]any)) != 1 {
		t.Errorf("messages: %v", m)
	}
}

// With real access the secret has to be in the Vault before the start.
func TestPartnerNeedsItsSecret(t *testing.T) {
	t.Parallel()
	x := &sending{served: &served{desks: &desks{books: books{tester: signedIn(t, "2026-12-24")}}}}
	x.program = withPartnerProgram(x.tester)
	id := newID()
	path := "/partners/" + id
	x.put(path, object{"version": 0, "code": "KEYS", "name": "With keys", "type": "other", "country": "ET", "contact_technical": "x", "contact_money": "x", "contract_from": "2026-01-01", "contract_until": "2030-01-01"}, "")
	x.does(path+"/settings", object{"number": 0, "note": "First", "settings": x.settingsOf()}, "")
	x.tested(path, nil)
	x.does(path+"/start", object{"version": 0}, "partner_no_secret")
	found := ""
	for _, v := range x.items("/secrets") {
		if v := v.(object); strings.HasPrefix(v["name"].(string), "partner-KEYS") {
			found += words(v["name"], v["fields"]) + "; "
		}
	}
	x.expect("the secrets", found, "partner-KEYS-test [client_id client_secret sign_key their_key their_sign_key]; partner-KEYS-live [client_id client_secret sign_key their_key their_sign_key]; ")
}

// Money goes to another bank: the client sees name and fee first, the books
// are right, and a payment that fails comes back (A19.2, A19.6, A19.9, A19.16).
func TestPaymentToAnotherBank(t *testing.T) {
	t.Parallel()
	x := withSending(t)
	x.quote("1000", "partner_money_low")
	x.loads(x.partner, "0", "T-1", "field_wrong")
	x.loads(x.partner, "5000", "T-1", "")
	x.loads(x.partner, "5000", "t-1", "load_twice")
	x.waits("POST", "/partners/"+x.partner+"/loads", object{"amount": "100", "reference": "T-2"})
	x.expect("loaded", x.pot(x.partner), "5000.00 0.00 5000.00 good")
	loaded, out := x.balance("10310"), "ETB 0.00"

	q := x.quote("1000", "")
	c := q["cost"].(object)
	x.expect("the quote", words(q["name"], q["partner"], c["fee"], c["tax"], c["total"], c["arrives"]), "Dawit Bekele Switch FIRST 5.00 0.45 1005.45 1000.00")
	form := object{"account_id": x.savings, "bank_id": x.bank, "number": theirNumber, "amount": "1000", "total": "1005.45", "check_id": q["check_id"], "seen": true}
	for expected, change := range map[string]object{"identity_missing": {"seen": false}, "cost_changed": {"total": "1005"}, "name_missing": {"number": "10001234567891"}, "number_form": {"number": "123"}, "not_found": {"account_id": newID()}} {
		x.abel.does("/partner-payments", with(form, change), expected)
	}
	x.quote("0.5", "partner_amount")
	x.quote("60000", "partner_amount")
	x.expect("nothing left the account", x.has(), "100000.00")

	id := x.abel.does("/partner-payments", form, "")["id"].(string)
	x.expect("on hold", words(x.state(id), x.has(), x.pot(x.partner)), "approved 98994.55 5000.00 1002.00 3998.00 good")
	x.work()
	x.expect("paid", words(x.state(id), x.has(), x.pot(x.partner), x.steps(id)), "paid 98994.55 3998.00 0.00 3998.00 good booked sent paid")
	got := x.program.at("FIRST", "send")
	if len(got) != 1 || words(got[0].Values["amount"], got[0].Values["to_number"], got[0].Values["to_bank"], got[0].Values["to_name"], got[0].MovesMoney) != "1000.00 "+theirNumber+" AWINETAA Dawit Bekele true" {
		t.Errorf("the partner got %+v", got)
	}
	full := x.read("/partner-payments/" + id)
	x.expect("the payment", words(full["number"], full["partner_reference"], full["name"]), "••7890 THEIRS-"+full["reference"].(string)+" Dawit Bekele")
	if loaded != "ETB 5000.00" || x.balance("10310") != "ETB 3998.00" || x.balance("22310") != out {
		t.Errorf("the books: %s with the partner, %s on the way", x.balance("10310"), x.balance("22310"))
	}

	// Refused by the other bank: all comes back, also the fee.
	x.program.answer(says(inside.ResultFailed))
	id = x.sends("1000")
	x.expect("back", words(x.state(id), x.has(), x.pot(x.partner), x.read("/partner-payments/" + id)["why"]), "failed 98994.55 3998.00 0.00 3998.00 good The account does not exist")
	x.does("/movements/"+x.read("/partner-payments/" + id)["id"].(string)+"/undoing", object{"reason": "x"}, "not_found")
	if x.balance("22310") != out {
		t.Errorf("on the way: %s", x.balance("22310"))
	}

	// What began with old settings ends with them.
	x.program.answer(says(inside.ResultPaid))
	id = x.pay("1000", nil, "")["id"].(string)
	x.does("/partners/"+x.partner+"/settings", object{"number": 1, "note": "Dearer", "settings": partOf(partOf(x.played(x.status), "fees", object{"payer": "receiver"}), "limits", object{"client_day": "2500", "most": "2000"})}, "")
	x.work()
	x.expect("with old settings", words(x.state(id), x.read("/partner-payments/" + id)["settings"]), "paid 1")
	c = x.quote("400", "")["cost"].(object)
	x.expect("the receiver pays", words(c["total"], c["arrives"]), "400.00 394.55")
	x.quote("501", "partner_client_day")
	x.does("/partners/"+x.partner+"/stop", object{"reason": "End"}, "")
	x.quote("100", "partner_off")
	if got := x.items("/partner-payments?state=paid&partner=" + x.partner); len(got) != 2 {
		t.Errorf("paid: %v", got)
	}
}

// No answer keeps the money on hold, nothing goes out twice, and the partner is
// asked again (A11.10, A19.12).
func TestPaymentWithoutAnswer(t *testing.T) {
	t.Parallel()
	x := withSending(t)
	x.loads(x.partner, "50000", "T-1", "")
	x.program.answer(says(inside.ResultUnknown))
	id := x.sends("1000")
	x.expect("on hold", words(x.state(id), x.has(), x.steps(id)), "unknown 98994.55 booked sent no_answer")
	x.due()
	x.expect("asked", words(x.state(id), x.steps(id)), "unknown booked sent no_answer asked")
	if x.read("/partner-payments/" + id)["ask_at"] == nil {
		t.Error("nobody asks again")
	}
	x.program.answer(says(inside.ResultPaid))
	x.due()
	x.expect("it was paid", words(x.state(id), x.has(), len(x.program.at("FIRST", "send")), len(x.program.at("FIRST", "status"))), "paid 98994.55 1 2")

	// The answer itself got lost: the same number asks again, and the partner
	// has one payment.
	x.program.lost = 1
	id = x.sends("1000")
	x.expect("lost", x.state(id), "sending")
	x.due()
	x.expect("found again", words(x.state(id), len(x.program.at("FIRST", "send"))), "paid 2")

	// The partner says that it did not pay.
	x.program.answer(func(c inside.PartnerCall) inside.PartnerResult {
		if c.Service.Service == "status" {
			return plays(c, inside.ResultFailed)
		}
		return says(inside.ResultUnknown)(c)
	})
	before := x.has()
	id = x.sends("1000")
	x.due()
	x.expect("back after the question", words(x.state(id), x.has() == before), "failed true")

	// Staff who called the partner decide.
	x.program.answer(says(inside.ResultUnknown))
	id = x.sends("1000")
	version := x.read("/partner-payments/" + id)["version"]
	x.does("/partner-payments/"+id+"/answer", object{"version": 1, "result": "failed", "reason": "Letter of 24 Dec"}, "changed_meanwhile")
	x.does("/partner-payments/"+id+"/answer", object{"version": version, "result": "failed", "reason": "Letter of 24 Dec"}, "")
	x.expect("decided", words(x.state(id), x.has() == before, x.steps(id)), "failed true booked sent no_answer decided")
	x.does("/partner-payments/"+id+"/answer", object{"version": version, "result": "paid", "reason": "x"}, "payment_not_open")

	// After three failures in a row the service stops, and somebody else opens it.
	x.sends("1000")
	p := x.read("/partners/" + x.partner)["partner"].(object)
	x.expect("stopped", words(p["services_stopped"], p["run"]), "[send] 2")
	x.quote("1000", "partner_off")
	open := object{"version": 2, "service": "send", "reason": "They repaired it"}
	x.waits("POST", "/partners/"+x.partner+"/services", open)
	x.does("/partners/"+x.partner+"/services", open, "")
	x.program.answer(says(inside.ResultPaid))
	x.expect("open again", x.state(x.sends("1000")), "paid")
}

// The second partner gets a payment only when the first surely did not, and a
// pot of money is never used twice (A19.7, A19.8, A19.10).
func TestSecondPartnerAndMoney(t *testing.T) {
	t.Parallel()
	x := withSending(t)
	second := x.newPartner("SECOND", object{"out": "net", "largest_open": "3000"})
	x.choose(x.partner, second)
	x.loads(x.partner, "1000", "T-1", "")
	x.program.answer(func(c inside.PartnerCall) inside.PartnerResult {
		if c.Line.Code == "FIRST" && c.Service.Service == "send" {
			return plays(c, inside.ResultNotSent)
		}
		return plays(c, inside.ResultPaid)
	})
	id := x.sends("500")
	x.expect("with the second", words(x.state(id), x.read("/partner-payments/" + id)["partner"].(object)["name"], x.steps(id)), "paid Switch SECOND booked sent not_sent other_partner sent paid")
	x.expect("the money", words(x.pot(x.partner), x.pot(second)), "1000.00 0.00 1000.00 good 502.00 0.00 502.00 good")

	// Neither gets it: all comes back.
	x.program.answer(func(c inside.PartnerCall) inside.PartnerResult {
		if c.Service.Service == "send" {
			return plays(c, inside.ResultNotSent)
		}
		return plays(c, inside.ResultPaid)
	})
	before := x.has()
	out := x.balance("22310")
	id = x.sends("500")
	x.expect("back", words(x.state(id), x.has() == before, x.balance("22310") == out), "failed true true")

	// No answer never goes to the second.
	x.program.answer(says(inside.ResultUnknown))
	id = x.sends("100")
	x.expect("on hold with the first", words(x.state(id), x.read("/partner-payments/" + id)["partner"].(object)["name"]), "unknown Switch FIRST")

	// Two at the same moment: 898.00 is free, and both want 700.00.
	x.choose(x.partner, "")
	x.program.answer(says(inside.ResultPaid))
	x.does("/partners/"+x.partner+"/services", object{"version": 2, "service": "send", "reason": "Three failures were tests"}, "")
	form := func() object {
		q := x.quote("700", "")
		return object{"account_id": x.savings, "bank_id": x.bank, "number": theirNumber, "amount": "700", "total": q["cost"].(object)["total"], "check_id": q["check_id"], "seen": true}
	}
	requests := []string{x.abel.waits("POST", "/partner-payments", form()), x.abel.waits("POST", "/partner-payments", form())}
	before = x.has()
	said := make([]string, len(requests))
	var wait sync.WaitGroup
	for n, request := range requests {
		who := x.abel.second.alone()
		who.cookies = maps.Clone(who.cookies)
		wait.Go(func() {
			_, a := who.answer(request, "approve", "")
			said[n] = words(a["state"], a["code"])
		})
	}
	wait.Wait()
	slices.Sort(said)
	x.expect("one of two", strings.Join(said, "; "), "<nil> partner_money_low; approved <nil>")
	x.work()
	x.expect("the money", words(x.pot(x.partner), before, x.has()), "298.00 102.00 196.00 load 99389.10 98683.65")
	if list, err := payments.Check(ctx, x.in().Pool); err != nil || len(list) > 0 {
		t.Errorf("the money on its way: %v %v", list, err)
	}
}

// partnerSamples gives the screens a partner that works, with money, and a bank
// behind it. The last digit of the number says what happens, as with the
// partner that we play ourselves: 7 is refused and 9 gives no answer.
func (s tester) partnerSamples() {
	x := &sending{served: &served{desks: &desks{books: books{tester: s}}}, bank: newID()}
	x.program = withPartnerProgram(s)
	status := with(service("status", "none", nil), object{"fields": []object{{"ours": "first_reference", "theirs": "payment.id"}}})
	reverse := service("reverse", "none", nil)
	x.backs, x.status = true, status
	x.partner = x.newPartner("SAMPLE", object{}, status, reverse)
	x.does("/partners/"+x.partner+"/settings", object{"number": 1, "note": "More tries", "settings": partOf(x.played(status, reverse), "limits", object{"stop_after": 100})}, "")
	x.put("/banks/"+x.bank, object{"version": 0, "name": "Sample Bank", "short_name": "Sample", "kind": "bank", "code": "SAMPETAA", "country": "ET", "number_least": 10, "number_most": 14, "number_signs": "digits", "check_digit": "none", "alias": false, "active": true}, "")
	// Each size of screen settles with its own, so that they do not meet.
	x.newPartner("NETA", object{}, status, reverse)
	x.newPartner("NETB", object{}, status, reverse)
	b := &billing{arriving: &arriving{sending: x}, owes: map[string]string{"amount": "1000", "name": "Almaz Tesfaye"}}
	b.newBiller("POWER", object{"amount": "part", "late": "charge", "late_charge": "20", "proof": "token"})
	b.newBiller("RIDES", object{"arrives": "order"})
	school := b.newBiller("SCHOOL", object{"number_name": "Student number", "number_least": 8, "number_most": 8})
	x.put("/menu-forms/"+newID(), object{"version": 0, "name": "School fee", "partner_id": school, "titles": object{"en": "School fee"}, "confirm": object{"en": "Pay {amount} for student {student}, {year}?"}, "active": true, "fields": []object{
		formField("student", "digits", "number", "Student number", object{"least": 8, "most": 8}),
		formField("year", "list", "extra", "School year", object{"theirs": "data.year", "choices": []object{{"value": "1", "labels": object{"en": "First year"}}, {"value": "2", "labels": object{"en": "Second year"}}}}),
	}}, "")
	x.choose(x.partner, "")
	x.loads(x.partner, "500000", "T-1", "")
	// A national list of aliases, where nobody has those that end with 5.
	listing := []object{status, reverse}
	for _, name := range []string{"alias_find", "alias_add", "alias_change", "alias_remove", "alias_move"} {
		listing = append(listing, service(name, "none", nil))
	}
	list := x.newPartner("LIST", object{}, listing...)
	s.aliasRule(object{"partner_id": list, "kinds": kindsOf(s.read("/alias-rule"), "name", object{"wide": true})})
	x.program.answer(func(c inside.PartnerCall) inside.PartnerResult {
		if strings.HasPrefix(string(c.Service.Service), "alias_") {
			if c.Service.Service != "alias_move" && strings.HasSuffix(c.Values["to_alias"], "5") {
				return plays(c, inside.ResultFailed)
			}
			r := plays(c, inside.ResultPaid)
			r.Found["number"], r.Found["bank"], r.Found["name"] = "100012345671", "SAMPETAA", "Dawit Bekele"
			return r
		}
		number := c.Values["to_number"] + c.Values["bill_number"]
		switch {
		case strings.HasSuffix(number, "5") && c.Service.Service == "name_check", strings.HasSuffix(number, "7") && c.Service.Service != "name_check":
			return plays(c, inside.ResultFailed)
		case strings.HasSuffix(number, "9") && c.Service.Service != "name_check", c.Service.Service == "status":
			return plays(c, inside.ResultUnknown)
		}
		r := plays(c, inside.ResultPaid)
		if c.Values["bill_number"] != "" {
			r.Found = map[string]string{"partner_reference": "BILL-" + number, "name": "Almaz Tesfaye", "amount": "640", "due_on": "2026-12-01", "text": "November 2026"}
		}
		if c.Service.Service == "bill" {
			r.Found["token"] = "1111 2222 3333 4444"
		}
		return r
	})
}

// bringsSample plays the sample partner for the browser tests: it brings money
// for an account.
func (s tester) bringsSample(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	keys, err := s.in().Keys(r.Context())
	if err == nil {
		_, err = s.app.payments.Arrive(r.Context(), s.in(), keys, cmp.Or(q.Get("partner"), "SAMPLE"), inside.PartnerArrival{Reference: q.Get("reference"), Number: q.Get("number"), Amount: q.Get("amount"), Currency: "ETB", FromName: "Dawit Bekele", FromNumber: "10001234567890", FromBank: "Sample Bank"})
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusTeapot)
	}
}
