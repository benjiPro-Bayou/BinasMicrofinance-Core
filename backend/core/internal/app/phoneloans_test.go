package app

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/platform/inside"
)

// daysOn is the business date some days later.
func (s tester) daysOn(n int) string {
	s.t.Helper()
	d, err := time.Parse(time.DateOnly, s.businessDate())
	if err != nil {
		s.t.Fatal(err)
	}
	return d.AddDate(0, 0, n).Format(time.DateOnly)
}

// later ends some days. Nobody counts the drawers here.
func (x *billing) later(days int) {
	x.t.Helper()
	x.sql(`UPDATE cash.turn SET state = 'closed', closed_at = now(), closed_by = user_id WHERE state = 'open'`)
	x.nights(x.daysOn(days))
}

// sends moves money from Yonas to Marta.
func (x *billing) sends(amount string) {
	x.t.Helper()
	x.does("/accounts/"+x.other+"/transfers", object{"to_id": x.savings, "amount": amount}, "")
}

// withWallet adds a mobile wallet and the account where its money lies.
func (s tester) withWallet() (product, held string) {
	s.t.Helper()
	control := newID()
	s.put("/ledger/accounts/"+control, object{"version": 0, "code": "21150", "name": "Mobile wallets", "kind": "liability", "header": false, "parent_id": s.account("20000"), "manual": "none", "description": "", "status": "active"}, "")
	held = newID()
	s.put("/ledger/accounts/"+held, object{"version": 0, "code": "10250", "name": "Bank account for the wallets", "kind": "asset", "header": false, "parent_id": s.account("10000"), "manual": "both", "description": "", "status": "active"}, "")
	kind := s.accountType("Wallet", object{"wallet": true, "balance_most": "30000"})
	return s.savingsProduct("Phone wallet", object{"rate": "0", "account_type": kind, "control": control, "description": "Money on the phone"}), held
}

