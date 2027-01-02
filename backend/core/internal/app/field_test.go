package app

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"binascore.local/backend/platform/inside"
)

// outside is the phone of an officer with the field app.
type outside struct {
	tester
	key      *ecdsa.PrivateKey
	id       string
	receipts int
}

// field gives somebody a phone. It knows nothing yet.
func (s tester) field() *outside {
	s.t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		s.t.Fatal(err)
	}
	b := s.browser()
	// Officers are far from the network of the institution.
	b.door, b.header, b.origin, b.second = "/field", map[string]string{}, "196.188.1.2", s.second
	return &outside{tester: b, key: key}
}

func (o *outside) signs(what string, about ...string) object {
	o.t.Helper()
	c := o.ask("POST", "/field-challenge", nil, "")
	sum := sha256.Sum256(inside.PhoneText(c["institution"].(string), what, c["nonce"].(string), about...))
	sign, err := ecdsa.SignASN1(rand.Reader, o.key, sum[:])
	if err != nil {
		o.t.Fatal(err)
	}
	return object{"nonce": c["nonce"], "signature": base64.StdEncoding.EncodeToString(sign)}
}

// signsIn is the way with password and code.
func (o *outside) signsIn(name string) {
	o.t.Helper()
	step := o.ask("POST", "/sign-in", object{"username": name, "password": goodPassword}, "")
	o.ask("POST", "/sign-in/code", object{"code": step["test_code"]}, "")
}

func (o *outside) registers(name, expected string) {
	o.t.Helper()
	der, err := x509.MarshalPKIXPublicKey(&o.key.PublicKey)
	if err != nil {
		o.t.Fatal(err)
	}
	o.does("/field-own", with(o.signs("field-add", name), object{"key": base64.StdEncoding.EncodeToString(der), "model": "Galaxy A15", "system": "Android 15", "app": "1.0.0"}), expected)
	if p, there := o.read("/field-own")["phone"].(object); there {
		o.id = p["id"].(string)
	}
}

func (o *outside) enters(expected string) {
	o.t.Helper()
	o.ask("POST", "/field-enter", with(o.signs("field-enter", o.id), object{"phone_id": o.id}), expected)
}

func (o *outside) collects(client, what, id, amount string) (collection string, form object) {
	o.t.Helper()
	o.receipts++
	collection = newID()
	form = object{"receipt": o.receipts, "client_id": client, what: id, "currency": "ETB", "amount": amount, "taken_at": time.Now().UTC().Format(time.RFC3339)}
	o.put("/field-collections/"+collection, form, "")
	return collection, form
}

// holds shows what the officer carries: collected, paid out, holds, handed.
func (o *outside) holds() string {
	o.t.Helper()
	for _, c := range o.read("/field-own")["cash"].([]any) {
		c := c.(object)
		return words(c["collected"], c["paid_out"], c["holds"], c["handed"], c["problems"])
	}
	return "nothing"
}

// out gives the officer of Bole a phone that the manager let in.
func (l lent) out() *outside {
	l.t.Helper()
	o := l.officer.field()
	o.second = &l.manager
	o.signsIn("officer.bole")
	o.registers("officer.bole", "")
	l.manager.does("/field-phones/"+o.id+"/approve", object{"version": 1}, "")
	return o
}

