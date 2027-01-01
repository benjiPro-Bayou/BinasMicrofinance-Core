package app

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"binascore.local/backend/gen/clientapi"
)

// sees asks for something in the app of the client, as the client program does.
func sees[Out any](h *handset, path string, in any) (Out, string) {
	h.x.t.Helper()
	return asks[Out](h.x, path, object{"token": h.token, "in": in})
}

func (h *handset) says(path string, in any, expected string) {
	h.x.t.Helper()
	if _, no := sees[clientapi.Done](h, path, in); no != expected {
		h.x.t.Errorf("%s: %q, expected %q", path, no, expected)
	}
}

// A statement fits the balances of the core on both days, whatever the days
// are (A8.2, A8.16, A8.17, A8.18).
func TestStatementInTheApp(t *testing.T) {
	t.Parallel()
	x := withPhones(t)
	h := x.uses()
	if no := x.pays("250.25"); no != "" {
		t.Fatal(no)
	}
	list, no := sees[clientapi.Accounts](h, "/accounts", nil)
	x.expect("the accounts", words(no, list.Today, len(list.Items), list.Items[0].Kind, list.Items[0].Balance, list.Items[0].Free), "2026-12-24 1 savings 99749.75 99749.75")
	page, no := sees[clientapi.AccountPage](h, "/accounts/one", object{"id": x.savings})
	x.expect("the account", words(no, page.Account.OpenedOn, page.Held, len(page.Lines), page.Lines[0].Amount, *page.Lines[0].Balance, page.Lines[1].Amount), "2026-12-24 0.00 2 -250.25 99749.75 100000.00")

	ask := func(from, until string) (clientapi.Statement, string) {
		return sees[clientapi.Statement](h, "/statement", object{"account": x.savings, "from": from, "until": until})
	}
	s, no := ask("2026-12-24", "2026-12-24")
	x.expect("the statement", words(no, s.Start, s.In, s.Out, s.End, len(s.Lines), s.Name), "0.00 100000.00 250.25 99749.75 2 Marta Of Marta")
	sum := x.copy.db.Count(t, `SELECT (sum(amount) * 100)::int FROM accounts.movement WHERE account_id = '`+x.savings+`'`)
	if end := decimal.RequireFromString(s.End).Shift(2).IntPart(); end != int64(sum) {
		t.Errorf("the end %s is not what was booked: %d", s.End, sum)
	}
	for _, d := range []struct{ from, until, want string }{{"2026-12-25", "2026-12-24", "days_turned"}, {"2026-12-24", "2026-12-25", "day_to_come"}, {"2026-12-01", "2026-12-24", "day_before_opening"}} {
		if _, no := ask(d.from, d.until); no != d.want {
			t.Errorf("from %s until %s: %s", d.from, d.until, no)
		}
	}

	// What belongs to others, or to others as well, is not there.
	yonas := x.people(x.bole, "Yonas")[0].(string)
	his := x.opens(yonas, x.product, nil, "")
	x.deposits(his, "10", nil, "")
	for _, path := range []string{"/accounts/one", "/loans/one"} {
		for _, id := range []string{his, newID()} {
			if _, no := sees[clientapi.AccountPage](h, path, object{"id": id}); no != "not_found" {
				t.Errorf("%s of somebody else: %q", path, no)
			}
		}
	}
	if _, no := sees[clientapi.Statement](h, "/statement", object{"account": his, "from": "2026-12-24", "until": "2026-12-24"}); no != "not_found" {
		t.Errorf("the statement of somebody else: %q", no)
	}
	h.token = "wrong"
	if _, no := sees[clientapi.Accounts](h, "/accounts", nil); no == "" {
		t.Error("anybody sees the accounts")
	}
}