// A client opens a wallet alone with the phone. It belongs to the phone
// number, holds no more than the level allows, and all wallets are compared
// with the money that is held for them each night (A13.4, 13.7).
func TestWalletOnThePhone(t *testing.T) {
	t.Parallel()
	x, h := withPaying(t)
	s := x.tester
	s.try("/products/account_type", object{"family": "everyday", "owners_least": 1, "owners_most": 2, "signing": "any", "person": true, "withdraw": "any", "wallet": true}, object{"owners": 1}, "wallet_rules")
	product, held := s.withWallet()
	cover := object{"version": 0, "held_id": held, "own_id": s.account("10200"), "automatic": false}
	s.put("/wallets/USD/cover", cover, "wallets_none")
	s.put("/wallets/ETB/cover", with(cover, object{"own_id": held}), "same_account")
	s.put("/wallets/ETB/cover", with(cover, object{"held_id": s.account("21100")}), "account_kind")
	s.does("/wallets/ETB/move", object{"way": "to_wallets", "amount": "1", "reference": "B"}, "wallets_no_cover")
	s.put("/wallets/ETB/cover", cover, "")

	list, no := sees[clientapi.WalletChoices](h, "/wallets", nil)
	if no != "" || len(list.Items) != 1 {
		t.Fatalf("the wallets to open: %s %+v", no, list)
	}
	w := list.Items[0]
	x.expect("a wallet to open", words(w.Name, *w.Text, w.Currency, opt(w.BalanceMost), len([]rune(w.Phone))), "Phone wallet Money on the phone ETB 30000.00 6")
	id := newID()
	open := object{"id": id, "product_id": product, "pin": martasPIN}
	h.says("/wallets/open", with(open, object{"pin": "111222"}), "pin_wrong")
	h.says("/wallets/open", with(open, object{"product_id": h.x.product}), "wallet_closed")
	h.says("/wallets/open", open, "")
	h.says("/wallets/open", with(open, object{"id": newID()}), "wallet_there")
	s.opens(x.marta, product, nil, "wallet_there")
	if list, _ = sees[clientapi.WalletChoices](h, "/wallets", nil); len(list.Items) != 0 {
		t.Errorf("a second wallet: %+v", list)
	}
	own, _ := sees[clientapi.Accounts](h, "/accounts", nil)
	wallets := 0
	for _, a := range own.Items {
		if a.Wallet != nil && *a.Wallet {
			wallets++
			x.expect("the wallet", words(a.Id.String() == id, a.State, a.Balance), "true active 0.00")
		}
	}
	x.expect("wallets among the accounts", words(wallets), "1")
	// Whoever pays to the phone number reaches the wallet.
	x.expect("the phone number", words(x.copy.db.Count(t, `SELECT count(*) FROM aliases.alias WHERE state = 'active'`)), "1")

	// Not more than the wallet may hold.
	q := h.ask(object{"kind": "own", "to_account_id": id, "amount": "30000.01"}, "")
	h.agrees(q, nil, "balance_too_high")
	q = h.ask(object{"kind": "own", "to_account_id": id, "amount": "500"}, "")
	h.agrees(q, nil, "")
	x.expect("in the wallet", x.lies(id), "500.00")

	state := func() string {
		a := s.read("/wallets")["items"].([]any)[0].(object)
		return words(a["currency"], a["wallets"], a["total"], a["held"], a["missing"])
	}
	day := func(n int) string {
		a := s.read("/wallets/days?currency=ETB")["items"].([]any)[n].(object)
		return words(a["day"], a["wallets"], a["total"], a["held"], a["missing"], a["moved"])
	}
	x.expect("before the money is there", state(), "ETB 1 500.00 0.00 500.00")
	s.does("/wallets/ETB/move", object{"way": "to_wallets", "amount": "600", "reference": "B-1"}, "")
	x.expect("more than needed", state(), "ETB 1 500.00 600.00 -100.00")
	s.does("/wallets/ETB/move", object{"way": "back", "amount": "100.01", "reference": "B-2"}, "wallets_need_it")
	s.does("/wallets/ETB/move", object{"way": "back", "amount": "40", "reference": "B-2"}, "")
	first := s.businessDate()
	x.later(1)
	x.expect("the night compares", day(0), first+" 1 500.00 560.00 -60.00 <nil>")
	s.put("/wallets/ETB/cover", with(cover, object{"version": 1, "automatic": true}), "")
	second := s.businessDate()
	x.later(1)
	x.expect("the night books", day(0), second+" 1 500.00 500.00 0.00 -60.00")
	x.expect("they are the same", state(), "ETB 1 500.00 500.00 0.00")

	// What the level of the client allows counts too, for what it holds and for what it pays.
	levels := func(field, amount string) {
		t.Helper()
		rules := s.read("/client-rules")
		for _, l := range rules["levels"].([]any) {
			l.(object)[field] = amount
		}
		s.put("/client-rules", rules, "")
	}
	levels("most", "1100")
	to := func(amount, expected string) {
		t.Helper()
		s.does("/accounts/"+x.other+"/transfers", object{"to_id": id, "amount": amount}, expected)
	}
	to("800", "level_too_low")
	to("600", "")
	levels("most", "100000")
	levels("most_a_day", "300")
	number := h.x.numberOf(x.other)
	found, _ := sees[clientapi.Receiver](h, "/pay/find", object{"value": number, "currency": "ETB"})
	h.agrees(h.ask(object{"kind": "person", "account_id": id, "found_id": found.Id, "amount": "301"}, ""), nil, "above_limit")
	h.agrees(h.ask(object{"kind": "person", "account_id": id, "found_id": found.Id, "amount": "300"}, ""), nil, "")
	x.expect("after both limits", x.lies(id), "800.00")
	s.balanced()
}

// phoneLoan makes an offer with what counts for all of these tests.
func (x *billing) phoneLoan(kind, product string, more object) string {
	x.t.Helper()
	x.does("/ledger/opening-balances", object{"office_id": x.bole, "currency": "ETB", "date": "2026-07-07",
		"debit": []object{part(x.account("10200"), "2000000")}, "credit": []object{part(x.account("31100"), "2000000")}}, "")
	id, officer := newID(), newID()
	x.put("/employees/"+officer, object{"version": 0, "first_name": "Selam", "last_name": "Of " + kind, "office_id": x.top(), "loan_officer": true, "joined_on": "2020-01-01", "status": "active"}, "")
	x.put("/phone-loans/"+id, with(object{"version": 0, "kind": kind, "names": object{"en": "Small loan", "am": "ትንሽ ብድር"}, "texts": object{}, "product_id": product, "officer_id": officer,
		"least": "100", "first": "1000", "step": 50, "most": "2000", "counts": []int{}, "income_percent": 50, "months": 3, "days_least": 0, "level_least": 1, "position": 1, "active": true}, more), "")
	return id
}

func (x *billing) smallLoans(name string) string {
	return x.add("/products/loan", name, with(x.loanTerms(), object{"amount_least": "100", "amount_usual": "1000", "amount_most": "5000", "count_least": 1, "count_usual": 1, "count_most": 3, "changeable": true}), object{"date": x.businessDate(), "amount": "1000"})
}

