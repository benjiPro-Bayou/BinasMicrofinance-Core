package app

import (
	"strings"
	"testing"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/remittances"
)

// teller opens a drawer with 20,000 at another branch than Bole.
func (x *served) teller(office, name string) tester {
	x.t.Helper()
	staff := func(name, role string) tester {
		_, code := x.newUser(name, object{"office_id": office, "roles": []any{x.as(role, object{"office_id": office})}})
		return x.begin(name, code)
	}
	boss, who := staff(name+".boss", "Supervisor"), staff(name, "Teller")
	admin := x.tester
	boss.second, who.second = &admin, &boss
	drawer := newID()
	boss.put("/drawers/"+drawer, with(x.drawer("Window 1", "60000.00"), object{"office_id": office}), "")
	boss.put("/drawers/"+drawer+"/cashiers/"+newID(), x.works(who), "")
	boss.does("/offices/"+office+"/vault/bank", object{"direction": "from_bank", "account_id": x.bank, "currency": "ETB", "notes": object{"200": 100}, "slip": "S-2"}, "")
	x.open(who, drawer, object{"200": 100}, "20000.00")
	return who
}

func (x *served) remits(who tester, amount string, receiver object, expected string) string {
	x.t.Helper()
	a := who.does("/remittances", object{"account_id": x.savings, "amount": amount, "seen": true, "receiver": receiver}, expected)
	id, _ := a["id"].(string)
	return id
}

func paper(reference any, name, number string) object {
	return object{"reference": reference, "name": name, "id_type": "Kebele ID", "id_number": number, "seen": true}
}