// A client sees the whole cost of a loan, asks for it, and follows it until the
// end. A guarantor agrees in the own app (A8.3, A8.6).
func TestAskingInTheApp(t *testing.T) {
	t.Parallel()
	x := withPhones(t)
	h := x.uses()
	_, _, employee := x.staffOf(x.bole, "lending")
	sample := object{"date": "2026-12-24", "amount": "40000"}
	loan := x.add("/products/loan", "Business loan", with(x.loanTerms(), object{"changeable": true, "amount_most": "900000"}), sample)

	offers, no := sees[clientapi.Products](h, "/products", nil)
	kinds := []string{no}
	for _, p := range offers.Items {
		kinds = append(kinds, string(p.Kind)+"="+p.Name)
	}
	x.expect("what there is", strings.TrimSpace(strings.Join(kinds, " ")), "loan=Business loan savings=Plain savings")
	cost, no := sees[clientapi.LoanCost](h, "/loan-cost", object{"product_id": loan, "amount": "40000", "count": 12})
	total := decimal.Zero
	for _, p := range cost.Plan {
		total = total.Add(decimal.RequireFromString(p.Total))
	}
	if no != "" || len(cost.Plan) != 12 || total.StringFixed(2) != cost.Repaid || cost.Cost == "0.00" {
		t.Errorf("the cost: %s %+v", no, cost)
	}
	if _, no := sees[clientapi.LoanCost](h, "/loan-cost", object{"product_id": loan, "amount": "1"}); no != "sample_outside" {
		t.Errorf("one birr: %q", no)
	}

	id := newID()
	form := object{"id": id, "what": "loan", "product_id": loan, "details": object{"amount": "40000", "count": 12, "purpose": "Buy stock", "income": "30000", "note": "For the holidays"}}
	h.says("/requests/new", form, "")
	h.says("/requests/new", form, "")
	h.says("/requests/new", with(form, object{"id": newID(), "details": object{}}), "field_missing")
	h.says("/requests/new", object{"id": newID(), "what": "savings", "product_id": loan, "details": object{}}, "product_closed")
	h.says("/requests/new", object{"id": newID(), "what": "data", "details": object{"field": "name"}}, "field_missing")
	wish := newID()
	h.says("/requests/new", object{"id": wish, "what": "savings", "product_id": x.product, "details": object{"note": "For school"}}, "")
	fix := newID()
	h.says("/requests/new", object{"id": fix, "what": "data", "details": object{"field": "name", "note": "Marta Abebe"}}, "")
	state := func(id string) string {
		list, no := sees[clientapi.Requests](h, "/requests", nil)
		for _, r := range list.Items {
			if r.Id.String() == id {
				stage, answer := "", ""
				if r.Stage != nil {
					stage = string(*r.Stage)
				}
				if r.Answer != nil {
					answer = *r.Answer
				}
				return words(no, r.Number, r.State, stage, answer)
			}
		}
		return "nothing"
	}
	x.expect("asked", state(id), "R-1 open")
	if x.texts("requests.taken") != 3 {
		t.Errorf("messages: %d", x.texts("requests.taken"))
	}

	// The staff of the branch see it and make the application, with a checker.
	x.expect("the list", x.officer.sees("/client-requests", "number"), "R-1, R-2, R-3")
	full := x.officer.read("/client-requests/" + id)
	x.expect("what it says", words(full["details"].(object)["purpose"], full["details"].(object)["amount"]), "Buy stock 40000")
	x.officer.does("/client-requests/"+wish+"/loan", object{"version": 1, "officer_id": employee, "payout_on": "2026-12-28"}, "request_no_loan")
	x.officer.does("/client-requests/"+id+"/loan", object{"version": 1, "officer_id": employee, "payout_on": "2026-12-28"}, "")
	x.expect("in work", state(id), "R-1 working contact")
	application := x.officer.read("/client-requests/" + id)["request"].(object)["result_id"].(string)
	x.officer.does("/client-requests/"+id+"/answer", object{"version": 2, "done": true}, "request_taken")
	x.officer.does("/client-requests/"+wish+"/answer", object{"version": 1, "done": false}, "field_missing")
	x.officer.does("/client-requests/"+wish+"/answer", object{"version": 1, "done": false, "answer": "You have such an account"}, "")
	x.expect("refused", state(wish), "R-2 refused  You have such an account")
	h.says("/requests/withdraw", object{"id": wish}, "request_over")
	x.officer.does("/client-requests/"+fix+"/answer", object{"version": 1, "done": true}, "")
	x.expect("done", state(fix), "R-3 done")

	// Marta stands for somebody else. The yes needs the PIN and ends with the decision.
	yonas := x.people(x.bole, "Yonas")[0].(string)
	other := newID()
	x.officer.put("/loan-applications/"+other, object{"version": 0, "client_id": yonas, "product_id": loan, "officer_id": employee, "payout_on": "2026-12-28",
		"members": []object{{"client_id": yonas, "amount": "20000", "income": "30000"}}, "guarantors": []object{{"client_id": x.marta, "amount": "5000", "relationship": "Friend", "answer": "waiting"}}, "security": []any{}, "files": []any{}}, "")
	stands := func() string {
		list, no := sees[clientapi.Guarantees](h, "/guarantees", nil)
		out := []string{no}
		for _, g := range list.Items {
			out = append(out, words(g.Borrower, g.Loan, g.Amount, g.Answer, g.MayAnswer))
		}
		return strings.TrimSpace(strings.Join(out, " "))
	}
	x.expect("asked to stand", stands(), "Yonas Of Yonas 20000.00 5000.00 waiting true")
	h.says("/guarantees/answer", object{"id": other, "yes": true, "pin": "829301"}, "pin_wrong")
	h.says("/guarantees/answer", object{"id": application, "yes": true, "pin": martasPIN}, "not_found")
	h.says("/guarantees/answer", object{"id": other, "yes": true, "pin": martasPIN}, "")
	x.expect("yes", stands(), "Yonas Of Yonas 20000.00 5000.00 yes true")
	x.expect("staff see it", words(x.officer.read("/loan-applications/" + other)["guarantors"].([]any)[0].(object)["answer"]), "yes")

	// What was asked can be taken back while nothing was paid out.
	h.says("/requests/withdraw", object{"id": id}, "")
	x.expect("taken back", state(id), "R-1 withdrawn withdrawn")
	x.expect("the application", words(x.officer.read("/loan-applications/" + application)["application"].(object)["stage"]), "withdrawn")
}

