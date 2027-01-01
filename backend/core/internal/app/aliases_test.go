package app

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/inside"
)

// alias is a form for a new alias.
func alias(client, kind, value string, accounts ...string) object {
	o := object{"version": 0, "client_id": client, "kind": kind, "accounts": accounts, "wide": false}
	if value != "" {
		o["value"] = value
	}
	return o
}

func (s tester) aliased(form object, expected string) string {
	s.t.Helper()
	id := newID()
	s.put("/aliases/"+id, form, expected)
	return id
}

func (s tester) aliasState(id string) string {
	s.t.Helper()
	a := s.read("/aliases/" + id)["alias"].(object)
	return words(a["state"], a["proved"])
}

func (s tester) proves(id string) {
	s.t.Helper()
	sent := s.does("/aliases/"+id+"/code", nil, "")
	s.does("/aliases/"+id+"/proof", object{"code": "000000"}, "code_wrong")
	s.does("/aliases/"+id+"/proof", object{"code": sent["test_code"]}, "")
}

func (s tester) aliasRule(change object) {
	s.t.Helper()
	s.put("/alias-rule", with(s.read("/alias-rule"), change), "")
}

func kindsOf(rule object, kind string, change object) []any {
	var out []any
	for _, k := range rule["kinds"].([]any) {
		if k.(object)["kind"] == kind {
			k = with(k.(object), change)
		}
		out = append(out, k)
	}
	return out
}

// A21.5: an alias that is too short, too long, forbidden or used is refused
// with a reason.
func TestAliasRules(t *testing.T) {
	x := withServed(t)
	for value, no := range map[string]string{"abel": "alias_length", "a.very.long.name.for.one": "alias_length", "marta_of": "alias_signs", "мarta1": "alias_signs", "marta..of": "alias_signs", ".marta": "alias_signs", "9marta": "alias_signs",
		"bank.marta": "alias_forbidden", "b.a.n.k.1": "alias_forbidden", "": "field_missing"} {
		x.aliased(with(alias(x.marta, "name", value, x.savings), object{"value": value}), no)
	}
	first := x.aliased(alias(x.marta, "name", " Marta.Of ", x.savings), "")
	if a := x.read("/aliases/" + first); words(a["alias"].(object)["shown"], a["alias"].(object)["state"]) != "marta.of active" || len(a["steps"].([]any)) != 1 {
		t.Errorf("a chosen name: %v", a)
	}
	x.aliased(alias(x.yonas, "name", "marta.of", x.other), "alias_used")
	x.aliased(alias(x.marta, "name", "martaof", x.other), "account_not_own")
	x.aliased(alias(x.marta, "email", "marta@example.com", x.savings), "alias_kind_off")
	x.aliased(alias(x.marta, "merchant", "123456", x.savings), "alias_company")
	x.aliased(alias(x.marta, "phone", "12", x.savings), "phone_form")
	x.aliased(alias(x.marta, "national_id", "AB 1", x.savings), "alias_kind_off")
	x.aliasRule(object{"kinds": kindsOf(x.read("/alias-rule"), "name", object{"most": 1})})
	x.aliased(alias(x.marta, "name", "marta.two", x.savings), "alias_most")
	// Given back, it rests before somebody else gets it.
	x.does("/aliases/"+first+"/state", object{"version": 1, "state": "deleted", "reason": "The client wants another name"}, "")
	x.does("/aliases/"+first+"/state", object{"version": 2, "state": "active", "reason": "No, back"}, "alias_gone")
	x.aliased(alias(x.yonas, "name", "marta.of", x.other), "alias_rests")
	x.aliased(alias(x.marta, "name", "marta.of", x.savings), "")
	x.aliased(alias(x.yonas, "qr", "", x.other), "")
	x.aliased(alias(x.yonas, "qr", "", x.other), "alias_qr_there")
	// Words count also in another form.
	rule := x.read("/alias-rule")
	x.put("/alias-rule", with(rule, object{"shortest": 12, "longest": 8}), "field_wrong")
	x.aliasRule(object{"forbidden": []string{"Yo nas", "bank"}})
	x.aliased(alias(x.yonas, "name", "y.onas1", x.other), "alias_forbidden")
	if found := x.items("/aliases?text=marta.o"); len(found) != 1 {
		t.Errorf("found by its beginning: %v", found)
	}
	if found := x.items("/aliases?client=" + x.yonas); len(found) != 1 || found[0].(object)["kind"] != "qr" {
		t.Errorf("of one client: %v", found)
	}
}

