package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// settingsOf are settings of a switch to which clients can send and which pays in.
func (s tester) settingsOf() object {
	accounts := []object{}
	for _, x := range [][2]string{{"clearing_out", "22310"}, {"clearing_in", "10320"}, {"with_partner", "10310"}, {"bank", "10200"}, {"fee_income", "41200"}, {"tax_to_pay", "22900"}, {"commission_cost", "54300"}, {"partner_to_pay", "22330"}, {"differences", "19900"}} {
		accounts = append(accounts, object{"name": x[0], "account_id": s.account(x[1])})
	}
	return object{
		"connection": object{"type": "json", "joined": "sponsor", "sponsor": "Awash Bank", "test_address": "https://test.switch.example/v1", "live_address": "https://live.switch.example/v1", "sign_in": "oauth2", "token_path": "/token", "wait_seconds": 30, "check_tries": 2, "allowed_addresses": []string{"196.188.0.0/24"}, "signed": true},
		"services": []object{
			service("name_check", "none", nil),
			service("send", "debit", []string{"app", "web", "teller"}),
			service("receive", "credit", nil),
		},
		"money":  object{"currency": "ETB", "out": "with_partner", "in": "net", "largest_open": "5000000", "settle_at": []string{"12:00", "16:00"}, "warn_at": "400000", "load_at": "200000", "stop_at": "50000", "accounts": accounts},
		"limits": object{"least": "1", "most": "50000", "client_day": "100000", "partner_day": "5000000", "from": "00:00", "until": "23:59", "last_time": "16:00", "stop_after": 10},
		"fees":   object{"steps": []object{{"until": "1000", "client": "5", "partner": "2"}, {"until": "50000", "client": "10", "partner": "4"}}, "payer": "sender", "if_failed": "give_back", "tax_percent": "15", "commission_percent": "0", "commission_kept": false},
		"access": object{"may": []string{"send", "status"}, "requests_a_minute": 60},
	}
}

func service(name, direction string, channels []string) object {
	if channels == nil {
		channels = []string{}
	}
	return object{"service": name, "on": true, "direction": direction, "channels": channels, "method": "POST", "path": "/payments/{reference}",
		"fields":  []object{{"ours": "amount", "theirs": "payment.amount", "change": "decimals"}, {"fixed": "BINAS", "theirs": "payment.sender"}},
		"reads":   []object{{"what": "code", "theirs": "status.code"}},
		"answers": []object{{"theirs": "00", "result": "paid"}, {"theirs": "14", "result": "failed", "why": "The account does not exist"}}}
}

// partOf changes one part of the settings.
func partOf(settings object, part string, change object) object {
	return with(settings, object{part: with(settings[part].(object), change)})
}

