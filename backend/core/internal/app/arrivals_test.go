package app

import (
	"errors"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"binascore.local/backend/core/internal/payments"
	"binascore.local/backend/platform/inside"
)

// arriving is the door through which the partner program asks.
type arriving struct {
	*sending
	door *inside.Other
}

func withArriving(x *sending) *arriving {
	server := httptest.NewServer(x.app.Inside())
	x.t.Cleanup(server.Close)
	return &arriving{sending: x, door: inside.NewOther(server.URL, inside.CorePartner())}
}

func code(err error) string {
	var no inside.Refusal
	if errors.As(err, &no) {
		return no.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func (x *arriving) number() string {
	return x.read("/accounts/" + x.savings)["account"].(object)["number"].(string)
}

func (x *arriving) brings(partner, reference, amount string, change func(*inside.PartnerArrival)) (inside.PartnerArrived, string) {
	in := inside.PartnerArrival{Reference: reference, Number: x.number(), Amount: amount, Currency: "ETB", FromName: "Dawit Bekele", FromNumber: "10001234567890", FromBank: "Awash Bank", Note: "Rent"}
	if change != nil {
		change(&in)
	}
	out, err := inside.Ask[inside.PartnerArrived](ctx, x.door, x.in(), "POST", "/asking/"+partner+"/payments", in)
	return out, code(err)
}

// Money of a partner is in the account once, whatever the partner sends again,
// and the books say who owes it (A19.3, A19.15).
func TestMoneyComesIn(t *testing.T) {
	t.Parallel()
	x := withArriving(withSending(t))
	before, clearing := x.has(), x.balance("10320")
	first, no := x.brings("FIRST", "P-1", "250.50", nil)
	x.expect("it came", words(no, first.Status, len(first.Reference)), "paid 12")
	after := x.has()
	x.expect("the account", words(before, after), "100000.00 100250.50")
	x.expect("the partner owes us", words(clearing, x.balance("10320")), "ETB 250.50")

	// The same again gives the same answer, also at the same moment.
	var wait sync.WaitGroup
	for range 4 {
		wait.Go(func() {
			if again, no := x.brings("FIRST", "P-1", "250.50", nil); no != "" || again != first {
				t.Errorf("again: %v %s", again, no)
			}
			if _, no := x.brings("FIRST", "P-2", "100", nil); no != "" {
				t.Errorf("four at once: %s", no)
			}
		})
	}
	wait.Wait()
	_, no = x.brings("FIRST", "P-1", "300", nil)
	x.expect("the same reference for another amount", no, "reference_used")
	x.expect("once each", x.has(), "100350.50")
	_, no = x.brings("FIRST", "P-4", "1", func(a *inside.PartnerArrival) { a.FromBank, a.FromNumber, a.Note = "", "", "" })
	x.expect("only what must be there", words(no, x.has()), "100351.50")

	for what, c := range map[string]struct {
		code   string
		amount string
		change func(*inside.PartnerArrival)
	}{
		"an unknown account":  {"account_unknown", "10", func(a *inside.PartnerArrival) { a.Number = "1000000000001" }},
		"too much":            {"over_limit", "50000.01", nil},
		"no amount":           {"amount_wrong", "1.234", nil},
		"less than nothing":   {"amount_wrong", "-5", nil},
		"no sender":           {"not_complete", "10", func(a *inside.PartnerArrival) { a.FromName = " " }},
		"no currency of ours": {"currency_wrong", "10", func(a *inside.PartnerArrival) { a.Currency = "XXX" }},
	} {
		if _, no := x.brings("FIRST", "N-"+what, c.amount, c.change); no != c.code {
			t.Errorf("%s: %q, want %q", what, no, c.code)
		}
	}
	_, no = x.brings("NOBODY", "P-9", "10", nil)
	x.expect("an unknown partner", no, "partner_unknown")
	x.expect("nothing of it was booked", x.has(), "100351.50")

	// What the staff sees, and what the client hears.
	list := x.items("/partner-arrivals?reference=P-1")
	a := list[0].(object)
	x.expect("the list", words(len(list), a["reference"] == first.Reference, a["amount"], a["from_name"], a["from_number"], a["partner"].(object)["name"], a["settled"]), "1 true 250.50 Dawit Bekele ••7890 Switch FIRST false")
	x.expect("of the account", words(len(x.items("/partner-arrivals?account="+x.savings))), "3")
	status, err := inside.Ask[inside.PartnerArrived](ctx, x.door, x.in(), "GET", "/asking/FIRST/payment?reference=P-1", nil)
	x.expect("the partner asks", words(code(err), status == first), "true")
	_, err = inside.Ask[inside.PartnerArrived](ctx, x.door, x.in(), "GET", "/asking/FIRST/payment?reference=P-7", nil)
	x.expect("an unknown reference", code(err), "payment_unknown")
	_, err = inside.Ask[inside.PartnerHearsName](ctx, x.door, x.in(), "POST", "/asking/FIRST/names", inside.PartnerAsksName{Number: x.number()})
	x.expect("it may not ask for names", code(err), "service_off")

	// A partner that stopped brings nothing, but still hears what came.
	x.does("/partners/"+x.partner+"/stop", object{"reason": "x"}, "")
	_, no = x.brings("FIRST", "P-3", "10", nil)
	x.expect("stopped", no, "service_off")
	_, err = inside.Ask[inside.PartnerArrived](ctx, x.door, x.in(), "GET", "/asking/FIRST/payment?reference=P-1", nil)
	x.expect("it still asks", code(err), "")
	if list, err := payments.Check(ctx, x.in().Pool); err != nil || len(list) > 0 {
		t.Errorf("the money on its way: %v %v", list, err)
	}
}

// A partner that only takes money brings none, and one that has a deposit with
// us brings no more than it has (A19.3).
func TestHowAPartnerPaysIn(t *testing.T) {
	t.Parallel()
	x := withArriving(withSending(t))
	path := "/partners/" + x.partner + "/settings"
	played := x.played(x.status)
	services := played["services"].([]object)
	debit := with(played, object{"services": []object{services[0], services[1], services[3]}})
	x.tested("/partners/"+x.partner, played)
	x.does("/partners/"+x.partner+"/tests", object{"kind": "received", "number": "1", "settings": debit}, "")
	for _, kind := range []struct{ name, result string }{{"name_check", "paid"}, {"accepted", "paid"}, {"refused", "failed"}, {"no_answer", "unknown"}} {
		x.program.answer(says(kind.result))
		x.does("/partners/"+x.partner+"/tests", object{"kind": kind.name, "number": "1", "settings": debit}, "")
	}
	x.does(path, object{"number": 1, "note": "Only out", "settings": debit}, "")
	_, no := x.brings("FIRST", "D-1", "10", nil)
	x.expect("only out", no, "service_off")

	// Another one may ask for names and for what it has.
	s := partOf(partOf(x.played(x.status), "access", object{"may": []string{"send", "status", "name_check", "balance"}}), "money", object{"in": "with_partner"})
	id := newID()
	x.put("/partners/"+id, object{"version": 0, "code": "THIRD", "name": "Third", "type": "other", "country": "ET", "contact_technical": "x", "contact_money": "x", "contract_from": "2026-01-01", "contract_until": "2030-01-01"}, "")
	x.does("/partners/"+id+"/settings", object{"number": 0, "note": "First", "settings": s}, "")
	_, no = x.brings("THIRD", "T-1", "10", nil)
	x.expect("not started", no, "service_off")
	before := x.has()
	test, no := x.brings("THIRD", "T-1", "10", func(a *inside.PartnerArrival) { a.Test = true })
	x.expect("the test area books nothing", words(no, test.Reference, x.has() == before), "000000000000 true")
	x.tested("/partners/"+id, nil)
	x.does("/partners/"+id+"/start", object{"version": 0}, "")
	_, no = x.brings("THIRD", "T-1", "500", nil)
	x.expect("into our money with the partner", words(no, strings.Fields(x.pot(id))[0], x.items("/partner-arrivals?partner=" + id)[0].(object)["settled"]), "500.00 true")
	who, err := inside.Ask[inside.PartnerHearsName](ctx, x.door, x.in(), "POST", "/asking/THIRD/names", inside.PartnerAsksName{Number: x.number()})
	if code(err) != "" || who.Name == "" || who.Currency != "ETB" {
		t.Errorf("the name: %+v %v", who, err)
	}
	_, err = inside.Ask[inside.PartnerBalance](ctx, x.door, x.in(), "GET", "/asking/THIRD/balance", nil)
	x.expect("it has no money with us", code(err), "service_off")
	a, err := inside.Ask[inside.PartnerAccess](ctx, x.door, x.in(), "GET", "/asking/THIRD", nil)
	x.expect("how it may ask", words(code(err), a.On, len(a.May), a.PerMinute, strings.HasSuffix(a.LiveSecret, "/THIRD-live")), "true 4 60 true")
}

func (x *arriving) returns(reference, first, amount string) string {
	_, err := inside.Ask[inside.PartnerArrived](ctx, x.door, x.in(), "POST", "/asking/FIRST/returns", inside.PartnerReturn{Reference: reference, FirstReference: first, Amount: amount, Reason: "The account was closed"})
	return code(err)
}

// A paid payment that comes back pays the client once, and never more than the
// payment was (A19.14). It works also when the partner may bring no other
// money (A19.3).
func TestAPartnerGivesMoneyBack(t *testing.T) {
	t.Parallel()
	x := withArriving(withSending(t))
	x.loads(x.partner, "5000", "T-1", "")
	id := x.sends("1000")
	first := x.read("/partner-payments/" + id)["reference"].(string)
	before := x.has()
	played := x.played(x.status)
	services := played["services"].([]object)
	debit := with(played, object{"services": []object{services[0], services[1], services[3]}})
	for _, kind := range []struct{ name, result string }{{"name_check", "paid"}, {"accepted", "paid"}, {"refused", "failed"}, {"no_answer", "unknown"}} {
		x.program.answer(says(kind.result))
		x.does("/partners/"+x.partner+"/tests", object{"kind": kind.name, "number": "1", "settings": debit}, "")
	}
	x.program.answer(says(inside.ResultPaid))
	x.does("/partners/"+x.partner+"/settings", object{"number": 1, "note": "Only out", "settings": debit}, "")
	_, no := x.brings("FIRST", "P-1", "10", nil)
	x.expect("no other money", no, "service_off")

	x.expect("more than it was", x.returns("R-1", first, "1000.01"), "return_too_much")
	x.expect("a part", x.returns("R-1", first, "400"), "")
	x.expect("again", x.returns("R-1", first, "400"), "")
	x.expect("the same reference, other amount", x.returns("R-1", first, "300"), "reference_used")
	x.expect("more than is left", x.returns("R-2", first, "600.01"), "return_too_much")
	x.expect("no payment", x.returns("R-3", "000000000000", "1"), "payment_unknown")
	x.expect("the client has it once", words(x.has() == before), "false")
	x.expect("the money there", x.pot(x.partner), "4398.00 0.00 4398.00 good")

	// The rest by hand, with a second person.
	path := "/partner-payments/" + id + "/returns"
	x.does(path, object{"amount": "600.01", "reference": "R-4", "reason": "Letter"}, "return_too_much")
	x.waits("POST", path, object{"amount": "600", "reference": "R-4", "reason": "Letter"})
	x.does(path, object{"amount": "600", "reference": "R-1", "reason": "Letter"}, "return_twice")
	x.does(path, object{"amount": "600", "reference": "R-4", "reason": "Letter"}, "")
	p := x.read("/partner-payments/" + id)
	x.expect("the payment", words(p["state"], p["returned"], len(p["given_back"].([]any))), "paid 1000.00 2")
	x.expect("nothing is left", x.returns("R-5", first, "0.01"), "return_too_much")
	x.expect("the client", words(before, x.has()), "98994.55 99994.55")
	if list, err := payments.Check(ctx, x.in().Pool); err != nil || len(list) > 0 {
		t.Errorf("the money on its way: %v %v", list, err)
	}
}

// Money that came in goes back through the partner, also when nothing else can
// be sent there (A19.3), and waits without an answer like every payment.
func TestMoneyGoesBackToItsSender(t *testing.T) {
	t.Parallel()
	x := withArriving(withSending(t))
	reverse := service("reverse", "none", nil)
	played := x.played(reverse)
	services := played["services"].([]object)
	credit := with(played, object{"services": []object{services[0], services[2], services[3]}})
	x.does("/partners/"+x.partner+"/settings", object{"number": 1, "note": "Only in", "settings": credit}, "partner_not_tested")
	for _, kind := range []string{"name_check", "received", "returned"} {
		if done := x.does("/partners/"+x.partner+"/tests", object{"kind": kind, "number": "1", "settings": credit}, ""); done["ok"] != true {
			t.Fatalf("the test %s: %v", kind, done)
		}
	}
	x.does("/partners/"+x.partner+"/settings", object{"number": 1, "note": "Only in", "settings": credit}, "")
	x.quote("100", "partner_service_off")
	if _, no := x.brings("FIRST", "P-1", "1000", nil); no != "" {
		t.Fatal(no)
	}
	id := x.items("/partner-arrivals")[0].(object)["id"].(string)
	path := "/partner-arrivals/" + id
	has, clearing := x.has(), x.balance("10320")
	x.does(path+"/returns", object{"amount": "1000.01", "reason": "Wrong account"}, "return_too_much")

	x.program.answer(says(inside.ResultFailed))
	x.does(path+"/returns", object{"amount": "300", "reason": "Wrong account"}, "")
	x.work()
	a := x.read(path)
	x.expect("refused, so all is as before", words(a["returned"], a["sent_back"].([]any)[0].(object)["state"], x.has() == has, x.balance("10320") == clearing), "0.00 failed true true")

	x.program.answer(says(inside.ResultUnknown))
	back := x.does(path+"/returns", object{"amount": "300", "reason": "Wrong account"}, "")["id"].(string)
	x.work()
	x.does(path+"/returns", object{"amount": "701", "reason": "Wrong account"}, "return_too_much")
	x.expect("on hold", words(x.state(back), x.read(path)["returned"]), "unknown 300.00")
	x.does("/partner-payments/"+back+"/answer", object{"version": x.read("/partner-payments/" + back)["version"], "result": "paid", "reason": "On the phone"}, "")
	x.expect("it went back", words(x.state(back), x.has(), x.balance("10320")), "paid 100700.00 ETB 700.00")
	sent := x.program.at("FIRST", "reverse")
	v := sent[len(sent)-1].Values
	x.expect("what the partner read", words(v["first_reference"], v["amount"], v["to_number"], v["to_name"], v["note"]), "P-1 300.00 10001234567890 Dawit Bekele Wrong account")
	x.does("/partner-payments/"+back+"/returns", object{"amount": "1", "reference": "R-1", "reason": "x"}, "payment_not_paid")
	if list, err := payments.Check(ctx, x.in().Pool); err != nil || len(list) > 0 {
		t.Errorf("the money on its way: %v %v", list, err)
	}
}

// Each dispute has a last day and somebody who looks after it (A19.14).
func TestDisputes(t *testing.T) {
	t.Parallel()
	x := withArriving(withSending(t))
	x.loads(x.partner, "5000", "T-1", "")
	payment := x.sends("1000")
	owner := x.employee("Keeper", x.bole)
	id := newID()
	form := object{"version": 0, "payment": payment, "raised_by": "us", "reason": "wrong_account", "amount": "1000", "about": "The client wrote a wrong number", "last_date": "2027-01-10", "owner_id": owner}
	path := "/partner-disputes/" + id
	x.put(path, with(form, object{"last_date": nil}), "field_wrong")
	x.put(path, with(form, object{"last_date": "2020-01-01"}), "due_past")
	x.put(path, with(form, object{"amount": "1000.01"}), "return_too_much")
	x.put(path, form, "")
	x.put("/partner-disputes/"+newID(), form, "dispute_there")
	x.put(path, object{"version": 1, "last_date": "2027-01-20", "owner_id": owner, "partner_reference": "CASE-7"}, "")
	d := x.items("/partner-disputes?closed=false&about=" + payment)[0].(object)
	x.expect("the dispute", words(d["version"], d["last_date"], d["partner_reference"], d["amount"], d["late"], d["owner"].(object)["name"]), "2 2027-01-20 CASE-7 1000.00 false Keeper Test")
	x.sql(`UPDATE payments.dispute SET last_date = opened_on`)
	x.copy.db.Exec(t, `UPDATE organisation.business_date SET date = date + 1`)
	x.expect("late", words(x.items("/partner-disputes?closed=false")[0].(object)["late"]), "true")
	x.does(path+"/close", object{"version": 2, "outcome": "refused", "note": "The receiver used the money"}, "")
	x.does(path+"/close", object{"version": 3, "outcome": "refused", "note": "Again"}, "dispute_ended")
	x.expect("none is open", words(len(x.items("/partner-disputes?closed=false")), len(x.items("/partner-disputes?closed=true"))), "0 1")
}
