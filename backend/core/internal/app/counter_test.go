package app

import (
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"binascore.local/backend/platform/config"
)

// served is a branch with two open drawers, a second branch and clients with
// money at both.
type served struct {
	*desks
	merkato, product string
	marta, savings   string // at Bole
	yonas, other     string // at Merkato
	rule             string
}

func withServed(t *testing.T) *served {
	t.Helper()
	x := &served{desks: withCounter(t, func(c *config.Config) { withReports(t, c) })}
	x.noLevelAmounts()
	x.merkato = x.office("Merkato", "ME", "Branch", x.items("/offices?search=East")[0].(object)["id"].(string))
	x.product = x.savingsProduct("Plain savings", object{"rate": "0", "opening_least": "50"})
	x.marta = x.people(x.bole, "Marta")[0].(string)
	x.yonas = x.people(x.merkato, "Yonas")[0].(string)
	x.put("/clients/"+x.marta+"/papers/"+newID(), x.paper("photo", nil), "")
	x.savings, x.other = x.opens(x.marta, x.product, nil, ""), x.opens(x.yonas, x.product, nil, "")
	x.deposits(x.savings, "100000", nil, "")
	x.deposits(x.other, "100000", nil, "")
	x.fill(object{"200": 500})
	for id, name := range map[string]string{x.window: "Window 1", x.second: "Window 2"} {
		x.boss.put("/drawers/"+id, with(x.drawer(name, "60000.00"), object{"version": 1}), "")
	}
	x.open(x.abel, x.window, object{"200": 200}, "40000.00")
	x.open(x.hana, x.second, object{"200": 200}, "40000.00")
	x.rule = x.items("/counter/rules")[0].(object)["id"].(string)
	return x
}

// cashAt leaves the four other numbers of a drawer out.
func cashAt(who tester) string {
	who.t.Helper()
	return strings.Fields(has(who))[0]
}

func (x *served) out(who tester, account, amount string, more object, expected string) object {
	x.t.Helper()
	return who.does("/counter/withdrawals", with(object{"account_id": account, "amount": amount, "seen": true}, more), expected)
}

// small pays out as somebody whom nobody checks. It says whether it waits.
func (x *served) small(who tester, account, amount string) (object, bool) {
	x.t.Helper()
	code, a := who.sendOnly("POST", "/counter/withdrawals", object{"account_id": account, "amount": amount, "seen": true}, uuid.Must(uuid.NewV7()))
	if code != 200 && code != 202 {
		x.t.Errorf("a withdrawal of %s: %d %v", amount, code, a)
	}
	return a, code == 202
}