func TestFieldPhones(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	l, _, _, _ := x.borrows()
	o := l.officer.field()

	// Before the office lets the phone in, it can only ask for that.
	o.signsIn("officer.bole")
	o.ask("GET", "/clients?limit=1", nil, "phone_unknown")
	o.registers("officer.bole", "")
	first := o.read("/field-own")
	if words(first["phone"].(object)["state"], first["store_key"]) != "waiting <nil>" {
		t.Errorf("a new phone: %v", first)
	}
	o.ask("GET", "/clients?limit=1", nil, "phone_waits")
	o.enters("phone_waits")
	l.officer.does("/field-phones/"+o.id+"/approve", object{"version": 1}, "not_allowed")
	l.manager.does("/field-phones/"+o.id+"/approve", object{"version": 2}, "changed_meanwhile")
	l.manager.does("/field-phones/"+o.id+"/approve", object{"version": 1}, "")
	store := o.read("/field-own")["store_key"]
	if b, err := base64.StdEncoding.DecodeString(store.(string)); err != nil || len(b) != 32 {
		t.Fatalf("what opens the data: %v", store)
	}
	o.ask("GET", "/clients?limit=1", nil, "")

	// The phone signs, and nobody writes a password. Then the key of the data
	// does not come: a PIN that was forgotten needs password and code.
	before := o.header[fieldToken]
	o.enters("")
	if own := o.read("/field-own"); own["store_key"] != nil || o.header[fieldToken] == before {
		t.Errorf("entered with the key of the phone: %v", own)
	}
	old := *o
	old.header = map[string]string{fieldToken: before}
	old.ask("GET", "/me", nil, "not_signed_in")
	// Somebody else's key signs for this phone.
	thief := l.officer.field()
	thief.id = o.id
	thief.enters("proof_wrong")
	// What a phone signed once does not open it again.
	again := with(o.signs("field-enter", o.id), object{"phone_id": o.id})
	o.ask("POST", "/field-enter", again, "")
	o.ask("POST", "/field-enter", again, "proof_wrong")

	// The two doors do not share sessions, and the field app does less.
	inside := l.officer.browser()
	inside.cookies[sessionCookie] = o.header[fieldToken]
	inside.ask("GET", "/me", nil, "not_signed_in")
	o.ask("GET", "/users?limit=1", nil, "not_in_field")
	o.does("/accounts/"+x.savings+"/deposits", object{"amount": "10", "payment_type_id": newID()}, "not_in_field")
	l.officer.ask("POST", "/field-enter", with(l.officer.signsAs(o), object{"phone_id": o.id}), "phone_unknown")

	// Password and code again on the same phone, which gives the same key.
	o.signsIn("officer.bole")
	o.registers("officer.bole", "")
	if own := o.read("/field-own"); own["store_key"] != store {
		t.Error("the same phone got another key for its data")
	}
	// After some days both are asked again.
	x.copy.db.Exec(t, `UPDATE field.phone SET proved_at = now() - interval '31 days'`)
	o.enters("password_again")
	o.signsIn("officer.bole")
	o.registers("officer.bole", "")
	o.read("/field-own")
	o.enters("")

	// Lost: it stops at once, hears it at its next connection, and the key of
	// its data never comes again.
	l.manager.does("/field-phones/"+o.id+"/block", object{"version": 2, "reason": "Lost on the bus"}, "")
	o.ask("GET", "/clients?limit=1", nil, "not_signed_in")
	o.enters("phone_blocked")
	p := l.manager.items("/field-phones?state=blocked")[0].(object)
	if p["erased_at"] == nil || p["reason"] != "Lost on the bus" {
		t.Errorf("the blocked phone: %v", p)
	}
	o.signsIn("officer.bole")
	o.registers("officer.bole", "phone_blocked")

	// A second phone takes the place of the first one.
	a, b := l.out(), l.out()
	a.enters("phone_blocked")
	b.ask("GET", "/clients?limit=1", nil, "")

	l.manager.put("/field-rule", object{"version": 0, "most_cash": "20000", "offline_hours": 24, "lock_minutes": 3, "password_days": 7}, "not_allowed")
	x.put("/field-rule", object{"version": 0, "most_cash": "20000", "offline_hours": 24, "lock_minutes": 3, "password_days": 7}, "")
	if r := b.read("/field-own")["rule"].(object); words(r["most_cash"], r["currency"], r["offline_hours"], r["lock_minutes"], r["password_days"]) != "20000 ETB 24 3 7" {
		t.Errorf("the rule: %v", r)
	}
}

// signsAs lets another door use what the phone signed.
func (s tester) signsAs(o *outside) object { return o.signs("field-enter", o.id) }

