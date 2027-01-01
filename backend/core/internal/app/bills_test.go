package app

import (
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"binascore.local/backend/core/internal/payments"
	"binascore.local/backend/platform/inside"
)

const meter = "44000123"

// billing is a counter where bills can be paid.
type billing struct {
	*arriving
	biller string
	owes   map[string]string // what the biller says of each bill
}

// withBiller has a biller whose money is settled later, with 1 percent for us.
func withBiller(t *testing.T, bills object) *billing {
	t.Helper()
	x := &billing{arriving: withArriving(withSending(t)), owes: map[string]string{"amount": "1000", "partner_reference": "B-1", "name": "Almaz Tesfaye", "due_on": "2026-12-30", "text": "December 2026"}}
	x.biller = x.newBiller("WATER", bills)
	return x
}

func (x *billing) says(result string) {
	x.program.answer(func(c inside.PartnerCall) inside.PartnerResult {
		r := plays(c, result)
		if c.Service.Service == "name_check" {
			r = plays(c, inside.ResultPaid)
			r.Found = x.owes
		}
		return r
	})
}

func (x *billing) newBiller(code string, bills object) string {
	x.t.Helper()
	id := newID()
	path := "/partners/" + id
	x.put(path, object{"version": 0, "code": code, "name": "Biller " + code, "type": "biller", "country": "ET", "contact_technical": "x", "contact_money": "x", "contract_from": "2026-01-01", "contract_until": "2030-01-01"}, "")
	s := x.played()
	list := s["services"].([]object)
	accounts := append([]object{{"name": "commission_income", "account_id": x.account("41300")}}, s["money"].(object)["accounts"].([]object)...)
	s = partOf(partOf(s, "money", object{"out": "net", "accounts": accounts}), "fees", object{"steps": []object{{"until": "50000", "client": "5", "partner": "0"}}, "commission_percent": "1", "commission_kept": true, "payer": "receiver"})
	s = with(s, object{"services": []object{list[0], service("bill", "debit", []string{"teller", "app", "web"}), x.status},
		"bills": with(object{"arrives": "live", "number_name": "Meter number", "number_least": 8, "number_most": 10, "number_signs": "digits", "check_digit": "none", "amount": "exact", "late": "accept", "again_hours": 24, "proof": "reference"}, bills)})
	if bills["arrives"] == "order" {
		s = partOf(s, "access", object{"may": []string{"order", "status"}})
	}
	x.does(path+"/settings", object{"number": 0, "note": "First", "settings": s}, "")
	for _, kind := range []struct{ name, result string }{{"name_check", inside.ResultPaid}, {"accepted", inside.ResultPaid}, {"refused", inside.ResultFailed}, {"no_answer", inside.ResultUnknown}} {
		x.says(kind.result)
		if done := x.does(path+"/tests", object{"kind": kind.name, "number": meter}, ""); done["ok"] != true {
			x.t.Fatalf("the test %s: %v", kind.name, done)
		}
	}
	x.does(path+"/start", object{"version": 0}, "")
	x.says(inside.ResultPaid)
	return id
}

func (x *billing) finds(more object, expected string) object {
	x.t.Helper()
	return x.abel.does("/bills/questions", with(object{"partner_id": x.biller, "account_id": x.savings, "number": meter}, more), expected)
}

// pays looks for the bill and pays what was shown.
func (x *billing) pays(more, change object, expected string) string {
	x.t.Helper()
	q := x.finds(more, "")
	c := q["cost"].(object)
	form := object{"partner_id": x.biller, "account_id": x.savings, "number": meter, "amount": c["amount"], "total": c["total"], "seen": true}
	if q["check_id"] != nil {
		form["check_id"] = q["check_id"]
	}
	done := x.abel.does("/bills/payments", with(form, change), expected)
	if expected != "" {
		return ""
	}
	x.work()
	return done["id"].(string)
}

// shown is what the teller reads to the payer.
func (x *billing) shown(q object) string {
	return words(q["name"], q["reference"], q["due_on"], q["period"], q["amount"], q["late_charge"], q["paid"], q["left"], q["late"], q["cost"].(object)["total"])
}

func (x *billing) bills() []inside.PartnerCall { return x.program.at("WATER", "bill") }