func TestCashAtTheCounter(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	number := x.read("/accounts/" + x.savings)["account"].(object)["number"].(string)

	// The teller finds the client, and sees who it is.
	found := x.abel.items("/counter/accounts?text=" + number)
	if len(found) != 1 || found[0].(object)["elsewhere"] != false {
		t.Fatalf("by the number: %v", found)
	}
	if by := x.abel.items("/counter/accounts?text=marta"); len(by) != 1 {
		t.Errorf("by the name: %v", by)
	}
	a := x.abel.read("/counter/accounts/" + x.savings)
	papers := a["papers"].([]any)[0].(object)["items"].([]any)
	var photo string
	for _, p := range papers {
		if p := p.(object); p["kind"] == "photo" {
			photo = p["files"].([]any)[0].(object)["id"].(string)
		}
	}
	if code, _ := x.abel.file("GET", "/counter/accounts/"+x.savings+"/files/"+photo, ""); code != 200 {
		t.Errorf("the photo: %d of %v", code, papers)
	}
	if code, _ := x.abel.file("GET", "/counter/accounts/"+x.savings+"/files/"+newID(), ""); code != 404 {
		t.Errorf("a file of somebody else: %d", code)
	}

	// Money in: the drawer, the account and the ledger change together.
	x.abel.does("/counter/deposits", object{"account_id": x.savings, "amount": "0"}, "field_wrong")
	x.abel.does("/counter/deposits", object{"account_id": x.savings, "amount": "1.001"}, "too_many_decimals")
	x.abel.does("/counter/deposits", object{"account_id": newID(), "amount": "10"}, "not_found")
	tellers := x.balance("10110")
	in := x.abel.does("/counter/deposits", object{"account_id": x.savings, "amount": "1500", "person": "Her brother Dawit"}, "")
	if in["balance"] != "101500.00" || in["drawer"] != "41500.00" || len(in["receipt"].(string)) != 15 {
		t.Errorf("a deposit: %v", in)
	}
	same(t, "the drawer", cashAt(x.abel), "41500.00")
	if now := x.balance("10110"); tellers != "ETB 80000.00" || now != "ETB 81500.00" {
		t.Errorf("the books of the tellers: %s, then %s", tellers, now)
	}
	receipt := x.abel.read("/counter/payments/" + in["id"].(string))
	if words(receipt["kind"], receipt["amount"], receipt["balance"], receipt["person"], receipt["drawer"], receipt["unchecked"], receipt["account"].(object)["name"]) != "deposit 1500.00 101500.00 Her brother Dawit Window 1 false Marta Of Marta" {
		t.Errorf("the receipt: %v", receipt)
	}

	// Money out needs a look at the ID, enough money and enough cash.
	x.out(x.abel, x.savings, "100", object{"seen": false}, "identity_missing")
	x.out(x.abel, x.savings, "200000", nil, "not_enough_money")
	x.out(x.abel, x.savings, "60000", nil, "drawer_not_enough")
	x.out(x.abel, x.savings, "20000", nil, "")
	same(t, "the drawer", cashAt(x.abel), "21500.00")
	x.expect("the account", x.money(x.savings), "81500.00 81500.00")
	x.balanced()

	// Without an open drawer there is no counter.
	x.boss.does("/counter/deposits", object{"account_id": x.savings, "amount": "10"}, "not_allowed")
	x.does("/counter/deposits", object{"account_id": x.savings, "amount": "10"}, "no_open_drawer")

	// The money of a new account comes with it, under the rules of the product.
	opening := func(id, amount, expected string) object {
		return x.abel.put("/counter/openings/"+id, object{"account": object{"client_id": x.marta, "product_id": x.product, "people": []any{}}, "amount": amount}, expected)
	}
	opening(newID(), "49", "too_little")
	id := newID()
	if done := opening(id, "500", ""); done["balance"] != "500.00" {
		t.Errorf("a new account: %v", done)
	}
	opening(id, "500", "changed_meanwhile")
	x.expect("the new account", words(x.read("/accounts/" + id)["account"].(object)["status"]), "active")
	yonas := object{"account": object{"client_id": x.yonas, "product_id": x.product, "people": []any{}}, "amount": "500"}
	x.abel.put("/counter/openings/"+newID(), yonas, "outside_office") // only for clients of the own branch

	// A transfer moves no cash.
	x.abel.does("/counter/transfers", object{"account_id": x.savings, "to_id": x.other, "amount": "700", "seen": false}, "identity_missing")
	moved := x.abel.does("/counter/transfers", object{"account_id": x.savings, "to_id": x.other, "amount": "700", "seen": true, "note": "Rent"}, "")
	same(t, "the drawer", cashAt(x.abel), "22000.00")
	x.expect("who got it", x.money(x.other), "100700.00 100700.00")
	x.expect("the transfer", words(x.abel.read("/counter/payments/" + moved["id"].(string))["to"].(object)["name"]), "Yonas Of Yonas")

	// Taken back: with a reason, a yes, a new receipt that names the first, and
	// the cash goes back.
	undo := func(who tester, id any, expected string) object {
		return who.does("/counter/payments/"+id.(string)+"/undoing", object{"reason": "The wrong account"}, expected)
	}
	x.does("/account-entries/"+in["id"].(string)+"/undoing", object{"reason": "Not at the counter"}, "cash_at_counter")
	request := x.abel.alone().waits("POST", "/counter/payments/"+in["id"].(string)+"/undoing", object{"reason": "The wrong account"})
	if none := x.abel.items("/counter/payments?request=" + request); len(none) != 0 {
		t.Errorf("before the yes: %v", none)
	}
	x.boss.says(request, "approve", "", 200, "approved")
	if made := x.abel.items("/counter/payments?request=" + request); len(made) != 1 || made[0].(object)["amount"] != "-1500.00" {
		t.Errorf("what became of the request: %v", made)
	}
	same(t, "the drawer", cashAt(x.abel), "20500.00")
	undo(x.abel, in["id"], "already_undone")
	first := x.abel.read("/counter/payments/" + in["id"].(string))
	second := x.abel.read("/counter/payments/" + first["undone_by"].(object)["id"].(string))
	if words(second["amount"], second["undoes"].(object)["receipt"]) != words("-1500.00", in["receipt"]) || second["receipt"] == in["receipt"] {
		t.Errorf("taken back: %v", second)
	}
	undo(x.abel, second["id"], "not_undoable")
	x.does("/account-entries/"+moved["id"].(string)+"/undoing", object{"reason": "By the back office"}, "")
	undo(x.abel, moved["id"], "already_undone")
	x.balanced()
	x.booksFit()

	// The list, newest first, with all searches.
	if all := x.abel.items("/counter/payments"); len(all) != 5 {
		t.Errorf("%d payments", len(all))
	}
	for query, want := range map[string]int{"mine=true": 5, "kind=withdrawal": 1, "from=2026-12-25": 0, "until=2026-12-24": 5, "text=" + in["receipt"].(string): 1, "text=marta": 5, "text=" + number: 4, "office=" + x.bole: 5} {
		if got := x.abel.items("/counter/payments?" + query); len(got) != want {
			t.Errorf("%s: %d, expected %d", query, len(got), want)
		}
	}
	if got := x.hana.items("/counter/payments?mine=true"); len(got) != 0 {
		t.Errorf("what Hana paid: %v", got)
	}
	if n := x.copy.db.Count(t, `SELECT count(*) FROM counter.payment p JOIN numbers.receipt r ON r.number = p.receipt`); n != 5 {
		t.Errorf("%d receipts are kept", n)
	}
	x.moveBusinessDate("2026-12-25")
	undo(x.abel, x.abel.items("/counter/payments?kind=withdrawal")[0].(object)["id"], "not_today")
}