func TestFieldCash(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	l, _, loan, other := x.borrows()
	o := l.out()
	drawer, saved, stood := cashAt(x.abel), x.money(x.savings), l.stands(loan)

	// A day without a connection: the entries come later, one by one. One was
	// kept, but the phone heard no answer and sends it again.
	first, form := o.collects(x.marta, "loan_id", loan, "1500")
	o.put("/field-collections/"+first, form, "")
	number := uuid.Must(uuid.NewV7())
	form["receipt"], o.receipts = 2, 2
	second := newID()
	for range 2 {
		if code, a := o.send("PUT", "/field-collections/"+second, form, number); code != 200 || words(a["version"]) != "1" {
			t.Fatalf("the same request: %d %v", code, a)
		}
	}
	o.put("/field-collections/"+newID(), form, "receipt_used")
	o.collects(x.marta, "account_id", x.savings, "300")
	if got := o.holds(); got != "3300.00 0.00 3300.00 0.00 0" {
		t.Errorf("holds %s", got)
	}
	// What does not fit is kept as well, because the cash is there.
	wrong, _ := o.collects(x.marta, "loan_id", other, "200")
	much, _ := o.collects(x.marta, "loan_id", loan, "60000")
	if got := o.holds(); got != "63500.00 0.00 63500.00 0.00 2" {
		t.Errorf("with two that do not fit: %s", got)
	}
	o.put("/field-collections/"+newID(), with(form, object{"receipt": 9, "loan_id": newID()}), "not_found")
	if c := l.manager.items("/field-cash")[0].(object); words(c["user"].(object)["name"] != "", c["holds"], c["over"]) != "true 63500.00 true" {
		t.Errorf("what the manager sees: %v", c)
	}
	if list := l.manager.items("/field-collections?problem=true"); len(list) != 2 || !strings.Contains(words(list[1].(object)["problem"]), "no such loan") {
		t.Errorf("what does not fit: %v", list)
	}

	// The officer hands over what fits. The sheet is for the teller.
	sheet := o.does("/field-handovers", object{"currency": "ETB"}, "")["sheet_id"].(string)
	at := "/collection-sheets/" + sheet
	if got := x.abel.read(at); words(got["sheet"].(object)["total"], got["sheet"].(object)["from_field"]) != "3300.00 true" || gave(got) != "Marta Of Marta <nil> loan 0.00 3000.00 false saves 300.00 false" {
		t.Errorf("the sheet: %v", got)
	}
	l.officer.put(at, object{"version": 1, "officer_id": l.employee, "day": "2026-12-24", "currency": "ETB", "came": []object{}, "lines": []object{{"client_id": x.marta, "loan_id": loan, "amount": "1"}}}, "sheet_field")
	if got := o.holds(); got != "63500.00 0.00 63500.00 3300.00 2" {
		t.Errorf("handed, not counted: %s", got)
	}
	l.manager.does("/field-collections/"+first+"/correct", object{"version": 2, "cancel": true, "reason": "x"}, "field_over")

	// The two are corrected, by somebody else than who agrees.
	fix := func(id string, change object, expected string) {
		t.Helper()
		o.does("/field-collections/"+id+"/correct", with(object{"version": 1, "reason": "Written wrongly"}, change), expected)
	}
	fix(wrong, object{"client_id": x.marta, "loan_id": other, "amount": "200"}, "does_not_fit")
	fix(wrong, object{"client_id": x.marta, "account_id": x.savings, "amount": "200"}, "")
	fix(much, object{"client_id": x.marta, "loan_id": loan, "amount": "600"}, "")
	if again := o.does("/field-handovers", object{"currency": "ETB"}, "")["sheet_id"]; again != sheet {
		t.Errorf("another sheet: %v", again)
	}

	// Somebody wants cash. The officer pays it from what was collected after
	// this, so the teller counts less.
	o.second = &l.manager
	pay := func(amount, expected string) {
		t.Helper()
		o.put("/field-payouts/"+newID(), object{"account_id": x.savings, "amount": amount, "signed_by": []any{x.marta}}, expected)
	}
	pay("100", "holds_less") // all is with the teller
	o.collects(x.marta, "account_id", x.savings, "1000")
	pay("1000.05", "holds_less")
	pay("400", "")
	pay("700", "holds_less")
	if got := o.holds(); got != "5100.00 400.00 4700.00 4100.00 0" {
		t.Errorf("after a withdrawal: %s", got)
	}
	o.does("/field-handovers", object{"currency": "ETB"}, "")
	version := x.abel.read(at)["sheet"].(object)["version"]
	x.abel.does(at+"/cash", object{"version": version, "cash": "5100"}, "cash_differs")
	x.abel.does(at+"/return", object{"version": version, "reason": "Count again"}, "")
	o.does("/field-handovers", object{"currency": "ETB"}, "")
	version = x.abel.read(at)["sheet"].(object)["version"]
	x.abel.does(at+"/cash", object{"version": version, "cash": "4700"}, "")

	// Collected less handed over is what the officer holds: nothing now.
	if got := o.holds(); got != "nothing" {
		t.Errorf("after the teller counted: %s", got)
	}
	o.does("/field-handovers", object{"currency": "ETB"}, "nothing_held")
	for _, c := range o.items("/field-own/collections") {
		if c.(object)["state"] != "booked" {
			t.Errorf("not booked: %v", c)
		}
	}
	same(t, "the drawer before", drawer, "40000.00")
	same(t, "the drawer", cashAt(x.abel), "44700.00")
	same(t, "the savings", x.money(x.savings), strings.ReplaceAll(saved, "140000.00", "141100.00"))
	if l.stands(loan) == stood {
		t.Error("the loan did not get its payment")
	}
	l.loansFit()
	x.balanced()
	if left := x.copy.db.Count(t, `SELECT coalesce(sum(l.credit - l.debit), 0)::integer FROM ledger.line l JOIN ledger.mapping m ON m.account_id = l.account_id WHERE m.activity = 'field_payouts'`); left != 0 {
		t.Errorf("paid out and not settled: %d", left)
	}

	// A sheet that is given up leaves the cash with the officer.
	o.collects(x.marta, "account_id", x.savings, "50")
	next := o.does("/field-handovers", object{"currency": "ETB"}, "")["sheet_id"].(string)
	l.officer.does("/collection-sheets/"+next+"/end", object{"version": 1, "reason": "Forgot one"}, "")
	if got := o.holds(); got != "50.00 0.00 50.00 0.00 0" {
		t.Errorf("after the sheet ended: %s", got)
	}
}