// A bill that is read live is shown before money is taken, and is paid once
// (A3.4, A8.10, A19.18, A19.19).
func TestBillReadLive(t *testing.T) {
	t.Parallel()
	x := withBiller(t, object{"proof": "token"})
	list := x.items("/billers")
	x.expect("who takes money for bills", words(len(list), list[0].(object)["name"], list[0].(object)["number_name"], list[0].(object)["arrives"]), "1 Biller WATER Meter number live")
	q := x.finds(nil, "")
	x.expect("the bill", x.shown(q), "Almaz Tesfaye B-1 2026-12-30 December 2026 1000.00 0.00 0.00 1000.00 false 1005.75")
	x.finds(object{"number": "123"}, "bill_number_form")
	x.finds(object{"amount": "999"}, "bill_amount")
	x.finds(object{"amount": "1001"}, "bill_amount")
	form := object{"partner_id": x.biller, "account_id": x.savings, "number": meter, "amount": "1000", "total": "1005.75", "check_id": q["check_id"], "seen": true}
	for expected, change := range map[string]object{"identity_missing": {"seen": false}, "cost_changed": {"total": "1005"}, "bill_missing": {"number": "44000124"}, "bill_number_form": {"number": "4"}, "bill_amount": {"amount": "500"}, "not_found": {"account_id": newID()}} {
		x.abel.does("/bills/payments", with(form, change), expected)
	}
	x.abel.does("/bills/payments", with(form, object{"check_id": newID()}), "bill_missing")
	x.owes = map[string]string{"amount": "0"}
	x.expect("nothing to pay", words(x.finds(nil, "")["problem"]), "nothing")
	x.owes = map[string]string{"amount": "some"}
	x.expect("no amount", words(x.finds(nil, "")["problem"]), "no_answer")
	x.expect("nothing was taken", words(x.has(), len(x.bills())), "100000.00 0")

	// Refused by the biller: all comes back, and the bill can be paid again.
	x.owes = map[string]string{"amount": "1000", "partner_reference": "B-1", "due_on": "2026-12-30"}
	x.says(inside.ResultFailed)
	id := x.pays(nil, nil, "")
	x.expect("refused", words(x.state(id), x.has()), "failed 100000.00")

	// Without an answer the bill is not free, whatever the biller still says.
	x.says(inside.ResultUnknown)
	id = x.pays(nil, nil, "")
	x.finds(nil, "bill_paid")
	x.abel.does("/bills/payments", form, "bill_paid")
	x.program.answer(func(c inside.PartnerCall) inside.PartnerResult {
		r := plays(c, inside.ResultPaid)
		r.Found["token"] = "1111 2222 3333 4444"
		if c.Service.Service == "name_check" {
			r.Found = x.owes
		}
		return r
	})
	x.due()
	p := x.read("/partner-payments/" + id)
	b := p["bill"].(object)
	x.expect("paid", words(p["state"], p["service"], p["bank"].(object)["name"], p["number"], b["reference"], b["due_on"], b["code"], b["wants_code"], x.has()), "paid bill Biller WATER ••0123 B-1 2026-12-30 1111 2222 3333 4444 true 98994.25")
	x.finds(nil, "bill_paid")
	if got := x.bills(); len(got) != 2 || got[1].Values["bill_number"] != meter || got[1].Values["bill_reference"] != "B-1" || got[1].Values["to_number"] != "" || got[1].Values["amount"] != "1000.00" {
		t.Errorf("the biller got %+v", got)
	}

	// Two at the same moment pay the next one once.
	x.owes = map[string]string{"amount": "700", "partner_reference": "B-2"}
	q = x.finds(nil, "")
	form = with(form, object{"amount": "700", "total": q["cost"].(object)["total"], "check_id": q["check_id"]})
	var wait sync.WaitGroup
	var mu sync.Mutex
	paid := 0
	for range 4 {
		wait.Go(func() {
			code, _ := x.abel.send("POST", "/bills/payments", with(form, nil), uuid.Must(uuid.NewV7()))
			mu.Lock()
			defer mu.Unlock()
			if code == 200 {
				paid++
			}
		})
	}
	wait.Wait()
	x.expect("once", words(paid), "1")
	x.work()

	// A biller that gives neither a number nor a day: one answer is paid once,
	// and the same again is only warned of.
	x.owes = map[string]string{"amount": "700"}
	x.pays(nil, nil, "")
	if x.finds(nil, "")["paid_before"] == nil {
		t.Error("nobody warns that the same was paid a moment ago")
	}
}