// Money is paid once, only after the ID and the reference agree (1.18, A1.14).
func TestRemittances(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	yared := x.teller(x.merkato, "yared.teller")
	lulit := object{"name": "Lulit  Abera", "phone": "0911223344", "id_number": "AA/4471-22"}

	x.abel.does("/remittances", object{"account_id": x.savings, "amount": "7850", "seen": false, "receiver": lulit}, "identity_missing")
	x.remits(x.abel, "20000.01", lulit, "remittance_too_much")
	x.remits(x.abel, "100", object{"name": "Lulit"}, "name_short")
	x.remits(x.abel, "100", with(lulit, object{"phone": "12"}), "phone_form")
	x.remits(x.abel, "0.001", lulit, "amount_wrong")
	x.remits(x.tester, "100", lulit, "no_open_drawer")
	cost := x.abel.read("/remittance-rules?amount=7850")["cost"].(object)
	x.expect("what it costs", words(cost["fee"], cost["total"], x.abel.read("/remittance-rules")["cost"]), "49.25 7899.25 <nil>")
	id := x.remits(x.abel, "7850", lulit, "")
	path := "/remittances/" + id
	same(t, "with the fee of 10 and half a percent", cashAt(x.abel), "47899.25")
	x.remittancesFit()
	x.expect("owed and earned", x.balance("22400")+", "+x.balance("41300"), "ETB 7850.00, ETB 49.25")

	sent := x.abel.read(path)
	reference := sent["reference"].(string)
	x.expect("sent", words(sent["amount"], sent["fee"], sent["last_day"], sent["state"], sent["receiver"], sent["phone"], sent["held"], sent["sender"].(object)["name"], len(reference)), "7850.00 49.25 2027-01-23 ready Lulit Abera +••••••••3344 false Marta Of Marta 14")
	if l := x.abel.items("/remittances?state=ready")[0].(object); strings.ReplaceAll(l["reference"].(string), " ", "") != "••••••••"+reference[10:] {
		t.Errorf("the list shows %v", l["reference"])
	}
	yared.refused(path, "outside_office")
	if len(yared.items("/remittances")) != 0 {
		t.Error("another branch sees it before it paid")
	}

	find := func(who tester, reference string) object {
		t.Helper()
		a := who.does("/remittances/finding", object{"reference": reference}, "")
		item, _ := a["item"].(object)
		return item
	}
	looks := func() int {
		return x.copy.db.Count(t, `SELECT count(*) FROM platform.audit_line WHERE kind = 'look' AND action = 'remittances.remittance.view' AND actor_id = $1`, yared.user)
	}
	if find(yared, "1234 5678 9012") != nil || looks() != 1 {
		t.Errorf("no such reference, %d looks", looks())
	}
	found := find(yared, strings.ReplaceAll(reference, " ", "-"))
	x.expect("found", words(found["id"], found["amount"], found["receiver"], found["phone"], found["with_id"], looks()), id+" 7850.00 L•••• A•••• <nil> true 2")
	if found["reference"] == reference {
		t.Error("the answer repeats the reference")
	}

	pay := path + "/payout"
	good := paper(reference, "Lulit Abera Tesfaye", "aa 4471 22")
	for name, wrong := range map[string]object{"another reference": {"reference": "111122223333"}, "another name": {"name": "Lulit Bekele Tesfaye"}, "one name": {"name": "Lulit"}, "another paper": {"id_number": "AA/4471-23"}} {
		if a := yared.does(pay, with(good, wrong), "receiver_differs"); a["message"] == nil {
			t.Error(name)
		}
	}
	yared.does(pay, with(good, object{"seen": false}), "identity_missing")
	request := yared.alone().waits("POST", pay, good)
	if a := find(yared, reference); a["waits"] == nil {
		t.Errorf("it waits: %v", a)
	}
	yared.second.says(request, "approve", "", 200, "approved")
	same(t, "in the drawer", cashAt(yared), "12150.00")
	yared.does(pay, good, "remittance_ended")
	x.abel.does(path+"/return", object{"reason": "Not needed", "seen": true}, "remittance_ended")
	x.expect("nothing is owed", x.balance("22400"), "ETB 0.00")

	paid := yared.items("/remittances?request=" + request)[0].(object)
	end := paid["end"].(object)
	x.expect("paid", words(paid["state"], end["office"].(object)["name"], end["name"], end["id_type"], end["id_number"]), "paid Merkato Lulit Abera Tesfaye Kebele ID •• •••1 22")
	if a := x.abel.read(path); a["reference"] == reference {
		t.Error("the whole reference shows after it was paid")
	}
	for _, sql := range []string{`DELETE FROM remittances.remittance`, `UPDATE remittances.remittance SET state = 'ready'`, `UPDATE remittances.ending SET name = 'x'`} {
		if _, err := x.copy.db.App.Exec(ctx, sql); err == nil {
			t.Error(sql + " worked")
		}
	}
	x.expects("Money sent by name", object{"currency": "ETB", "from": "2026-12-24", "to": "2026-12-24"}, "2026-12-24 | Bole | "+sent["receipt"].(string)+" | "+x.client(x.marta)["client"].(object)["number"].(string)+" | Marta Of Marta | Lulit Abera | 7850.00 | 49.25 | 0.00 | 2027-01-23 | paid | 2026-12-24 | Merkato | "+end["receipt"].(string)+
		"\n- | - | - | - | - | - | 7850.00 | 49.25 | 0.00 | - | - | - | - | -")
	x.balanced()
	x.booksFit()
	x.remittancesFit()
}

