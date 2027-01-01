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
