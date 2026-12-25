package app

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/platform/day"
)

func (s tester) shareProduct(name string, more object) string {
	s.t.Helper()
	fee := func(name, when, amount string) string {
		return s.charge(name, "opening", amount, object{"applies_to": "shares", "savings_when": nil, "shares_when": when})
	}
	return s.add("/products/share", name, with(object{"currency": "ETB", "total": 1000, "to_issue": 60, "price": "100", "least": 2, "usual": 10, "most": 50, "lock_in_days": 10, "active_days": 3,
		"tax_group": s.tax("Tax on dividends", "10"), "charges": []string{fee("Purchase fee", "purchase", "10"), fee("Return fee", "redeem", "3")},
		"reference": s.account("14100"), "equity": s.account("31100"), "difference": s.account("32100"), "fee_income": s.account("41200")}, more), object{"shares": 10, "date": "2027-01-01"})
}

func TestSharesAndDividends(t *testing.T) {
	t.Parallel()
	s, bole := withStaff(t, "2025-12-01")
	who := s.people(bole, "Marta", "Yonas", "Tigist")
	plain := s.savingsProduct("Plain savings", object{"rate": "0"})
	savings, shares := map[string]string{}, map[string]string{}
	client := map[string]string{"Marta": who[0].(string), "Yonas": who[1].(string), "Tigist": who[2].(string)}
	for name, id := range client {
		savings[name] = s.opens(id, plain, nil, "")
		s.deposits(savings[name], "5000", nil, "")
	}
	member := s.shareProduct("Member shares", object{"market": []object{{"from": "2025-12-12", "price": "110"}}})
	open := func(name string, n int, more object, expected string) {
		t.Helper()
		shares[name] = newID()
		s.put("/share-accounts/"+shares[name]+"/opening", with(object{"client_id": client[name], "product_id": member, "money_account_id": savings[name], "shares": n}, more), expected)
	}
	trade := func(name, what string, n int, expected string) object {
		t.Helper()
		return s.does("/share-accounts/"+shares[name]+"/"+what, object{"shares": n}, expected)
	}
	state := func(name string) string {
		x := s.read("/share-accounts/" + shares[name])
		a := x["account"].(object)
		return words(a["status"], a["shares"], a["value"], x["paid"], x["free"], x["free_from"])
	}

	form := s.read("/share-form?client=" + client["Marta"])
	if p := form["products"].([]any)[0].(object); words(p["price"], p["least"], p["usual"], p["most"], p["left"], len(p["why_not"].([]any)), form["accounts"].([]any)[0].(object)["available"]) != "100.00 2 10 50 60 0 5000.00" {
		t.Errorf("the form: %v", form)
	}
	open("Marta", 1, nil, "too_little")
	open("Marta", 51, nil, "too_much")
	open("Marta", 20, object{"money_account_id": savings["Yonas"]}, "not_own_savings")
	open("Marta", 20, nil, "")
	marta := shares["Marta"]
	open("Marta", 20, nil, "has_shares")
	shares["Marta"] = marta
	open("Yonas", 10, nil, "")
	s.expect("shares cost money", s.money(savings["Marta"]), "2990.00 2990.00")
	s.expect("what was bought", state("Marta"), "active 20 2000.00 2000.00 0 2025-12-11")
	trade("Marta", "sales", 1, "shares_locked")
	trade("Marta", "purchases", 31, "too_much") // she would have 51
	trade("Yonas", "purchases", 40, "too_much") // only 30 are left
	s.nights("2025-12-06")
	trade("Marta", "purchases", 5, "")
	s.nights("2025-12-09")
	open("Tigist", 5, nil, "")
	s.nights("2025-12-11")
	trade("Yonas", "sales", 9, "too_little") // one alone cannot stay
	sold := trade("Yonas", "sales", 5, "")
	if words(sold["shares"], sold["amount"], sold["charges"]) != "5 500.00 3.00" {
		t.Errorf("shares that went back: %v", sold)
	}
	s.expect("the money for them", s.money(savings["Yonas"]), "4487.00 4487.00") // 5000 - 1010 + 497

	// From the 12th on a share is worth 110.
	s.nights("2025-12-12")
	trade("Marta", "sales", 5, "")
	s.expect("with the new price", state("Marta"), "active 20 2200.00 2000.00 15 2025-12-16")
	s.expect("paid with the new price", s.money(savings["Marta"]), "3027.00 3027.00") // 2990 - 510 + 547
	s.balanced()

	// Dividends: 100.00 for the first ten days of December.
	asks := func(what, expected string) {
		t.Helper()
		if _, a := s.send("GET", "/dividend-figures?"+what, nil, uuid.Nil); a["code"] != expected {
			t.Errorf("figures with %s: %v", what, a)
		}
	}
	days := "product=" + member + "&from=2025-12-01&until=2025-12-10"
	asks(days, "field_missing")
	asks("product="+member+"&from=2025-12-01&until=2025-12-12&pool=100", "date_wrong")
	if f := s.read("/dividend-figures?" + days + "&pool=100"); words(f["holders"], f["left_out"], f["share_days"], f["gross"], f["tax"], f["net"]) != "2 1 325 100.00 10.00 90.00" {
		t.Errorf("before the dividend: %v", f)
	}
	// The question to the database counts like the calculation that was tried by hand.
	at := func(text string) day.Date { d, _ := day.Parse(text); return d }
	if n, err := (calculation.Dividend{From: at("2025-12-01"), Until: at("2025-12-11")}).ShareDays([]calculation.Movement{{Date: at("2025-12-01"), Amount: decimal.NewFromInt(20)}, {Date: at("2025-12-06"), Amount: decimal.NewFromInt(5)}}); err != nil || n != 225 {
		t.Errorf("share days: %d %v", n, err)
	}
	declare := func(body object, expected string) string {
		t.Helper()
		id := newID()
		s.put("/dividends/"+id, with(object{"product_id": member, "from_on": "2025-12-01", "until_on": "2025-12-10", "paid_from": s.account("32100")}, body), expected)
		return id
	}
	declare(object{"pool": "100", "paid_from": s.account("21100")}, "account_wrong")
	declare(object{"pool": "100", "until_on": "2025-11-30"}, "date_wrong")
	wrong := declare(object{"pool": "1000"}, "")
	declare(object{"pool": "100"}, "days_paid")
	s.put("/dividends/"+wrong+"/end", object{"reason": "A zero too much"}, "")
	s.put("/dividends/"+wrong+"/end", object{"reason": "Again"}, "status_wrong")
	first := declare(object{"pool": "100"}, "")
	s.nights("2025-12-14")
	if d := s.read("/dividends/" + first); words(d["status"], d["pool"], d["figures"].(object)["net"], d["waiting"]) != "paid 100.00 90.00 0" {
		t.Errorf("the dividend: %v", d)
	}
	s.expect("the part of one", strings.Split(s.moved(savings["Marta"]), ", ")[0], "dividend 62.31 2025-12-12") // 225 of 325, less 10%
	s.expect("the part of the other", strings.Split(s.moved(savings["Yonas"]), ", ")[0], "dividend 27.69 2025-12-12")
	s.balanced()

	// 3.00 for each share that was held for three days. One account is blocked.
	s.put("/accounts/"+savings["Yonas"]+"/blocks/"+newID(), object{"what": "all", "reason": "Lost papers"}, "")
	second := declare(object{"each": "3", "from_on": "2025-12-11", "until_on": "2025-12-13"}, "")
	s.nights("2025-12-15")
	parts := func(id string) string {
		var out []string
		for _, name := range []string{"Marta", "Yonas", "Tigist"} {
			for _, x := range s.items("/dividends/" + id + "/payouts") {
				if x := x.(object); x["client"].(object)["id"] == client[name] {
					out = append(out, words(x["share_days"], x["gross"], x["tax"], x["net"], x["status"]))
				}
			}
		}
		return strings.Join(out, ", ")
	}
	s.expect("everybody's part", parts(second), "65 65.00 6.50 58.50 paid, 15 15.00 1.50 13.50 waits, 15 15.00 1.50 13.50 paid")
	if d := s.read("/dividends/" + second); words(d["status"], d["each"], d["waiting"]) != "paying 3.00 1" {
		t.Errorf("a dividend with a part that waits: %v", d)
	}
	other := s.opens(client["Yonas"], plain, nil, "")
	s.put("/share-accounts/"+shares["Yonas"]+"/account", object{"version": s.read("/share-accounts/" + shares["Yonas"])["version"], "money_account_id": other}, "")
	s.nights("2025-12-16")
	s.expect("the part that waited", s.money(other), "13.50 13.50")
	s.expect("all is paid", words(s.read("/dividends/" + second)["status"], len(s.items("/dividends")), len(s.items("/dividends/"+second+"/payouts?status=waits"))), "paid 3 0")
	s.balanced()

	// A mistake is taken back, but not when a dividend counts it.
	x := trade("Tigist", "purchases", 2, "")
	undo := func(id any, expected string) {
		t.Helper()
		s.does("/share-movements/"+id.(string)+"/undoing", object{"reason": "Wrong client"}, expected)
	}
	undo(x["movement_id"], "")
	undo(x["movement_id"], "already_undone")
	s.expect("as before", state("Tigist"), "active 5 550.00 500.00 0 2025-12-19")
	s.expect("the money is back", s.money(savings["Tigist"]), "4503.50 4503.50") // 5000 - 510 + 13.50
	list := s.items("/share-accounts/" + shares["Tigist"] + "/movements")
	if len(list) != 3 || words(list[0].(object)["shares"], list[1].(object)["undone"]) != "-2 true" {
		t.Errorf("the movements: %v", list)
	}
	undo(list[2].(object)["id"], "dividend_counted")
	back := trade("Yonas", "sales", 2, "")
	s.expect("two less", state("Yonas"), "active 3 330.00 300.00 3 <nil>")
	undo(back["movement_id"], "")
	s.expect("two more again", state("Yonas"), "active 5 550.00 500.00 5 <nil>")

	// Who gives all shares back has no account any more.
	s.does("/clients/"+client["Yonas"]+"/status", object{"version": s.version(client["Yonas"]), "status": "closed", "reason": "Moved away"}, "client_holds")
	trade("Yonas", "sales", 5, "")
	s.expect("closed", state("Yonas"), "closed 0 0.00 0.00 0 <nil>")
	trade("Yonas", "purchases", 5, "account_over")

	// The shares go where the client goes.
	s.does("/clients/"+client["Marta"]+"/office", object{"version": s.version(client["Marta"]), "office_id": s.office("Piassa", "PI", "Branch", s.top()), "reason": "New home"}, "")
	if list := s.items("/share-accounts?search=Marta&status=active&product=" + member); len(list) != 1 || list[0].(object)["office"].(object)["name"] != "Piassa" {
		t.Errorf("the list: %v", list)
	}
	s.troubles(0)
	s.balanced()
}