// A partner is written down with its settings. What can never work is refused,
// and old settings stay (A19.1, A19.2, A19.19).
func TestPartners(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	id := newID()
	path := "/partners/" + id
	form := object{"version": 0, "code": "SWITCH", "name": "EthSwitch", "type": "national_switch", "country": "ET", "contact_technical": "help desk, 0110000000", "contact_money": "money desk, 0110000001"}
	s.put(path, with(form, object{"country": "XX"}), "country_unknown")
	s.put(path, with(form, object{"contract_from": "2026-12-01", "contract_until": "2026-11-01"}), "contract_order")
	s.put(path, form, "")
	s.put("/partners/"+newID(), with(form, object{"name": "Other"}), "partner_code_used")
	s.put("/partners/"+newID(), with(form, object{"code": "OTHER", "name": "ethswitch"}), "name_used")
	s.put(path, with(form, object{"version": 1, "code": "OTHER"}), "partner_code_fixed")
	s.put(path, with(form, object{"version": 3}), "changed_meanwhile")
	s.expect("still missing", words(s.read(path)["missing"]), "[contract settings]")
	s.put(path, with(form, object{"version": 1, "contract_from": "2026-12-01", "contract_until": "2028-11-30"}), "")

	good := s.settingsOf()
	send := func(number int, settings object, expected string) {
		t.Helper()
		s.does(path+"/settings", object{"number": number, "note": "As in the contract", "settings": settings}, expected)
	}
	changed := func(n int, change object) object {
		list := append([]object{}, good["services"].([]object)...)
		list[n] = with(list[n], change)
		return with(good, object{"services": list})
	}
	accounts := good["money"].(object)["accounts"].([]object)
	for _, x := range []struct {
		expected string
		settings object
	}{
		{"address_form", partOf(good, "connection", object{"test_address": "http://test.switch.example"})},
		{"address_form", partOf(good, "connection", object{"live_address": "https://me:secret@live.switch.example"})},
		{"address_form", partOf(good, "connection", object{"type": "iso8583"})},
		{"address_form", partOf(good, "connection", object{"type": "files"})},
		{"address_twice", partOf(good, "connection", object{"live_address": "https://test.switch.example/v1"})},
		{"field_missing", partOf(good, "connection", object{"sponsor": " "})},
		{"field_missing", partOf(good, "connection", object{"token_path": ""})},
		{"value_wrong", partOf(good, "connection", object{"allowed_addresses": []string{"0.0.0.0/0"}})},
		{"service_twice", changed(0, object{"service": "send", "direction": "debit", "channels": []string{"app"}})},
		{"direction_wrong", changed(1, object{"direction": "credit"})},
		{"direction_wrong", changed(0, object{"direction": "debit"})},
		{"field_missing", changed(1, object{"channels": []string{}})},
		{"value_wrong", changed(1, object{"path": "/pay/../admin"})},
		{"value_wrong", changed(1, object{"path": "/pay/{password}"})},
		{"value_wrong", changed(1, object{"method": "DELETE"})},
		{"value_wrong", changed(1, object{"fields": []object{{"theirs": "a"}}})},
		{"field_twice", changed(1, object{"fields": []object{{"theirs": "a", "ours": "amount"}, {"theirs": "a", "ours": "fee"}}})},
		{"secret_in_settings", changed(1, object{"fields": []object{{"theirs": "head.api_key", "fixed": "abc"}}})},
		{"answer_twice", changed(1, object{"answers": []object{{"theirs": "00", "result": "paid"}, {"theirs": "00", "result": "failed"}}})},
		{"field_missing", changed(1, object{"service": "bill"})},
		{"currency_not_active", partOf(good, "money", object{"currency": "USD"})},
		{"levels_order", partOf(good, "money", object{"warn_at": "100"})},
		{"field_missing", partOf(good, "money", object{"settle_at": []string{}})},
		{"use_kind", partOf(good, "money", object{"accounts": []object{{"name": "clearing_out", "account_id": s.account("10200")}}})},
		{"use_kind", partOf(good, "money", object{"accounts": []object{{"name": "bank", "account_id": newID()}}})},
		{"use_twice", partOf(good, "money", object{"accounts": append([]object{{"name": "partner_deposit", "account_id": s.account("22310")}}, accounts...)})},
		{"value_wrong", partOf(good, "limits", object{"least": "0"})},
		{"value_wrong", partOf(good, "limits", object{"most": "1.234"})},
		{"limits_order", partOf(good, "limits", object{"client_day": "49999"})},
		{"limits_order", partOf(good, "limits", object{"partner_day": "99999"})},
		{"hours_order", partOf(good, "limits", object{"from": "08:00", "until": "07:00"})},
		{"hours_order", partOf(good, "limits", object{"until": "15:00"})},
		{"fee_steps_order", partOf(good, "fees", object{"steps": []object{{"until": "1000", "client": "5", "partner": "0"}, {"until": "1000", "client": "5", "partner": "0"}}})},
	} {
		send(0, x.settings, x.expected)
	}
	s.does("/partners/"+newID()+"/settings", object{"number": 0, "note": "x", "settings": good}, "not_found")

	// What is only not there yet is allowed, and the page says what it is.
	send(0, partOf(good, "money", object{"accounts": accounts[1:]}), "")
	s.expect("still missing", words(s.read(path)["missing"]), "[accounts]")
	send(0, good, "changed_meanwhile")
	send(1, good, "")
	full := s.read(path)
	s.expect("nothing missing", words(full["missing"], full["settings_number"]), "[] 2")
	p := s.items("/partners")[0].(object)
	s.expect("in the list", words(p["code"], p["state"], p["direction"], p["connection"], p["currency"], p["out"], p["in"], p["settings"]), "SWITCH set_up both json ETB with_partner net 2")

	// Settings for a later day count from then on. The old ones can be read.
	later := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	s.does(path+"/settings", object{"number": 2, "note": "Higher limit from Monday", "starts_at": later, "settings": partOf(good, "limits", object{"most": "60000"})}, "")
	full = s.read(path)
	now := ""
	for _, v := range full["versions"].([]any) {
		now += fmt.Sprint(v.(object)["number"], " ", v.(object)["now"], "; ")
	}
	s.expect("versions", now, "3 false; 2 true; 1 false; ")
	s.expect("the newest", words(full["settings"].(object)["limits"].(object)["most"]), "60000")
	s.expect("the second", words(s.read(path + "?settings=2")["settings"].(object)["limits"].(object)["most"]), "50000")
	s.does(path+"/settings", object{"number": 3, "note": "Back to version 1", "settings": s.read(path + "?settings=1")["settings"].(object)}, "")
	s.expect("back again", words(s.read(path)["missing"]), "[accounts]")

	// A biller: the client sees a number and an amount.
	biller := "/partners/" + newID()
	s.put(biller, with(form, object{"code": "WATER", "name": "Water company", "type": "biller"}), "")
	bills := object{"arrives": "live", "number_name": "Meter number", "number_least": 8, "number_most": 10, "number_signs": "digits", "check_digit": "none", "amount": "exact", "late": "accept", "again_hours": 24, "proof": "reference"}
	water := with(changed(1, object{"service": "bill"}), object{"bills": bills})
	s.does(biller+"/settings", object{"number": 0, "note": "x", "settings": water}, "value_wrong") // nobody says how much
	water["services"].([]object)[0]["reads"] = []object{{"what": "amount", "theirs": "bill.open"}}
	s.does(biller+"/settings", object{"number": 0, "note": "x", "settings": partOf(water, "fees", object{"commission_percent": "1", "commission_kept": true})}, "value_wrong")
	for expected, change := range map[string]object{"value_wrong": {"arrives": "none"}, "field_missing": {"late": "charge"}, "limits_order": {"least": "10", "most": "5"}} {
		s.does(biller+"/settings", object{"number": 0, "note": "x", "settings": with(water, object{"bills": with(bills, change)})}, expected)
	}
	s.does(biller+"/settings", object{"number": 0, "note": "First", "settings": water}, "")

	// A second person looks, and everybody sees that it waits.
	request := s.waits("PUT", path, with(form, object{"version": 2, "name": "EthSwitch Share Company"}))
	if w := s.read(path)["partner"].(object)["waits"]; w == nil || w.(object)["request_id"] != request {
		t.Errorf("waiting: %v", w)
	}
	if got := len(s.items("/audit-trail?record=partners.settings")); got < 4 {
		t.Errorf("lines in the audit trail: %d", got)
	}
	if s.read(biller)["partner"].(object)["direction"] != "both" {
		t.Error("the biller pays in and out")
	}
}