// Up to an amount nobody checks a withdrawal. It counts for a client and a day
// (A3.2, A25.5, A25.11, A3.16).
func TestSmallWithdrawals(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	abel, hana := x.abel.alone(), x.hana.alone()
	possible := func(who tester, account string) string {
		a := who.read("/counter/accounts/" + account + "/possible?cash=true")
		return words(a["alone"], a["alone_left"], a["elsewhere_left"], a["drawer"])
	}
	x.expect("in the morning", possible(abel, x.savings), "10000.00 10000.00 <nil> 40000.00")
	if _, waits := x.small(abel, x.savings, "6000"); waits {
		t.Error("6000 waits")
	}
	x.expect("then", possible(hana, x.savings), "10000.00 4000.00 <nil> 40000.00")
	if _, waits := x.small(hana, x.savings, "4000.05"); !waits { // at another drawer
		t.Error("the client got more than 10000 alone")
	}
	small, waits := x.small(hana, x.savings, "4000")
	if waits {
		t.Error("exactly 10000 waits")
	}
	if _, waits := x.small(abel, x.savings, "0.05"); !waits {
		t.Error("a little more did not wait")
	}
	// What a second person saw does not count.
	if _, waits := x.small(abel, x.other, "1"); waits {
		t.Error("another client waits")
	}

	// Two at the same moment do not pass the amount together.
	fresh := x.opens(x.people(x.bole, "Almaz")[0], x.product, nil, "")
	x.deposits(fresh, "50000", nil, "")
	var all sync.WaitGroup
	done := make([]bool, 2)
	for n, who := range []tester{abel, hana} {
		all.Go(func() {
			_, waits := x.small(who, fresh, "7000")
			done[n] = !waits
		})
	}
	all.Wait()
	if done[0] == done[1] {
		t.Errorf("two at the same moment: %v", done)
	}

	// The database itself refuses a change that says it was small, but is not on the list.
	if n := x.copy.db.Count(t, `SELECT count(*) FROM platform.change c WHERE no_approval_reason = 'small_amount' AND NOT EXISTS (SELECT FROM counter.payment p WHERE p.change_id = c.id AND p.unchecked)`); n != 0 {
		t.Errorf("%d changes are not on the list", n)
	}

	// The list of the day. Who pays out cannot confirm it, and a later payment
	// makes it unread again.
	day := "/counter/unchecked?office=" + x.bole
	list := x.boss.read(day)
	if words(list["payments"], list["total"], list["read"], list["mine"], list["alone"]) != "4 17001.00 false false 10000.00" {
		t.Errorf("the list: %v", list)
	}
	second := list["items"].([]any)[1].(object)
	x.expect("the second one", words(second["client_day"], second["left"]), "10000.00 0.00")
	read := func(who tester, payments int, expected string) {
		t.Helper()
		who.does("/counter/unchecked", object{"office_id": x.bole, "day": "2026-12-24", "payments": payments}, expected)
	}
	abel.does("/counter/unchecked", object{"office_id": x.bole, "day": "2026-12-24", "payments": 4}, "not_allowed")
	read(x.boss.alone(), 3, "changed_meanwhile")
	read(x.boss.alone(), 4, "")
	x.expect("read", words(x.boss.read(day)["read"]), "true")
	x.small(hana, x.other, "2")
	days := x.boss.items("/counter/unchecked/days?office=" + x.bole)
	if d := days[0].(object); len(days) != 1 || words(d["payments"], d["read"], d["reading"].(object)["payments"]) != "5 false 4" {
		t.Errorf("one more payment: %v", days)
	}
	// A payment that was taken back stays on the list, and the client can take
	// out as much again.
	x.hana.does("/counter/payments/"+small["id"].(string)+"/undoing", object{"reason": "The client changed the mind"}, "")
	x.expect("after it was taken back", possible(abel, x.savings), "10000.00 4000.00 <nil> "+cashAt(abel))
	read(x.boss.alone(), 5, "")

	// The amounts of a branch win against those of the whole institution.
	rule := object{"version": 0, "office_id": x.bole, "alone": "500", "elsewhere": "0", "reason": "A new team"}
	own := newID()
	x.put("/counter/rules/"+own, with(rule, object{"alone": "500.001"}), "too_many_decimals")
	x.put("/counter/rules/"+own, rule, "")
	x.put("/counter/rules/"+newID(), rule, "has_rule")
	x.boss.put("/counter/rules/"+newID(), rule, "not_allowed")
	x.expect("the branch", possible(abel, x.savings), "500.00 0.00 <nil> "+cashAt(abel))
	x.expect("the rules", texts(x.items("/counter/rules"), "alone"), "10000.00, 500.00")
	x.put("/counter/rules/"+own+"/end", object{"version": 1, "reason": "They know it now"}, "")
	x.expect("the branch has none", possible(abel, x.savings), "10000.00 4000.00 <nil> "+cashAt(abel))
	// Zero: always a second person (A25.5).
	x.put("/counter/rules/"+x.rule, object{"version": 1, "alone": "0", "elsewhere": "0", "reason": "For now"}, "")
	if _, waits := x.small(abel, x.savings, "0.05"); !waits {
		t.Error("with zero nothing waits")
	}

	// The reports show the same.
	day1 := object{"currency": "ETB", "from": "2026-12-24", "to": "2026-12-24"}
	for name, want := range map[string]string{
		"Withdrawals without a second person": "- | - | - | - | - | - | 17003.00 | 4000.00 | - | -",
		"Payments that were taken back":       "- | - | - | - | - | 4000.00 | - | - | - | -",
		"Payments of the tellers":             "- | - | 5 | 0.00 | 13003.00 | 0.00 | - | -",
		"Cash of the drawers":                 "- | - | - | - | 84000.00 | 17003.00 | 0.00 | 66997.00 | -",
	} {
		if got := table(x.run(name, day1)); !strings.HasSuffix(got, "\n"+want) {
			t.Errorf("%s:\n%s", name, got)
		}
	}
	x.expects("Cash book of the vaults", day1, "2026-12-24 | Bole | 0.00 | 100000.00 | 80000.00 | 0.00 | 20000.00\n- | - | - | 100000.00 | 80000.00 | 0.00 | -")
	x.expects("Cash that was missing or too much", day1, "- | - | - | - | - | - | 0.00 | -")
	x.balanced()
}