// The sender can correct the receiver or get the money back, and a day has an
// amount. Head office sets it.
func TestRemittancesBack(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	receiver := object{"name": "Samuel Kebede"}
	first := "/remittances/" + x.remits(x.abel, "20000", receiver, "")
	x.remits(x.abel, "20000", receiver, "")
	x.remits(x.hana, "10000.01", receiver, "remittance_day_full")
	x.abel.put(first+"/receiver", object{"version": 2, "receiver": receiver, "reason": "A wrong name"}, "changed_meanwhile")
	x.abel.put(first+"/receiver", object{"version": 1, "receiver": object{"name": "Samuel Kebede Haile", "phone": "0911223344"}, "reason": "A wrong name"}, "")
	x.abel.put(first+"/release", object{"version": 2, "reason": "Looked at it"}, "not_allowed")
	x.put(first+"/release", object{"version": 2, "reason": "Looked at it"}, "remittance_not_held")
	before := cashAt(x.abel)
	x.abel.does(first+"/return", object{"reason": "Nobody came", "seen": false}, "identity_missing")
	x.abel.does(first+"/return", object{"reason": "Nobody came", "seen": true}, "")
	same(t, "with its fee on the same day", before+" "+cashAt(x.abel), "80220.00 60110.00")
	x.abel.put(first+"/receiver", object{"version": 3, "receiver": receiver, "reason": "Too late"}, "remittance_ended")
	x.expect("the end", words(x.abel.read(first)["end"].(object)["reason"], x.abel.read(first)["end"].(object)["fee_back"]), "Nobody came 110.00")
	x.remits(x.hana, "10000", receiver, "") // what came back does not count

	rules := object{"version": 1, "most": "5000", "most_day": "4000", "fee": "0", "percent": "0", "days": 1, "reason": "A test"}
	x.abel.put("/remittance-rules", rules, "not_allowed")
	x.put("/remittance-rules", rules, "day_below_one")
	x.put("/remittance-rules", with(rules, object{"most_day": "50000", "fee": "0.001"}), "too_many_decimals")
	x.put("/remittance-rules", with(rules, object{"most_day": "60000"}), "")
	if r := x.read("/remittance-rules"); words(r["version"], r["most"], r["percent"], r["currency"]) != "2 5000.00 0 ETB" {
		t.Errorf("the rules: %v", r)
	}
	last := x.remits(x.hana, "1000", receiver, "")
	reference := x.hana.read("/remittances/" + last)["reference"]
	x.copy.db.Exec(t, `ALTER TABLE remittances.remittance DISABLE TRIGGER USER; UPDATE remittances.remittance SET business_date = '2026-12-01', last_day = '2026-12-02' WHERE fee = 0; ALTER TABLE remittances.remittance ENABLE TRIGGER USER`)
	x.hana.does("/remittances/"+last+"/payout", paper(reference, "Samuel Kebede", "K-100"), "remittance_over")
	if x.hana.read("/remittances/" + last)["over"] != true {
		t.Error("it does not say that its time is over")
	}
	x.hana.does("/remittances/"+last+"/return", object{"reason": "Nobody came", "seen": true}, "")
	x.balanced()
	x.booksFit()
	x.remittancesFit()
}

// A name like one on a watch list is held for head office. The branch hears
// only that somebody looks at it.
func TestRemittancesHeld(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	id := x.remits(x.abel, "500", object{"name": "Bekele Danger Sample"}, "")
	path := "/remittances/" + id
	reference := x.abel.read(path)["reference"]
	form := paper(reference, "Bekele Danger Sample", "K-200")
	x.hana.does(path+"/payout", form, "remittance_held")
	if l := x.items("/remittances?held=true"); len(l) != 1 {
		t.Errorf("held: %v", l)
	}
	x.put(path+"/release", object{"version": 1, "reason": "Another person"}, "")
	x.hana.does(path+"/payout", form, "")

	// One that was fine when it was sent, before the list had the name.
	id = x.remits(x.abel, "500", object{"name": "Chaltu Newly Listed"}, "")
	path = "/remittances/" + id
	reference = x.abel.read(path)["reference"]
	x.useNames(sanctionsList, watched()+"S-90;Chaltu Newly Listed;;person;1980;ET;Sample\n")
	x.hana.does(path+"/payout", paper(reference, "Chaltu Newly Listed", "K-201"), "remittance_held")
	for _, a := range []ledger.Activity{ledger.RemittancesToPay, ledger.RemittanceFees} {
		if _, err := ledger.AccountFor(ctx, x.copy.db.App, a); err != nil {
			t.Error(err)
		}
	}
	x.balanced()
	x.remittancesFit()
}

func (x *served) remittancesFit() {
	x.t.Helper()
	wrong, err := remittances.Check(ctx, x.copy.db.App)
	if err != nil {
		x.t.Fatal(err)
	}
	if len(wrong) > 0 {
		x.t.Errorf("what waits does not fit the books: %v", wrong)
	}
}

// What waits is compared with the books every night.
func TestRemittancesFitTheBooks(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	x.remits(x.abel, "300", object{"name": "Lulit Abera"}, "")
	x.remittancesFit()
	if _, err := x.copy.db.Owner.Exec(ctx, `UPDATE remittances.remittance SET amount = 290`); err != nil {
		t.Fatal(err)
	}
	wrong, err := remittances.Check(ctx, x.copy.db.App)
	if err != nil || len(wrong) != 1 || wrong[0].Left != "300" || wrong[0].Right != "290" {
		t.Errorf("a difference: %v, %v", wrong, err)
	}
}