// Part, more and late follow the rules of the biller (A19.19).
func TestBillRules(t *testing.T) {
	t.Parallel()
	x := withBiller(t, object{"amount": "part", "late": "charge", "late_charge": "50", "least": "100"})
	x.owes["due_on"] = "2026-12-20"
	q := x.finds(nil, "")
	x.expect("late", x.shown(q), "Almaz Tesfaye B-1 2026-12-20 December 2026 1000.00 50.00 0.00 1050.00 true 1055.75")
	x.finds(object{"amount": "1051"}, "bill_amount")
	x.finds(object{"amount": "99"}, "bill_amount")
	first := x.pays(object{"amount": "400"}, nil, "")
	x.expect("the rest", x.shown(x.finds(nil, "")), "Almaz Tesfaye B-1 2026-12-20 December 2026 1000.00 50.00 400.00 650.00 true 655.75")
	// Some billers know at once what was paid here.
	x.owes["amount"] = "600"
	x.expect("the rest", words(x.finds(nil, "")["left"]), "650.00")
	x.finds(object{"amount": "651"}, "bill_amount")
	// What comes back is open again.
	x.does("/partner-payments/"+first+"/returns", object{"reference": "R-1", "amount": "400", "reason": "Wrong meter"}, "")
	x.owes["amount"] = "1000"
	x.expect("open again", words(x.finds(nil, "")["left"]), "1050.00")

	for _, rule := range []struct {
		code  string
		bills object
		tries map[string]string
	}{
		{"MORE", object{"amount": "more", "most": "3000"}, map[string]string{"999": "bill_amount", "1000": "", "2500": "", "3001": "bill_amount"}},
		{"ANY", object{"amount": "any"}, map[string]string{"1": "", "5000": ""}},
		{"REFUSE", object{"late": "refuse"}, map[string]string{"1000": "bill_late"}},
	} {
		x.biller = x.newBiller(rule.code, rule.bills)
		for amount, expected := range rule.tries {
			x.finds(object{"amount": amount}, expected)
		}
	}
	x.expect("nothing else was taken", x.has(), "99994.25")
}

// Bills come in a file each day, or there is only a number and an amount
// (A19.18).
func TestBillsOfAFile(t *testing.T) {
	t.Parallel()
	x := withBiller(t, object{"arrives": "file"})
	x.finds(nil, "bill_none")
	head := "Biller,Customer number,Bill,Name,Amount,Due date,Period\n"
	load := func(name, records, sum string, lines ...string) {
		t.Helper()
		f := x.uploads("bill_file", name, head+strings.Join(lines, "\n")+"\n", "")
		x.does("/imports/"+idOf(f)+"/load", old("Records", records, "Amount", sum), "")
		x.untilState(idOf(f), "done")
	}
	wrong := x.uploads("bill_file", "wrong.csv", head+"NOBODY,"+meter+",F-1,,5,,\nFIRST,"+meter+",F-1,,5,,\nWATER,12,F-1,,5,,\nWATER,"+meter+",F-1,,0,,\n", "")
	x.expect("wrong lines", words(wrong["file"].(object)["wrong"]), "4")
	load("bills.csv", "3", "1100", "WATER,"+meter+",F-2,Almaz Tesfaye,500,2027-01-15,December", "WATER,4400 0123,F-1,Almaz Tesfaye,400,2026-12-15,November", "WATER,44000999,F-3,Dawit Bekele,200,,")
	q := x.finds(nil, "")
	x.expect("the oldest first", words(x.shown(q), q["others"]), "Almaz Tesfaye F-1 2026-12-15 November 400.00 0.00 0.00 400.00 true 405.75 1")
	x.pays(nil, nil, "")
	x.pays(nil, nil, "")
	x.finds(nil, "bill_none")
	x.abel.does("/bills/payments", object{"partner_id": x.biller, "account_id": x.savings, "number": meter, "amount": "400", "total": "405.75", "check_id": q["check_id"], "seen": true}, "bill_paid")
	x.expect("two went out", words(len(x.bills())), "2")
	s := x.items("/biller-states")[0].(object)
	x.expect("what the accountant sees", words(s["arrives"], s["file_day"], s["file_bills"], s["paid"], s["commission"], s["net"], s["we_pay"]), "file 2026-12-24 3 2 9.00 891.00 true")

	x.biller = x.newBiller("SCHOOL", object{"arrives": "none", "amount": "any", "least": "50"})
	x.finds(nil, "field_missing")
	x.finds(object{"amount": "49"}, "bill_amount")
	q = x.finds(object{"amount": "300"}, "")
	x.expect("only a number and an amount", words(q["check_id"], q["cost"].(object)["total"]), "<nil> 305.75")
	id := x.pays(object{"amount": "300"}, nil, "")
	x.expect("paid", x.state(id), "paid")
}