// A21.6: a phone works after its proof, is paused when the phone number of the
// client changes, and the account can change.
func TestPhoneAlias(t *testing.T) {
	x := withServed(t)
	x.aliasRule(object{"kinds": kindsOf(x.read("/alias-rule"), "email", object{"allowed": true})})
	phone := "09" + name4("Marta")
	search := object{"value": phone, "currency": "ETB"}
	id := x.aliased(alias(x.marta, "phone", phone, x.savings), "")
	if got := x.aliasState(id); got != "waiting false" {
		t.Errorf("before the proof: %s", got)
	}
	x.abel.does("/alias-search", search, "alias_unknown")
	// Whoever did not prove it keeps nobody away.
	x.aliased(alias(x.yonas, "phone", phone, x.other), "")
	x.proves(id)
	x.does("/aliases/"+id+"/code", nil, "alias_not_waiting")
	mail := x.aliased(alias(x.marta, "email", "Marta@Example.com", x.savings), "")
	if shown := x.read("/aliases/" + mail)["alias"].(object)["shown"]; shown != "m•••@example.com" {
		t.Errorf("an email is shown as %v", shown)
	}
	x.proves(mail)

	// A21.7: the sender sees a part of the name and no account.
	found := x.abel.does("/alias-search", search, "")
	if text := fmt.Sprint(found); found["name"] != "Marta O••• M•••" || strings.Contains(text, x.read("/accounts/" + x.savings)["account"].(object)["number"].(string)) || strings.Contains(text, x.savings) {
		t.Errorf("a search gives %v", found)
	}
	paid := x.abel.does("/counter/transfers", object{"account_id": x.other, "alias_id": found["id"], "amount": "250", "seen": true}, "")
	if p := x.read("/counter/payments/" + paid["id"].(string)); p["through"] != x.read("/aliases/" + id)["alias"].(object)["shown"].(string)+", Marta O••• M•••" {
		t.Errorf("the receipt names %v", p["through"])
	}
	if got := words(x.read("/accounts/" + x.savings)["account"].(object)["balance"]); got != "100250.00" {
		t.Errorf("the account has %s", got)
	}
	x.abel.does("/counter/transfers", object{"account_id": x.other, "amount": "250", "seen": true}, "field_missing")
	x.hana.does("/counter/transfers", object{"account_id": x.other, "alias_id": found["id"], "amount": "250", "seen": true}, "alias_search_old")

	// Another account at any time, but not all day long.
	second := x.opens(x.marta, x.product, nil, "")
	x.deposits(second, "100", nil, "")
	version, _ := strconv.Atoi(words(x.read("/aliases/" + id)["alias"].(object)["version"]))
	for n, to := range []string{second, x.savings, second} {
		x.put("/aliases/"+id, with(alias(x.marta, "phone", "", to), object{"version": version + n}), "")
	}
	x.put("/aliases/"+id, with(alias(x.marta, "phone", "", x.savings), object{"version": version + 3}), "alias_changes")
	x.abel.does("/counter/transfers", object{"account_id": x.other, "alias_id": found["id"], "amount": "250", "seen": true}, "alias_search_old")

	// The phone number of the client changes.
	form := person(x.bole, "Marta", "Of Marta", "0911777777", nil)["client"].(object)
	x.put("/clients/"+x.marta, with(form, object{"version": x.version(x.marta)}), "")
	if got := x.aliasState(id) + " " + x.aliasState(mail); got != "paused false paused true" {
		t.Errorf("after another phone number: %s", got)
	}
	x.abel.does("/alias-search", search, "alias_unknown")
	a := x.read("/aliases/" + id)["alias"].(object)
	x.does("/aliases/"+id+"/state", object{"version": a["version"], "state": "active", "reason": "The client came with the ID"}, "")
	if got := x.aliasState(id); got != "waiting false" {
		t.Errorf("an old phone needs its proof again: %s", got)
	}

	// Searches have an end.
	x.aliasRule(object{"searches_staff": 2})
	x.hana.does("/alias-search", search, "alias_unknown")
	x.hana.does("/alias-search", search, "alias_unknown")
	x.hana.does("/alias-search", search, "alias_searches")
}