// Complaints, the inbox, the own data and the branches (A8.6, A8.9, A8.15).
func TestHelpInTheApp(t *testing.T) {
	t.Parallel()
	x := withPhones(t)
	h := x.uses()

	said, no := sees[clientapi.Complaint](h, "/complaints/new", object{"id": newID(), "about": "payment", "said": "The machine kept my money", "call": true})
	x.expect("a complaint", words(no, said.Number, said.About, said.State), "C-1 payment open")
	said, no = sees[clientapi.Complaint](h, "/complaints/new", object{"id": newID(), "about": "person", "said": "Somebody was rude"})
	x.expect("about a person", words(no, said.Number, said.About, said.Said), "C-2 person Somebody was rude")
	x.expect("staff see them", x.sees("/complaints", "came"), "app, app")
	all, no := sees[clientapi.Complaints](h, "/complaints", nil)
	x.expect("the list", words(no, len(all.Items)), "2")

	// Every message stands in the app, also when the SMS is switched off.
	inbox := func() clientapi.Inbox {
		out, no := sees[clientapi.Inbox](h, "/inbox", nil)
		if no != "" {
			t.Fatal(no)
		}
		return out
	}
	first := inbox()
	if first.Unread != len(first.Items) || first.Items[0].Kind != "complaints.taken" || !strings.Contains(first.Items[0].Text, "C-2") {
		t.Errorf("the inbox: %+v", first)
	}
	h.says("/inbox/read", object{"until": first.Items[0].Id}, "")
	h.says("/ways/save", object{"sms": false, "email": false}, "")
	ways, _ := sees[clientapi.Ways](h, "/ways", nil)
	x.expect("the ways", words(ways.Sms, ways.Email), "false false")
	before := x.texts("complaints.taken")
	sees[clientapi.Complaint](h, "/complaints/new", object{"id": newID(), "about": "fee", "said": "What is this fee?"})
	if after := inbox(); x.texts("complaints.taken") != before || after.Unread != 1 || len(after.Items) != len(first.Items)+1 {
		t.Errorf("without SMS: %d messages, %d of %d not read", x.texts("complaints.taken")-before, after.Unread, len(after.Items))
	}

	mine, no := sees[clientapi.MyData](h, "/my-data", nil)
	x.expect("the own data", words(no, mine.Name, len(mine.Permissions), mine.Permissions[0].Given), "Marta Of Marta 3 false")
	if strings.Contains(mine.Mobile, "09"+name4("Marta")) || mine.Mobile == "" {
		t.Errorf("the phone number: %s", mine.Mobile)
	}
	for _, given := range []bool{true, false} {
		h.says("/my-data/permission", object{"what": "bureau", "given": given}, "")
		list := x.officer.read("/clients/" + x.marta + "/permissions")["items"].([]any)
		x.expect("the permission", words(list[1].(object)["what"], list[1].(object)["given"]), words("bureau", given))
	}
	h.says("/my-data/permission", object{"what": "all", "given": true}, "not_in_list")

	where, no := sees[clientapi.Branches](h, "/branches", nil)
	if no != "" || len(where.Items) == 0 || !where.Items[0].Own {
		t.Errorf("the branches: %s %+v", no, where)
	}
}