// Two phones change the same client. Nobody's entry is lost: the second one
// hears that the record is another one now, and sends its change again.
func TestFieldTwoPhones(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	l, _, _, _ := x.borrows()
	o := l.out()
	visit, form := newID(), object{"version": 0, "client_id": x.marta, "day": "2026-12-24", "purpose": "See the shop", "state": "planned"}
	o.put("/field-visits/"+visit, form, "")
	o.put("/field-visits/"+visit, with(form, object{"version": 1, "state": "done", "note": "Opens on Monday"}), "")
	o.put("/field-visits/"+visit, with(form, object{"version": 1, "state": "missed"}), "changed_meanwhile")
	if v := o.items("/field-visits?from=2026-12-24&to=2026-12-24"); len(v) != 1 || words(v[0].(object)["state"], v[0].(object)["client"].(object)["name"]) != "done Marta Of Marta" {
		t.Errorf("the visits: %v", v)
	}

	// Both read the client without a connection, and both change it.
	same := person(x.bole, "Marta", "Of Marta", "09"+name4("Marta"), nil)["client"].(object)
	same["version"] = x.version(x.marta)
	o.second = nil
	sends := func(change object) (string, string) {
		t.Helper()
		code, a := o.send("PUT", "/clients/"+x.marta, with(same, change), uuid.Must(uuid.NewV7()))
		if code == 202 {
			return a["request_id"].(string), ""
		}
		return "", words(a["code"], a["field"], a["message"])
	}
	first, no := sends(object{"mobile": "0911000001"})
	if no != "" {
		t.Fatalf("the first phone hears %q", no)
	}
	second, _ := sends(object{"classification": "Regular"})
	if code, a := l.manager.answer(first, "approve", ""); code != 200 {
		t.Fatalf("the first: %v", a)
	}
	if code, a := l.manager.answer(second, "approve", ""); code == 200 || a["code"] != "changed_meanwhile" {
		t.Errorf("the second would undo the first: %d %v", code, a)
	}
	// It is still there, with what the officer wrote.
	if r := l.manager.read("/requests/" + second); !strings.Contains(string(jsonOf(t, r)), "Regular") {
		t.Errorf("the second one is lost: %v", r)
	}
	if _, no := sends(object{"classification": "Regular"}); !strings.HasPrefix(no, "changed_meanwhile") {
		t.Errorf("the phone hears %q", no)
	}
	same["version"] = x.version(x.marta)
	delete(same, "mobile") // the value of the office stays
	third, no := sends(object{"classification": "Regular"})
	if code, a := l.manager.answer(third, "approve", ""); code != 200 {
		t.Errorf("sent again: %v %v", no, a)
	}
}

// fieldSamples gives the browser tests an officer with clients, loans and a
// group. The browser plays the phone.
func (s tester) fieldSamples(l lent) {
	s.t.Helper()
	l.officer, l.manager, l.employee = s.staffOf(l.bole, "field")
	members := []any{}
	for _, name := range []string{"Meaza", "Tigist", "Yodit", "Zewdu", "Kidane"} {
		client, account := l.saver(name)
		s.does("/clients/"+client+"/staff", object{"version": s.version(client), "staff_id": l.employee}, "")
		if name == "Meaza" || name == "Tigist" {
			id := l.ready(client, "10000", object{"members": []object{{"client_id": client, "amount": "10000", "income": "400000"}}})
			l.paysOut(id, client, account, nil, "")
		}
		members = append(members, client)
	}
	l.officer.group(l.bole, "Abay traders", members, object{"staff_id": l.employee, "schedule": object{"starts_on": "2026-12-24", "time": "09:00", "repeats": "week", "every": 1, "place": "At the market"}})
}