// The file of the day is fetched from the server of the biller. Then it goes
// the way of every uploaded file, with a second person (A19.18).
func TestBillFileIsFetched(t *testing.T) {
	t.Parallel()
	x := withBiller(t, object{"arrives": "file"})
	path := "/partners/" + x.biller
	fetch := path + "/files/bill_file"
	x.does(fetch, nil, "no_daily_file")
	s := partOf(x.read(path)["settings"].(object), "connection", object{"type": "files", "test_address": "sftp://test.water.example", "live_address": "sftp://live.water.example", "sign_in": "password",
		"host_key": "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl", "daily_files": []object{{"kind": "bill_file", "path": "/out/{date_compact}.csv"}}})
	s["services"] = []object{with(service("bill", "debit", []string{"teller"}), object{"path": "/in/{reference}.csv"}), with(service("status", "none", nil), object{"path": "/out/{first_reference}.csv"})}
	for _, kind := range []struct{ name, result string }{{"accepted", inside.ResultPaid}, {"refused", inside.ResultFailed}, {"no_answer", inside.ResultUnknown}} {
		x.says(kind.result)
		x.does(path+"/tests", object{"kind": kind.name, "number": meter, "settings": s}, "")
	}
	x.says(inside.ResultPaid)
	x.does(path+"/settings", object{"number": 1, "note": "With files", "settings": s}, "")
	x.expect("the page offers it", words(x.items("/biller-states")[0].(object)["fetches"]), "true")
	x.does(fetch, nil, "file_not_there")
	x.program.files = map[string]string{"sftp://live.water.example/out/20261224.csv": "Biller,Customer number,Bill,Name,Amount,Due date,Period\nWATER," + meter + ",F-1,Almaz Tesfaye,400,2026-12-31,December\n"}
	f := x.does(fetch, nil, "")
	id := f["id"].(string)
	x.expect("the file", words(f["name"], f["kind"]), "20261224.csv bill_file")
	x.untilState(id, "tried")
	x.finds(nil, "bill_none")
	x.does("/imports/"+id+"/load", old("Records", "1", "Amount", "400"), "")
	x.untilState(id, "done")
	x.expect("the bill is there", x.shown(x.finds(nil, "")), "Almaz Tesfaye F-1 2026-12-31 December 400.00 0.00 0.00 400.00 false 405.75")
	x.abel.does(fetch, nil, "not_allowed")
}

// 50,000.00 of bills less 200.00 that came back, and we keep our part. What
// comes back later is taken off the next settlement (A19.20, A19.21).
func TestBillSettlement(t *testing.T) {
	t.Parallel()
	x := withBiller(t, object{"arrives": "none", "amount": "any"})
	path := "/partners/" + x.biller
	settle := func(reference string) {
		t.Helper()
		u := x.read(path + "/unsettled")
		x.does(path+"/settlements", object{"until": u["until"], "net": u["net"], "moved": u["net"], "we_pay": u["we_pay"], "reference": reference}, "")
	}
	back := func(id, reference, amount string) {
		t.Helper()
		x.does("/partner-payments/"+id+"/returns", object{"reference": reference, "amount": amount, "reason": "Wrong meter"}, "")
	}
	first, second := x.pays(object{"amount": "49800"}, nil, ""), x.pays(object{"amount": "200"}, nil, "")
	back(second, "R-1", "200")
	u := x.read(path + "/unsettled")
	x.expect("open", words(u["commission"], u["commission_apart"], u["net"], u["we_pay"]), "498.00 0.00 49302.00 true")
	settle("FT-1")
	made := x.items("/partner-settlements?partner=" + x.biller)[0].(object)
	x.expect("the settlement", words(made["paid"], made["given_back"], made["commission"], made["net"], made["moved"], made["differs"]), "50000.00 200.00 498.00 49302.00 49302.00 0.00")
	x.expect("the books", words(x.balance("41300"), x.balance("22310"), x.pot(x.biller)), "ETB 498.00 ETB 0.00 0.00 0.00 0.00 good")

	has := x.has()
	back(first, "R-2", "300")
	x.does("/partner-payments/"+first+"/returns", object{"reference": "R-2", "amount": "300", "reason": "Twice"}, "return_twice")
	x.expect("the payer has it once", words(has, x.has()), "50188.50 50488.50")
	x.pays(object{"amount": "1000"}, nil, "")
	u = x.read(path + "/unsettled")
	x.expect("taken off the next one", words(u["commission"], u["net"], u["we_pay"]), "7.00 693.00 true")
	settle("FT-2")
	x.expect("the books", words(x.balance("41300"), x.balance("22310")), "ETB 505.00 ETB 0.00")
	if list, err := payments.Check(ctx, x.in().Pool); err != nil || len(list) > 0 {
		t.Errorf("the money on its way: %v %v", list, err)
	}
}