// A21.4: money for an extra number enters the real account with who paid.
func TestExtraNumbers(t *testing.T) {
	x := withSending(t)
	in := withArriving(x)
	company := x.registers(object{"client": object{"version": 0, "office_id": x.bole, "mobile": "0911223366", "company": object{"name": "Ayele School", "legal_form": "Partnership", "business_line": "Trade"},
		"addresses": []any{object{"type": "business", "current": true, "city": "Addis Ababa"}}, "owners": []any{object{"id": newID(), "name": "Marta Ayele", "share": "100", "controls": true, "client_id": x.marta}}},
		"papers": attached(x.paper("identity", object{"type": "Tax number", "number": "T-1"}))})
	account := x.opens(company, x.product, nil, "")
	x.deposits(account, "100", nil, "")
	path := "/accounts/" + account + "/extra-numbers"
	x.does("/accounts/"+x.savings+"/extra-numbers", object{"payers": []object{{"payer": "S-1"}}}, "extra_company")
	x.does(path, object{"payers": []object{{"payer": "S-1"}, {"payer": "s-1"}}}, "payer_twice")
	x.does(path, object{"payers": []object{{"payer": "S-1", "name": "Hanna Ayele"}, {"payer": "S-2"}}}, "")
	x.does(path, object{"payers": []object{{"payer": "S-3"}, {"payer": "S-2"}}}, "payer_there")
	list := x.items(path)
	if len(list) != 2 {
		t.Fatalf("extra numbers: %v", list)
	}
	first, second := list[0].(object)["number"].(string), list[1].(object)["number"].(string)

	// At the counter, and from another bank.
	found := x.abel.does("/alias-search", object{"value": first, "currency": "ETB"}, "")
	if words(found["name"], found["payer"]) != "Ayele School S-1, Hanna Ayele" {
		t.Errorf("found: %v", found)
	}
	paid := x.abel.does("/counter/deposits", object{"alias_id": found["id"], "amount": "500", "note": "Term 1"}, "")
	if _, no := in.brings("FIRST", "A-1", "300", func(a *inside.PartnerArrival) { a.Number = second }); no != "" {
		t.Errorf("money from another bank: %s", no)
	}
	if got := words(x.read("/accounts/" + account)["account"].(object)["balance"]); got != "900.00" {
		t.Errorf("the account has %s", got)
	}
	notes := fmt.Sprint(x.items("/accounts/" + account + "/movements"))
	if !strings.Contains(notes, "S-1, Hanna Ayele: Term 1") || !strings.Contains(notes, "S-2: Rent") {
		t.Errorf("the statement says %s", notes)
	}
	if a := x.items("/partner-arrivals?account=" + account)[0].(object); a["payer"] != "S-2" {
		t.Errorf("who paid from outside: %v", a)
	}
	sums := func() (out []string) {
		for _, n := range x.items(path) {
			out = append(out, words(n.(object)["payer"], n.(object)["times"], n.(object)["paid"]))
		}
		return out
	}
	if got := strings.Join(sums(), ", "); got != "S-1 1 500.00, S-2 1 300.00" {
		t.Errorf("sums: %s", got)
	}
	x.abel.does("/counter/payments/"+paid["id"].(string)+"/undoing", object{"reason": "Wrong amount"}, "")
	if got := strings.Join(sums(), ", "); got != "S-1 0 0.00, S-2 1 300.00" {
		t.Errorf("sums after it was taken back: %s", got)
	}
	// A number that is off takes nothing.
	x.put("/extra-numbers/"+list[1].(object)["id"].(string), object{"version": 1, "active": false, "name": "Left"}, "")
	if _, no := in.brings("FIRST", "A-2", "300", func(a *inside.PartnerArrival) { a.Number = second }); no != "account_unknown" {
		t.Errorf("money to a number that is off: %s", no)
	}
}