func (h *handset) offers() (out []string) {
	h.x.t.Helper()
	list, no := sees[clientapi.PhoneLoans](h, "/phone-loans", object{"language": "am"})
	if no != "" {
		h.x.t.Fatal(no)
	}
	for _, o := range list.Items {
		why := "yes"
		if o.WhyNot != nil {
			why = string(*o.WhyNot)
		}
		out = append(out, words(o.Name, o.Least, o.Most, why))
	}
	return out
}

func (h *handset) offer(what, want string) {
	h.x.t.Helper()
	list := h.offers()
	if len(list) != 1 || list[0] != want {
		h.x.t.Errorf("%s: %q, expected %q", what, list, want)
	}
}

// reads asks for the facts of a loan.
func (h *handset) reads(offer string, ask object, expected string) clientapi.PhoneLoanFacts {
	h.x.t.Helper()
	f, no := sees[clientapi.PhoneLoanFacts](h, "/phone-loans/cost", object{"offer": offer, "ask": with(object{"account_id": h.x.savings, "language": "en"}, ask)})
	if no != expected {
		h.x.t.Errorf("the facts of %v: %q, expected %q", ask, no, expected)
	}
	if no == "phone_loan_refused" {
		_, err := inside.Ask[clientapi.PhoneLoanFacts](ctx, h.x.door, h.x.in(), "POST", "/phones/phone-loans/cost", object{"token": h.token, "in": object{"offer": offer, "ask": with(object{"account_id": h.x.savings, "language": "en"}, ask)}})
		h.x.t.Fatal(err)
	}
	return f
}

func (h *handset) takes(offer, amount string, change object, expected string) string {
	h.x.t.Helper()
	f := h.reads(offer, object{"amount": amount}, "")
	id := newID()
	yes := with(object{"loan_id": id, "account_id": h.x.savings, "language": "en", "amount": amount, "terms": f.Terms, "pin": martasPIN}, change)
	if yes["proof"] == nil {
		yes["proof"] = h.proof(inside.SignsPay, id, yes["terms"].(string))
	}
	in := object{"offer": offer, "yes": yes}
	h.says("/phone-loans/take", in, expected)
	return id
}

// A client takes a small loan on the phone. What it costs is shown first, the
// next loan is larger when this one was paid back well, and nobody gets one
// with a new phone, a late loan or without money that comes in (12.13).
func TestLoanOnThePhone(t *testing.T) {
	t.Parallel()
	x, h := withPaying(t)
	s := x.tester
	s.noLevelAmounts()
	offer := x.phoneLoan("cash", x.smallLoans("Nano loan"), nil)
	h.offer("with a new phone", "ትንሽ ብድር 100.00 1000.00 new_phone")
	h.reads(offer, object{"amount": "500"}, "phone_loan_no_new_phone")
	x.sql(`UPDATE devices.registration SET active_at = active_at - interval '30 days'`)
	h.offer("the first loan", "ትንሽ ብድር 100.00 1000.00 yes")
	h.reads(offer, object{"amount": "1000.01"}, "phone_loan_much")
	h.reads(offer, object{"amount": "99"}, "phone_loan_little")
	h.reads(offer, object{"amount": "500", "count": 2}, "field_wrong")
	h.reads(offer, object{"amount": "500", "account_id": x.other}, "account_not_usable")
	f := h.reads(offer, object{"amount": "1000"}, "")
	x.expect("the facts", words(f.Amount, f.Payout, f.Apart, f.Repaid, len(f.Plan), len(f.Costs) > 0, len(f.Terms)), "1000.00 1000.00 0.00 1015.00 1 true 64")

	before := x.lies(x.savings)
	h.takes(offer, "1000", object{"pin": "111222"}, "pin_wrong")
	h.takes(offer, "1000", object{"terms": "other"}, "loan_terms_changed")
	h.takes(offer, "1000", object{"proof": h.proof(inside.SignsPay, newID(), f.Terms)}, "proof_wrong")
	x.expect("nothing came", x.lies(x.savings), before)
	loan := h.takes(offer, "1000", nil, "")
	x.expect("the money is there", words(before, x.lies(x.savings)), "100000.00 101000.00")
	h.offer("one at a time", "ትንሽ ብድር 100.00 1000.00 running")
	page, no := sees[clientapi.LoanPage](h, "/loans/one", object{"id": loan})
	x.expect("the loan in the app", words(no, page.Open, page.GiveBackUntil != nil, page.Share), "1015.00 true <nil>")

	h.says("/loans/give-back", object{"id": loan, "pin": "111222"}, "pin_wrong")
	h.says("/loans/give-back", object{"id": newID(), "pin": martasPIN}, "not_found")
	h.says("/loans/give-back", object{"id": loan, "pin": martasPIN}, "")
	x.expect("given back without a cost", x.lies(x.savings), before)
	h.offer("that is no loan paid back well", "ትንሽ ብድር 100.00 1000.00 yes")

	loan = h.takes(offer, "1000", nil, "")
	s.does("/loans/"+loan+"/payments", object{"version": 1, "account_id": x.savings, "amount": "1015", "what": "pay", "on": s.businessDate()}, "")
	h.offer("the next one is larger", "ትንሽ ብድር 100.00 1500.00 yes")
	a := s.read("/phone-loans")["items"].([]any)[0].(object)
	x.expect("the offer", words(a["given"], a["running"], a["late"], a["owed"], a["product"], a["currency"]), "2 0 0 0.00 Nano loan ETB")

	s.does("/phone-loans/"+offer+"/stop", object{"reason": "Too many"}, "")
	if list := h.offers(); len(list) != 0 {
		t.Errorf("after the stop: %v", list)
	}
	s.does("/phone-loans/"+offer+"/stop", object{"reason": "Too many"}, "phone_loan_closed")
	s.balanced()
}