// Banks and wallets that clients can pay to, and which partner reaches them
// (A19.20).
func TestBanksAndChoices(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	first, second := newID(), newID()
	for id, name := range map[string]string{first: "EthSwitch", second: "Mobile money"} {
		s.put("/partners/"+id, object{"version": 0, "code": "P" + fmt.Sprint(len(name)), "name": name, "type": "other", "country": "ET", "contact_technical": "x", "contact_money": "x"}, "")
	}
	bank := newID()
	form := object{"version": 0, "name": "Awash Bank", "short_name": "Awash", "kind": "bank", "code": "AWINETAA", "country": "ET", "number_least": 14, "number_most": 14, "number_signs": "digits", "check_digit": "none", "alias": false, "active": true}
	s.put("/banks/"+bank, with(form, object{"number_most": 13}), "value_wrong")
	s.put("/banks/"+bank, with(form, object{"number_signs": "letters_and_digits", "check_digit": "luhn"}), "value_wrong")
	s.put("/banks/"+bank, with(form, object{"partner_id": newID()}), "partner_unknown")
	s.put("/banks/"+bank, form, "")
	s.put("/banks/"+newID(), with(form, object{"name": "Other"}), "partner_code_used")
	s.put("/banks/"+newID(), with(form, object{"code": "OTHER"}), "name_used")
	s.put("/banks/"+bank, with(form, object{"version": 1, "partner_id": first}), "")
	b := s.items("/banks")[0].(object)
	s.expect("the bank", words(b["code"], b["partner"].(object)["name"], b["version"]), "AWINETAA EthSwitch 2")

	s.expect("no choice yet", words(s.read("/partner-choices")["items"], s.read("/partner-choices")["version"]), "[] 0")
	line := object{"service": "send", "to": "banks", "up_to": "50000", "first": first, "second": second}
	choose := func(version int, expected string, lines ...object) {
		t.Helper()
		s.put("/partner-choices", object{"version": version, "items": lines}, expected)
	}
	choose(0, "partner_twice", with(line, object{"second": first}))
	choose(0, "partner_unknown", with(line, object{"first": newID()}))
	choose(0, "value_wrong", with(line, object{"to": "one"}))
	choose(0, "bank_unknown", with(line, object{"to": "one", "bank_id": newID()}))
	choose(0, "value_wrong", with(line, object{"above": "50000"}))
	choose(0, "choice_twice", line, with(line, object{"above": "40000", "up_to": "60000"}))
	choose(0, "", line, object{"service": "send", "to": "banks", "above": "50000", "first": second}, with(line, object{"to": "one", "bank_id": bank}))
	choose(0, "changed_meanwhile", line)
	choose(1, "", line)
	s.expect("the list", words(s.read("/partner-choices")["version"], len(s.items("/partner-choices"))), "2 1")
}