// A client is served at every branch, within the set amount (1.24, A1.18).
func TestClientsOfOtherBranches(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	number := x.read("/accounts/" + x.other)["account"].(object)["number"].(string)
	if by := x.abel.items("/counter/accounts?text=yonas"); len(by) != 0 {
		t.Errorf("a client of Merkato by the name: %v", by)
	}
	found := x.abel.items("/counter/accounts?text=" + number)
	if len(found) != 1 || found[0].(object)["elsewhere"] != true {
		t.Fatalf("by the number: %v", found)
	}
	looked := func() int {
		return x.copy.db.Count(t, `SELECT count(*) FROM platform.audit_line WHERE kind = 'look' AND action = 'counter.payment.view' AND record_type = 'accounts.account'`)
	}
	before := looked()
	if a := x.abel.read("/counter/accounts/" + x.other); a["elsewhere"] != true || looked() != before+1 {
		t.Errorf("looking at it: %v, %d lines", a["elsewhere"], looked()-before)
	}
	x.boss.ask("GET", "/counter/accounts/"+x.other, nil, "no_open_drawer")

	x.abel.does("/counter/deposits", object{"account_id": x.other, "amount": "300"}, "")
	x.out(x.abel, x.other, "25000.01", nil, "elsewhere_too_much")
	x.out(x.abel, x.other, "20000", nil, "")
	possible := x.hana.read("/counter/accounts/" + x.other + "/possible?cash=true")
	x.expect("left at Bole", words(possible["elsewhere_left"], possible["limits"].(object)["possible"]), "5000.00 true")
	x.out(x.hana, x.other, "5000.01", nil, "elsewhere_too_much")
	x.hana.does("/counter/transfers", object{"account_id": x.other, "to_id": x.savings, "amount": "5000.01", "seen": true}, "elsewhere_too_much")
	x.hana.does("/counter/transfers", object{"account_id": x.other, "to_id": x.savings, "amount": "5000", "seen": true}, "")
	x.expect("both accounts", x.money(x.other)+", "+x.money(x.savings), "75300.00 75300.00, 105000.00 105000.00")
	// The supervisor of the counter approves it, not somebody of Merkato.
	x.balanced()
	x.booksFit()
}

