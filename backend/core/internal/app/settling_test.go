package app

import (
	"strings"
	"testing"

	"binascore.local/backend/core/internal/payments"
	"binascore.local/backend/platform/inside"
)

// withNet has a partner with which money in both directions is settled later.
func withNet(t *testing.T) *arriving {
	t.Helper()
	x := withArriving(withSending(t))
	x.backs = true
	s := partOf(x.played(x.status, service("reverse", "none", nil)), "money", object{"out": "net"})
	x.tested("/partners/"+x.partner, s)
	x.does("/partners/"+x.partner+"/settings", object{"number": 1, "note": "Net", "settings": s}, "")
	x.program.answer(says(inside.ResultPaid))
	return x
}

// Everything that is open is settled with one transfer, and the clearing
// accounts are empty after it (A19.6, A19.20, A19.21 for payments).
func TestSettlement(t *testing.T) {
	t.Parallel()
	x := withNet(t)
	path := "/partners/" + x.partner
	settle := func(u, more object, expected string) {
		t.Helper()
		x.does(path+"/settlements", with(object{"until": u["until"], "net": u["net"], "moved": u["net"], "we_pay": u["we_pay"], "reference": "FT-1"}, more), expected)
	}
	open := func() object { t.Helper(); return x.read(path + "/unsettled") }
	lines := func(u object) string {
		var all []string
		for _, l := range u["lines"].([]any) {
			l := l.(object)
			all = append(all, words(l["what"], l["pieces"], l["amount"]))
		}
		return strings.Join(append(all, words(u["net"], u["we_pay"])), ", ")
	}
	settle(open(), nil, "nothing_open")

	first, second := x.sends("1000"), x.sends("2000")
	reference := x.read("/partner-payments/" + first)["reference"].(string)
	x.expect("a part comes back", x.returns("R-1", reference, "400"), "")
	if _, no := x.brings("FIRST", "P-1", "300", nil); no != "" {
		t.Fatal(no)
	}
	came := x.items("/partner-arrivals")[0].(object)["id"].(string)
	x.does("/partner-arrivals/"+came+"/returns", object{"amount": "100", "reason": "Wrong account"}, "")
	x.work()
	// One without an answer stays out of it.
	x.program.answer(says(inside.ResultUnknown))
	silent := x.sends("500")
	u := open()
	x.expect("what is open", lines(u), "paid 2 3006.00, given_back 1 400.00, came 1 300.00, sent_back 1 100.00, 2406.00 true")
	x.expect("the money between us", x.pot(x.partner), "2406.00 502.00 2908.00 good")

	settle(u, object{"net": "2405"}, "settlement_changed")
	settle(u, object{"we_pay": false}, "settlement_changed")
	settle(u, object{"until": "2030-01-01T00:00:00Z"}, "field_wrong")
	settle(u, object{"moved": "-5"}, "field_wrong")
	x.waits("POST", path+"/settlements", object{"until": u["until"], "net": u["net"], "moved": "2400", "we_pay": true, "reference": "FT-1"})
	settle(u, object{"moved": "2400", "note": "The bank took six"}, "")
	x.expect("nothing is open but the one on its way", words(lines(open()), x.pot(x.partner)), "0.00 false 0.00 502.00 502.00 good")
	x.expect("the books", words(x.balance("22310"), x.balance("10320"), x.balance("19900")), "ETB 502.00 ETB 0.00 ETB -6.00")
	made := x.items("/partner-settlements?partner=" + x.partner)[0].(object)
	x.expect("the settlement", words(made["pieces"], made["paid"], made["given_back"], made["came"], made["sent_back"], made["net"], made["we_pay"], made["moved"], made["differs"], made["reference"]), "5 3006.00 400.00 300.00 100.00 2406.00 true 2400.00 6.00 FT-1")
	id := made["id"].(string)
	x.expect("its payments", words(len(x.items("/partner-payments?settlement="+id)), len(x.items("/partner-arrivals?settlement="+id)), x.read("/partner-settlements/" + id)["entry"] == made["entry"]), "3 1 true")
	settle(u, nil, "nothing_open")

	// What comes back after the settlement is taken off the next one.
	x.does("/partner-payments/"+silent+"/answer", object{"version": x.read("/partner-payments/" + silent)["version"], "result": "paid", "reason": "On the phone"}, "")
	x.expect("late return", x.returns("R-2", x.read("/partner-payments/" + second)["reference"].(string), "2000"), "")
	u = open()
	x.expect("the partner pays", lines(u), "paid 1 502.00, given_back 1 2000.00, 1498.00 false")
	settle(u, nil, "settlement_twice")
	settle(u, object{"reference": "FT-2"}, "")
	x.expect("the books are empty", words(x.balance("22310"), x.balance("10320"), x.pot(x.partner)), "ETB 0.00 ETB 0.00 0.00 0.00 0.00 good")
	if list, err := payments.Check(ctx, x.in().Pool); err != nil || len(list) > 0 {
		t.Errorf("the money on its way: %v %v", list, err)
	}
}