// A21.8: the national list hears of an alias only with the yes of the client,
// and a removed one stops there too.
func TestNationalList(t *testing.T) {
	x := withSending(t)
	var services []object
	for _, name := range []string{"alias_find", "alias_add", "alias_change", "alias_remove", "alias_move"} {
		services = append(services, service(name, "none", nil))
	}
	x.aliasRule(object{"kinds": kindsOf(x.read("/alias-rule"), "name", object{"wide": true})})
	rule := x.read("/alias-rule")
	x.put("/alias-rule", with(rule, object{"partner_id": x.partner}), "partner_no_aliases")
	list := x.newPartner("LIST", object{}, append(services, x.status)...)
	x.aliasRule(object{"partner_id": list})
	tell := func() {
		t.Helper()
		x.sql(`UPDATE aliases.listed SET next_at = now() WHERE next_at IS NOT NULL`)
		if _, err := x.app.payments.TellList(ctx, x.in()); err != nil {
			t.Fatal(err)
		}
	}
	heard := func() (out string) {
		for _, name := range []string{"add", "change", "remove", "move"} {
			out += words(len(x.program.at("LIST", "alias_"+name))) + " "
		}
		return strings.TrimSpace(out)
	}
	state := func(id string) string {
		return words(x.read("/aliases/" + id)["alias"].(object)["listed"].(object)["state"])
	}

	id := x.aliased(alias(x.marta, "name", "marta.of", x.savings), "")
	tell()
	if got := heard(); got != "0 0 0 0" {
		t.Errorf("without a yes the list heard %s", got)
	}
	x.put("/aliases/"+id, with(alias(x.marta, "name", "", x.savings), object{"version": 1, "wide": true}), "")
	if got := state(id); got != "waiting" {
		t.Errorf("before the list is told: %s", got)
	}
	// Without an answer it is told again.
	x.program.answer(says(inside.ResultUnknown))
	tell()
	x.program.answer(says(inside.ResultPaid))
	tell()
	if got := heard() + " " + state(id); got != "2 0 0 0 listed" {
		t.Errorf("the list heard %s", got)
	}
	if c := x.program.at("LIST", "alias_add")[1]; words(c.Values["to_alias"], c.Values["alias_kind"], c.Values["to_name"]) != "marta.of name Marta Of Marta" || c.Values["to_number"] != x.read("/accounts/" + x.savings)["account"].(object)["number"] {
		t.Errorf("it heard %v", c.Values)
	}
	second := x.opens(x.marta, x.product, nil, "")
	x.deposits(second, "100", nil, "")
	x.put("/aliases/"+id, with(alias(x.marta, "name", "", second), object{"version": 2, "wide": true}), "")
	tell()
	x.does("/aliases/"+id+"/state", object{"version": 3, "state": "paused", "reason": "Lost the phone"}, "")
	tell()
	if got := heard() + " " + state(id); got != "2 1 1 0 off" {
		t.Errorf("after another account and a pause: %s", got)
	}
	x.does("/aliases/"+id+"/state", object{"version": 4, "state": "active", "reason": "Found the phone"}, "")
	// Another institution has it, so the client has to want it.
	x.program.answer(says(inside.ResultFailed))
	tell()
	if got := state(id); got != "problem" {
		t.Errorf("somebody else has it: %s", got)
	}
	x.program.answer(says(inside.ResultPaid))
	x.does("/aliases/"+id+"/listing", object{"version": 5, "move": true}, "")
	tell()
	if got := heard() + " " + state(id); got != "3 1 1 1 listed" {
		t.Errorf("moved here: %s", got)
	}
	if got := x.read("/alias-list"); words(got["listed"], got["waiting"], got["problems"]) != "1 0 0" {
		t.Errorf("the page of the list: %v", got)
	}

	// Each day it is compared, and what the client took elsewhere is left alone.
	x.program.answer(func(c inside.PartnerCall) inside.PartnerResult {
		r := plays(c, inside.ResultPaid)
		if c.Service.Service == "alias_find" {
			r.Found["number"], r.Found["bank"], r.Found["name"] = theirNumber, "AWINETAA", "Dawit Bekele"
		}
		return r
	})
	x.sql(`UPDATE aliases.listed SET told_at = now() - interval '2 days'`)
	if _, err := x.app.payments.CompareList(ctx, x.in()); err != nil {
		t.Fatal(err)
	}
	if a := x.read("/aliases/" + id)["alias"].(object); words(a["wide"], a["state"]) != "false active" {
		t.Errorf("after it went elsewhere: %v", a)
	}
	tell()
	if got := heard(); got != "3 1 1 1" {
		t.Errorf("the list heard of it again: %s", got)
	}

	// An alias of another bank is paid through a partner.
	x.loads(x.partner, "50000", "T-1", "")
	found := x.abel.does("/alias-search", object{"value": "0911000000", "currency": "ETB"}, "")
	if words(found["name"], found["here"], found["bank"].(object)["name"]) != "Dawit B••• false Awash Bank" || strings.Contains(fmt.Sprint(found), theirNumber) {
		t.Errorf("found outside: %v", found)
	}
	q := x.abel.does("/partner-payments/quotes", object{"account_id": x.savings, "alias_id": found["id"], "amount": "100"}, "")
	paid := x.abel.does("/partner-payments", object{"account_id": x.savings, "alias_id": found["id"], "amount": "100", "total": q["cost"].(object)["total"], "seen": true}, "")
	x.work()
	p := x.read("/partner-payments/" + paid["id"].(string))
	if words(p["state"], p["alias"], p["name"]) != "paid +••••••••0000 Dawit B•••" {
		t.Errorf("the payment: %v", p)
	}
	if c := x.program.at("FIRST", "send"); c[len(c)-1].Values["to_number"] != theirNumber {
		t.Errorf("it went to %v", c[len(c)-1].Values)
	}
	// Nothing leaves when the client takes the yes back: it is gone there first.
	x.does("/aliases/"+id+"/state", object{"version": x.read("/aliases/" + id)["alias"].(object)["version"], "state": "deleted", "reason": "No need any more"}, "")
	tell()
	if got := heard(); got != "3 1 1 1" {
		t.Errorf("a deleted alias that the list does not have: %s", got)
	}
}