// The money of a cheque waits until the other bank has paid (3.8, A3.7).
func TestCheques(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	fee := x.charge("Returned cheque", "yearly", "35", nil)
	cheque := func(number, amount string, more object, expected string) object {
		t.Helper()
		return x.abel.does("/counter/deposits", object{"account_id": x.savings, "amount": amount, "cheque": with(object{"payment_type_id": x.item("/payment-types", "Cheque"), "number": number, "bank": "Bank of Abyssinia"}, more)}, expected)
	}
	cheque("100", "1000", object{"payment_type_id": x.item("/payment-types", "Cash")}, "field_wrong")
	good, bad := cheque("100200", "1000", nil, ""), cheque("100201", "3000", nil, "")
	cheque("100200", "1000", object{"bank": "bank of abyssinia"}, "cheque_twice")
	same(t, "no cash", cashAt(x.abel), "40000.00")
	x.expect("the money is held", x.money(x.savings), "104000.00 100000.00")
	x.abel.does("/counter/payments/"+bad["id"].(string)+"/undoing", object{"reason": "Not so"}, "cheque_payment")
	x.does("/account-entries/"+bad["id"].(string)+"/undoing", object{"reason": "Not so"}, "cheque_payment")

	end := func(id any, body object, expected string) {
		t.Helper()
		x.abel.put("/cheques/"+id.(string)+"/end", body, expected)
	}
	end(good["id"], object{"state": "paid", "charge_id": fee}, "field_wrong")
	end(good["id"], object{"state": "paid"}, "")
	end(good["id"], object{"state": "paid"}, "cheque_over")
	x.expect("one is paid", x.money(x.savings), "104000.00 101000.00")
	end(bad["id"], object{"state": "returned"}, "field_missing")
	request := x.abel.alone().waits("PUT", "/cheques/"+bad["id"].(string)+"/end", object{"state": "returned", "reason": "No money on it", "charge_id": fee})
	if w := x.abel.items("/cheques?state=waiting"); len(w) != 1 || w[0].(object)["waits"] == nil {
		t.Errorf("it waits: %v", w)
	}
	x.boss.says(request, "approve", "", 200, "approved")
	x.expect("the other one came back", x.money(x.savings), "100965.00 100965.00")
	if one := x.abel.read("/cheques/" + bad["id"].(string)); one["receipt"] != bad["receipt"] {
		t.Errorf("one cheque: %v", one)
	}
	list := x.abel.items("/cheques?office=" + x.bole + "&text=marta")
	if len(list) != 2 {
		t.Fatalf("the cheques: %v", list)
	}
	last := list[0].(object)
	x.expect("the list", words(last["state"], last["reason"], last["charge"], last["amount"], last["number"]), "returned No money on it Returned cheque 3000.00 100201")
	if p := x.abel.read("/counter/payments/" + bad["id"].(string)); p["undone_by"] == nil || p["cheque"] != "100201" {
		t.Errorf("the payment: %v", p)
	}
	cheque("100201", "3000", nil, "") // it can come again
	for _, sql := range []string{`DELETE FROM counter.cheque`, `UPDATE counter.cheque SET state = 'waiting', ended_on = NULL, end_id = NULL WHERE state = 'returned'`, `UPDATE counter.payment SET amount = 1`, `DELETE FROM counter.undone`} {
		if _, err := x.copy.db.App.Exec(ctx, sql); err == nil {
			t.Error(sql + " worked")
		}
	}
	x.balanced()
	x.booksFit()
}