// A report with one missing, one extra and one different amount shows exactly
// these three lines (A19.13).
func TestReportOfAPartner(t *testing.T) {
	t.Parallel()
	x := withNet(t)
	path := "/partners/" + x.partner + "/differences"
	ref := func(id string) string { return x.read("/partner-payments/" + id)["reference"].(string) }
	good, missing, different := x.sends("1000"), x.sends("700"), x.sends("800")
	if _, no := x.brings("FIRST", "P-1", "300", nil); no != "" {
		t.Fatal(no)
	}
	x.expect("a part comes back", x.returns("R-1", ref(good), "100"), "")
	x.expect("no report, no differences", words(x.read(path)["count"]), "0")

	load := func(name, records, in, out string, lines ...string) {
		t.Helper()
		f := x.uploads("partner_report", name, "Partner,Reference,Date,Money in,Money out,Description\n"+strings.Join(lines, "\n")+"\n", "")
		x.does("/imports/"+idOf(f)+"/load", old("Records", records, "Money in", in, "Money out", out), "")
		x.untilState(idOf(f), "done")
	}
	wrong := x.uploads("partner_report", "wrong.csv", "Partner,Reference,Date,Money in,Money out\nNOBODY,1,2026-12-24,5,\nFIRST,2,2026-12-24,5,5\nFIRST,3,2030-12-25,5,\nFIRST,4,2026-12-24,5.001,\n", "")
	x.expect("wrong lines", words(wrong["file"].(object)["wrong"]), "4")
	load("day.csv", "5", "400", "1839",
		"FIRST,"+ref(good)+",2026-12-24,,1000,", "FIRST,"+ref(different)+",2026-12-24,,790,", "FIRST,P-1,2026-12-24,300,,", "FIRST,R-1,2026-12-24,100,,", "FIRST,UNKNOWN-9,2026-12-24,,49,Not yours?")
	d := x.read(path)
	var found []string
	ids := map[string]string{}
	for _, l := range d["items"].([]any) {
		l := l.(object)
		found = append(found, words(l["what"], l["reference"], l["ours"], l["theirs"]))
		ids[words(l["what"])] = l["id"].(string)
	}
	x.expect("exactly three", words(d["count"], len(found), d["lines"], d["first"], d["last"]), "3 3 5 2026-12-24 2026-12-24")
	for _, want := range []string{words("missing", "THEIRS-"+ref(missing), "700.00"), words("different", ref(different), "800.00", "790.00"), words("extra", "UNKNOWN-9", "<nil>", "49.00")} {
		if !strings.Contains(strings.Join(found, ", "), want) {
			t.Errorf("not there: %s in %v", want, found)
		}
	}
	x.expect("the settlement tells of them", words(x.read("/partners/" + x.partner + "/unsettled")["differences"]), "3")
	twice := x.uploads("partner_report", "again.csv", "Partner,Reference,Date,Money in\nFIRST,P-1,2026-12-24,300\n", "")
	x.expect("the same again", words(twice["file"].(object)["wrong"]), "1")

	// A later report brings the missing one. The others get their answer.
	load("next.csv", "1", "0", "700", "FIRST,"+ref(missing)+",2026-12-24,,700,")
	x.does(path, object{"id": ids["missing"], "what": "missing", "note": "x"}, "difference_gone")
	x.does(path, object{"id": ids["extra"], "what": "different", "note": "x"}, "difference_gone")
	x.waits("POST", path, object{"id": ids["extra"], "what": "extra", "note": "x"})
	x.does(path, object{"id": ids["extra"], "what": "extra", "note": "Belongs to another bank"}, "")
	x.does(path, object{"id": ids["different"], "what": "different", "note": "They correct it tomorrow"}, "")
	d = x.read(path)
	x.expect("all is solved", words(d["count"], len(d["items"].([]any)), len(d["solved"].([]any)), d["solved"].([]any)[0].(object)["note"]), "0 0 2 They correct it tomorrow")
}