// What a client does in the app: own aliases, and names that only the client
// sees (A21.6, A21.9).
func TestAliasesInTheApp(t *testing.T) {
	x := withPhones(t)
	h := x.uses()
	account := uuid.MustParse(x.savings)
	id := uuid.Must(uuid.NewV7())
	save := func(in inside.OwnAlias) string {
		in.Token, in.ID, in.Accounts = h.token, id, []uuid.UUID{account}
		_, no := asks[inside.PhoneDone](x, "/aliases/save", in)
		return no
	}
	if no := save(inside.OwnAlias{PIN: "111222", Kind: "name", Value: "marta.of"}); no == "" {
		t.Error("an alias without the right PIN")
	}
	if no := save(inside.OwnAlias{PIN: martasPIN, Kind: "phone", Value: "09" + name4("Marta")}); no != "" {
		t.Errorf("a phone alias: %s", no)
	}
	sent, no := asks[coreapi.AliasCodeSent](x, "/aliases/code", inside.OwnAliasStep{Token: h.token, ID: id})
	if no != "" {
		t.Fatalf("the code: %s", no)
	}
	if _, no := asks[inside.PhoneDone](x, "/aliases/proof", inside.OwnAliasStep{Token: h.token, ID: id, Code: *sent.TestCode}); no != "" {
		t.Errorf("the proof: %s", no)
	}
	mine, _ := asks[coreapi.AliasList](x, "/aliases", inside.PhoneToken{Token: h.token})
	if len(mine.Items) != 1 || mine.Items[0].State != coreapi.AliasActive {
		t.Fatalf("my aliases: %v", mine)
	}
	found, no := asks[coreapi.AliasFound](x, "/aliases/search", inside.OwnSearch{Token: h.token, Value: "09" + name4("Marta"), Currency: "ETB"})
	if no != "" || found.Name != "Marta O••• M•••" {
		t.Errorf("a search in the app: %v %s", found, no)
	}
	// Of somebody else it is as if it were not there.
	other := x.people(x.bole, "Yonas")[0].(string)
	theirs := x.opens(other, x.product, nil, "")
	x.deposits(theirs, "100", nil, "")
	foreign := x.aliased(alias(other, "name", "yonas.of", theirs), "")
	if _, no := asks[inside.PhoneDone](x, "/aliases/state", inside.OwnAliasStep{Token: h.token, ID: uuid.MustParse(foreign), Version: 1, State: "paused"}); no != "not_found" {
		t.Errorf("the alias of somebody else: %s", no)
	}
	if _, no := asks[inside.PhoneDone](x, "/aliases/state", inside.OwnAliasStep{Token: h.token, ID: id, Version: mine.Items[0].Version, State: "deleted"}); no != "" {
		t.Errorf("deleting: %s", no)
	}

	if _, no := asks[inside.PhoneDone](x, "/names/account", inside.OwnName{Token: h.token, Account: account, Name: "House money"}); no != "" {
		t.Errorf("a name for an account: %s", no)
	}
	if _, no := asks[inside.PhoneDone](x, "/names/account", inside.OwnName{Token: h.token, Account: uuid.MustParse(theirs), Name: "Mine"}); no != "not_found" {
		t.Errorf("a name for the account of somebody else: %s", no)
	}
	for _, name := range []string{"Brother", "Big brother"} { // the same receiver gets the new name
		if _, no := asks[inside.PhoneDone](x, "/names/receiver", inside.OwnReceiver{Token: h.token, Receiver: inside.Receiver{Name: name, Alias: "yonas.of", Shown: "Yonas O•••"}}); no != "" {
			t.Errorf("a receiver: %s", no)
		}
	}
	names, no := asks[inside.OwnNames](x, "/names", inside.PhoneToken{Token: h.token})
	if no != "" || names.Accounts[account] != "House money" || len(names.Receivers) != 1 || names.Receivers[0].Name != "Big brother" || names.Receivers[0].Alias != "yonas.of" {
		t.Errorf("my names: %v %s", names, no)
	}
	// Nobody else reads them: not in the trail and not in the database.
	var seen int
	if err := x.in().Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM platform.audit_line l WHERE l::text LIKE '%House money%' OR l::text LIKE '%ig brother%') + (SELECT count(*) FROM aliases.receiver r WHERE r::text LIKE '%rother%')`).Scan(&seen); err != nil || seen != 0 {
		t.Errorf("private names are read elsewhere: %d %v", seen, err)
	}
	if _, no := asks[inside.PhoneDone](x, "/names/receiver", inside.OwnReceiver{Token: h.token, Remove: true, Receiver: inside.Receiver{ID: names.Receivers[0].ID}}); no != "" {
		t.Errorf("taking a receiver out: %s", no)
	}
}