// A bill is paid with a loan, in one step. When the money comes back whole,
// the loan ends with it and costs nothing.
func TestPayingLater(t *testing.T) {
	t.Parallel()
	x, h := withPaying(t)
	s := x.tester
	s.noLevelAmounts()
	x.sql(`UPDATE devices.registration SET active_at = active_at - interval '30 days'`)
	offer := x.phoneLoan("pay_later", x.smallLoans("Buy now"), object{"first": "1500", "most": "3000"})
	x.loads(x.partner, "5000", "T-1", "")
	x.owes["amount"] = "400"
	x.program.answer(func(c inside.PartnerCall) inside.PartnerResult {
		r := plays(c, inside.ResultPaid)
		if r.Found["token"] = "1111 2222 3333 4444"; c.Service.Service == "name_check" {
			r.Found = x.owes
		}
		return r
	})
	before := x.lies(x.savings)
	later := func(expected string) (uuid.UUID, string) {
		t.Helper()
		q := h.ask(object{"kind": "bill", "biller_id": x.biller, "number": meter}, "")
		f := h.reads(offer, object{"amount": *q.Total}, "")
		loan := newID()
		yes := object{"offer_id": offer, "loan_id": loan, "language": "en", "terms": f.Terms}
		h.agrees(q, object{"later": yes}, "proof_wrong") // the loan is signed too
		r := h.agrees(q, object{"later": yes, "proof": h.proof(inside.SignsPay, q.Id.String(), *q.Total, loan, f.Terms)}, expected)
		return r.Id, loan
	}
	h.takes(offer, "500", nil, "phone_loan_closed")
	paid, loan := later("")
	x.expect("the account pays nothing now", x.lies(x.savings), before)
	x.work()
	r, _ := sees[clientapi.Receipt](h, "/pay/one", object{"id": paid})
	x.expect("the bill is paid", words(r.State), "paid")
	page, _ := sees[clientapi.LoanPage](h, "/loans/one", object{"id": loan})
	x.expect("the loan", words(page.Account.Balance), r.Total)
	x.later(2)

	x.owes["partner_reference"] = "B-2"
	x.says(inside.ResultFailed)
	paid, loan = later("")
	x.work()
	x.due()
	r, _ = sees[clientapi.Receipt](h, "/pay/one", object{"id": paid})
	x.expect("it came back", words(r.State), "returned")
	x.expect("and the loan is over", words(x.lies(x.savings), s.read("/loans/" + loan)["loan"].(object)["status"]), before+" cancelled")
	s.balanced()
}

// An advance takes its share of what came in each day.
func TestAdvanceOnThePhone(t *testing.T) {
	t.Parallel()
	x, h := withPaying(t)
	s := x.tester
	s.noLevelAmounts()
	x.sql(`UPDATE devices.registration SET active_at = active_at - interval '30 days'`)
	x.phoneLoan("advance", x.smallLoans("Advance"), object{"share": 20})
	h.offer("without sales", "ትንሽ ብድር 100.00 0.00 income")
	x.sends("12000")
	h.offer("with sales", "ትንሽ ብድር 100.00 1000.00 yes")
	offer := s.read("/phone-loans")["items"].([]any)[0].(object)["id"].(string)
	x.later(1)
	loan := h.takes(offer, "1000", nil, "")
	x.sends("1500")
	x.later(1)
	s.troubles(0)
	open := s.read("/loans/" + loan)["loan"].(object)["balance"]
	x.expect("20 percent of 1500, 15 of it for interest", words(open), "715.00")
	x.sends("9000")
	x.later(1)
	x.expect("never more than is open", s.read("/loans/" + loan)["loan"].(object)["status"].(string), "closed")
	s.balanced()
}