// The live system plays no partner itself.
func TestNoPlayedPartnerLive(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	id := newID()
	s.put("/partners/"+id, object{"version": 0, "code": "PLAY", "name": "Played", "type": "other", "country": "ET", "contact_technical": "x", "contact_money": "x"}, "")
	settings := partOf(s.settingsOf(), "connection", object{"type": "simulator"})
	body := object{"number": 0, "note": "Try it", "settings": settings}
	s.app.cfg.Environment = "live"
	s.does("/partners/"+id+"/settings", body, "simulator_live")
	s.app.cfg.Environment = "test"
	s.does("/partners/"+id+"/settings", body, "")
	s.expect("no address needed", words(s.read("/partners/" + id)["missing"]), "[contract]")
}

// A partner that takes and leaves files (A19.1), and settings that go from one
// system to another without keys and with the ledger accounts there.
func TestPartnerWithFilesAndCopies(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	path := "/partners/" + newID()
	s.put(path, object{"version": 0, "code": "FILES", "name": "Bank with files", "type": "bank", "country": "ET", "contact_technical": "x", "contact_money": "x", "contract_from": "2026-12-01", "contract_until": "2028-11-30"}, "")
	const hostKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
	send := with(service("send", "debit", []string{"teller"}), object{"path": "/in/{reference}.csv", "answer_path": "/out/{reference}.csv"})
	status := with(service("status", "none", nil), object{"path": "/out/{first_reference}.csv"})
	base := with(partOf(s.settingsOf(), "connection", object{"type": "files", "test_address": "sftp://test.bank.example/binas", "live_address": "sftp://live.bank.example/binas", "sign_in": "key", "token_path": "", "signed": false, "host_key": hostKey,
		"daily_files": []object{{"kind": "partner_report", "path": "/reports/{date}.csv"}}}), object{"services": []object{send, status}})
	in := func(number int, settings object, expected string) {
		t.Helper()
		s.does(path+"/settings", object{"number": number, "note": "As in the contract", "settings": settings}, expected)
	}
	for _, x := range []struct {
		expected string
		settings object
	}{
		{"field_missing", partOf(base, "connection", object{"host_key": ""})},
		{"value_wrong", partOf(base, "connection", object{"host_key": "ssh-ed25519 something"})},
		{"value_wrong", partOf(base, "connection", object{"sign_in": "oauth2", "token_path": "/token"})},
		{"value_wrong", partOf(base, "connection", object{"signed": true})},
		{"value_wrong", partOf(base, "connection", object{"daily_files": []object{{"kind": "bill_file", "path": "/../{date}.csv"}}})},
		{"value_wrong", partOf(base, "connection", object{"daily_files": []object{{"kind": "bill_file", "path": "/{day}.csv"}}})},
		{"service_twice", partOf(base, "connection", object{"daily_files": []object{{"kind": "bill_file", "path": "/a.csv"}, {"kind": "bill_file", "path": "/b.csv"}}})},
		{"value_wrong", with(base, object{"services": []object{with(send, object{"path": "/in/today.csv"}), status}})},
		{"value_wrong", with(base, object{"services": []object{with(send, object{"answer_path": "/out/{password}.csv"}), status}})},
		{"value_wrong", with(base, object{"services": []object{send, with(status, object{"path": "/out/{reference}.csv"})}})},
		{"value_wrong", with(base, object{"services": []object{send, status, service("name_check", "none", nil)}})},
		{"value_wrong", partOf(s.settingsOf(), "connection", object{"daily_files": []object{{"kind": "bill_file", "path": "/a.csv"}}})},
	} {
		in(0, x.settings, x.expected)
	}
	in(0, base, "")
	s.expect("nothing is missing", words(s.read(path)["missing"]), "[]")

	f := s.read(path + "/settings/1/copy")
	s.expect("the name of the file", words(f["name"]), "partner-files-version-1.json")
	if code, _ := s.send("GET", path+"/settings/2/copy", nil, uuid.Nil); code != 404 {
		t.Errorf("a version that is not there: %d", code)
	}
	content := f["content"].(string)
	if clearing := s.account("22310"); strings.Contains(content, clearing) || !strings.Contains(content, `"22310"`) {
		t.Errorf("accounts go by their codes: %s", content)
	}
	out := s.does("/partner-settings/copies", object{"content": content}, "")
	s.expect("what came back", words(out["partner_code"], out["number"], out["not_found"]), "FILES 1 []")
	// The settings are as good as before, and a second version of them is saved.
	in(1, out["settings"].(object), "")
	here, there := s.read(path + "?settings=1")["settings"].(object), s.read(path + "?settings=2")["settings"].(object)
	s.expect("the same connection", words(here["connection"]), words(there["connection"]))
	s.expect("the same accounts", words(len(here["money"].(object)["accounts"].([]any))), words(len(there["money"].(object)["accounts"].([]any))))

	out = s.does("/partner-settings/copies", object{"content": strings.Replace(content, `"22310"`, `"99999"`, 1)}, "")
	s.expect("an account that is not here", words(out["not_found"], len(out["settings"].(object)["money"].(object)["accounts"].([]any))), "[99999] 8")
	s.does("/partner-settings/copies", object{"content": `{"form":"other"}`}, "copy_unreadable")
	s.does("/partner-settings/copies", object{"content": "no file"}, "copy_unreadable")
}