// A visitor without an account pays in cash. What was not paid is given back
// once with its fee, in any branch (A3.11, A3.12, A3.13).
func TestBillOfAVisitor(t *testing.T) {
	t.Parallel()
	x := withBiller(t, nil)
	yared := x.teller(x.merkato, "yared.teller")
	question := object{"partner_id": x.biller, "number": meter}
	x.says(inside.ResultUnknown)
	q := x.abel.does("/bills/questions", question, "")
	x.expect("the cost", words(q["name"], q["cost"].(object)["fee"], q["cost"].(object)["total"]), "Almaz Tesfaye 5.00 1005.75")
	form := with(question, object{"amount": "1000", "total": "1005.75", "check_id": q["check_id"], "seen": false, "visitor": object{"name": "Lulit  Abera", "phone": "0911223344"}})
	nobody := with(form, nil)
	delete(nobody, "visitor")
	x.abel.does("/bills/payments", nobody, "field_missing")
	x.abel.does("/bills/payments", with(form, object{"visitor": object{"name": "Lulit", "phone": "0911223344"}}), "name_short")
	x.abel.does("/bills/payments", with(form, object{"visitor": object{"name": "Lulit Abera", "phone": "12"}}), "phone_form")
	x.tester.does("/bills/payments", form, "no_open_drawer")
	had, clearing := cashAt(x.abel), x.balance("22310")
	done := x.abel.does("/bills/payments", form, "")
	path := "/partner-payments/" + done["id"].(string)
	x.expect("in the drawer and in the books", words(had, done["drawer"], x.balance("22310") != clearing), "40000.00 41005.75 true")
	x.work()
	p := x.abel.read(path)
	x.expect("no answer yet", words(p["state"], p["account"], p["visitor"].(object)["name"], p["visitor"].(object)["to_fetch"]), "unknown <nil> Lulit Abera 0.00")
	yared.refused(path, "outside_office")
	receipt := done["receipt"].(string)
	if code, a := yared.send("GET", "/bills/cash?receipt=000", nil, uuid.Nil); code != 422 || a["code"] != "receipt_unknown" {
		t.Errorf("another receipt: %d %v", code, a)
	}
	p = yared.read("/bills/cash?receipt=" + receipt)
	give := object{"version": p["version"], "amount": "1005.75", "seen": true}
	yared.does(path+"/cash", give, "cash_nothing")

	x.says(inside.ResultFailed)
	x.due()
	p = yared.read("/bills/cash?receipt=" + receipt)
	x.expect("it was not paid", words(p["state"], p["visitor"].(object)["to_fetch"], x.balance("22310"), x.balance("22410")), "failed 1005.75 ETB 0.00 ETB 1005.75")
	give["version"] = p["version"]
	yared.does(path+"/cash", with(give, object{"seen": false}), "identity_missing")
	yared.does(path+"/cash", with(give, object{"amount": "1000"}), "cash_whole")
	yared.does(path+"/cash", give, "")
	yared.does(path+"/cash", give, "cash_nothing")
	p = yared.read("/bills/cash?receipt=" + receipt)
	back := p["visitor"].(object)["fetched"].([]any)[0].(object)
	x.expect("given back", words(back["amount"], back["office"].(object)["name"], cashAt(yared), x.balance("22410")), "1005.75 Merkato 18994.25 ETB 0.00")
	if got := x.copy.db.Count(t, `SELECT count(*) FROM messages.outgoing WHERE kind IN ('payments.client_waits', 'payments.visitor_fetches')`); got != 2 {
		t.Errorf("the visitor got %d messages", got)
	}

	// The bill can be paid again, and this time it arrives.
	x.says(inside.ResultPaid)
	q = x.abel.does("/bills/questions", question, "")
	done = x.abel.does("/bills/payments", with(form, object{"check_id": q["check_id"]}), "")
	x.work()
	p = x.abel.read("/partner-payments/" + done["id"].(string))
	x.expect("paid", words(p["state"], p["visitor"].(object)["to_fetch"]), "paid 0.00")
}
