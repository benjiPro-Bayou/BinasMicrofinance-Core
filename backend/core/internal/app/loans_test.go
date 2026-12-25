package app

import (
	"strings"
	"testing"

	"binascore.local/backend/platform/config"
	"github.com/google/uuid"
)

// lending is an institution with own capital of two million, a branch and two
// products: a simple one, and one with every condition.
type lending struct {
	tester
	bole                  string
	officer, manager      tester
	employee              string
	simple, strict, terms string
	payout                string // the day on which loans are paid out
}

func lends(t *testing.T) lending { return lendsSince(t, "2026-12-24", "2026-12-28", "2026-07-07") }

// lendsSince begins on another day, so that the day end has room to run.
func lendsSince(t *testing.T, today, payout, opened string, also ...func(*config.Config)) lending {
	t.Helper()
	l := lending{payout: payout}
	l.tester, l.bole = withStaff(t, today, also...)
	l.officer, l.manager, l.employee = l.staffOf(l.bole, "bole")
	l.does("/ledger/opening-balances", object{"office_id": l.bole, "currency": "ETB", "date": opened,
		"debit": []object{part(l.account("10200"), "2000000")}, "credit": []object{part(l.account("31100"), "2000000")}}, "")
	terms := with(l.loanTerms(), object{"changeable": true, "loan_type": "business", "amount_most": "900000"})
	sample := object{"date": today, "amount": "40000"}
	l.simple = l.add("/products/loan", "Business loan", terms, sample)
	l.strict = l.add("/products/loan", "Women loan", with(terms, object{"women_only": true, "age_least": 18, "age_most": 60, "guarantee": true, "guarantee_percent": "20", "security_percent": "50", "committee_above": "50000",
		"active_most": 1, "from_pay": true, "bureau_check": true, "score_least": 500, "changeable": false}), sample)
	return l
}

// ask is the form for one person.
func (l lending) form(client, amount string, more object) object {
	return with(object{"version": 0, "client_id": client, "product_id": l.simple, "officer_id": l.employee, "payout_on": l.payout,
		"members": []object{{"client_id": client, "amount": amount, "income": "30000"}}, "guarantors": []any{}, "security": []any{}, "files": []any{}}, more)
}

func (l lending) loan(id string) object {
	l.t.Helper()
	return l.officer.read("/loan-applications/" + id)
}

// moves puts an application into a stage.
func (l lending) goes(id, stage string, more object, expected string) {
	l.t.Helper()
	l.officer.does("/loan-applications/"+id+"/stage", with(object{"version": l.loan(id)["version"], "stage": stage, "owner_id": l.employee}, more), expected)
}

// asks makes an application that is ready to be decided.
func (l lending) asks(form object) string {
	l.t.Helper()
	id := newID()
	l.officer.put("/loan-applications/"+id, form, "")
	l.goes(id, "checks", nil, "")
	return id
}

// approval is the yes to what was asked for.
func (l lending) approval(id string, more object) object {
	l.t.Helper()
	a := l.loan(id)
	amounts := []any{}
	for _, m := range a["members"].([]any) {
		amounts = append(amounts, object{"client_id": m.(object)["client"].(object)["id"], "amount": m.(object)["asked"]})
	}
	return with(object{"version": a["version"], "amounts": amounts, "payout_on": l.payout}, more)
}

func (l lending) approves(id, expected string) {
	l.t.Helper()
	l.officer.does("/loan-applications/"+id+"/approve", l.approval(id, nil), expected)
}

func (l lending) accepts(id, client string, more object, expected string) {
	l.t.Helper()
	form := object{"version": l.loan(id)["version"], "answer": "yes", "language": "en", "read_out": false, "files": []any{}}
	if more["files"] == nil && more["answer"] != "no" {
		form["files"] = []any{l.officer.upload("signed.png", picture(), "")}
	}
	l.officer.does("/loan-applications/"+id+"/facts/"+client, with(form, more), expected)
}

// checks gives the results of an application, such as "debt fine".
func checksOf(a object, what string) string {
	var out []string
	for _, c := range a["checks"].([]any) {
		if c := c.(object); c["what"] == what {
			out = append(out, c["result"].(string))
		}
	}
	return strings.Join(out, " ")
}

func TestLoanForOnePerson(t *testing.T) {
	t.Parallel()
	l := lends(t)
	stranger, _, _ := l.staffOf(l.office("Piassa", "PI", "Branch", l.top()), "piassa")
	people := l.people(l.bole, "Almaz", "Tigist")
	almaz, tigist := people[0].(string), people[1].(string)
	at := "/loan-applications/"

	// The preview is the schedule of the calculator (A1.5).
	form := l.form(almaz, "40000", object{"members": []object{{"client_id": almaz, "amount": "40000", "purpose": "Buy stock", "income": "10000", "expenses": "4000", "other_loans": "100"}}, "sector": "Trade", "note": "Knows us\nfor years"})
	before := l.officer.does("/loan-applications/check", form, "")
	member := before["members"].([]any)[0].(object)
	same := l.officer.does("/loan-calculator", object{"loans": []object{{"product_id": l.simple, "amount": "40000", "date": "2026-12-28", "office_id": l.bole}}}, "")["loans"].([]any)[0].(object)
	if a, b := string(jsonOf(t, member["terms"])), string(jsonOf(t, same)); a != b {
		t.Errorf("the preview %s is not the calculator %s", a, b)
	}
	// 3,667.20 a month and 100 elsewhere of an income of 10,000 (A16.2).
	if debt := member["debt"].(object); words(debt["this_loan"], debt["share"], debt["most"], debt["left"]) != "3667.20 37.67 40 2232.80" || checksOf(before, "debt") != "fine" {
		t.Errorf("the debt: %v", debt)
	}

	// What cannot be.
	for field, x := range map[string]struct {
		change   object
		expected string
	}{
		"client_id":              {object{"client_id": newID()}, "not_found"},
		"product_id":             {object{"product_id": newID()}, "item_not_active"},
		"officer_id":             {object{"officer_id": newID()}, "not_found"},
		"payout_on":              {object{"payout_on": "2026-12-23"}, "date_wrong"},
		"first_on":               {object{"first_on": "2026-12-28"}, "date_wrong"},
		"count":                  {object{"count": 99}, "sample_outside"},
		"rate":                   {object{"rate": "99"}, "sample_outside"},
		"members":                {object{"members": []object{{"client_id": almaz, "amount": "5000"}, {"client_id": tigist, "amount": "5000"}}}, "one_borrower"},
		"members.0.client_id":    {object{"members": []object{{"client_id": tigist, "amount": "5000"}}}, "not_a_member"},
		"members.0.amount":       {object{"members": []object{{"client_id": almaz, "amount": "1000"}}}, "sample_outside"},
		"members.0.income":       {object{"members": []object{{"client_id": almaz, "amount": "5000", "income": "1.001"}}}, "too_many_decimals"},
		"guarantors.0.client_id": {object{"guarantors": []object{{"client_id": almaz, "amount": "5000", "relationship": "Friend", "answer": "yes"}}}, "own_guarantor"},
		"guarantors.0.amount":    {object{"guarantors": []object{{"client_id": tigist, "amount": "0", "relationship": "Friend", "answer": "yes"}}}, "field_wrong"},
		"security.0.item_id":     {object{"security": []object{{"client_id": almaz, "item_id": newID(), "amount": "10"}}}, "security_gone"},
	} {
		if status, a := l.officer.sendOnly("POST", "/loan-applications/check", with(form, x.change), uuid.Nil); status < 400 || a["code"] != x.expected || a["field"] != field {
			t.Errorf("%s: %d %v, expected %s", field, status, a, x.expected)
		}
	}

	// The officer writes it, the manager looks at it. One stage at a time, with
	// the days and the person who works on it (A1.10).
	id := newID()
	asked := l.officer.waits("PUT", at+id, form)
	lines := words(l.manager.read("/requests/" + asked)["lines"])
	for _, text := range []string{"Almaz Of Almaz", "Business loan", "Selam Of bole", "Almaz Of Almaz: ETB 40000.00, Buy stock", "income ETB 10000.00", "this loan ETB 3667.20", "Knows us for years"} {
		if !strings.Contains(lines, text) {
			t.Errorf("who decides does not read %q: %s", text, lines)
		}
	}
	l.manager.says(asked, "approve", "", 200, "approved")
	a := l.loan(id)
	head := a["application"].(object)
	if words(head["stage"], head["days"], head["owner"].(object)["name"], head["amount"], head["members"], a["may_change"]) != "contact 0 Selam Of bole 40000.00 1 true" || len(a["steps"].([]any)) != 1 {
		t.Errorf("a new application: %v", a)
	}
	stranger.ask("GET", at+id, nil, "outside_office")
	if len(stranger.items("/loan-applications")) != 0 || len(l.officer.items("/loan-applications?search=almaz")) != 1 || len(l.officer.items("/loan-applications?search="+words(head["number"])+"&stage=contact&owner="+l.employee+"&client="+almaz)) != 1 ||
		len(l.officer.items("/loan-applications?stage=offer")) != 0 || len(l.officer.items("/loan-applications?client="+tigist)) != 0 {
		t.Error("the lists")
	}
	l.officer.put(at+id, with(form, object{"version": 1, "client_id": tigist, "members": []object{{"client_id": tigist, "amount": "5000"}}}), "client_stays")
	paper := l.officer.upload("licence.png", picture(), "")
	l.officer.put(at+id, with(form, object{"version": 1, "files": []any{paper}}), "")
	l.officer.put(at+id, with(form, object{"version": 1}), "changed_meanwhile")
	if code, _ := l.officer.file("GET", at+id+"/files/"+paper, ""); code != 200 {
		t.Errorf("a paper of the application: %d", code)
	}
	if code, _ := l.officer.file("GET", at+id+"/files/"+newID(), ""); code != 404 {
		t.Errorf("a paper of nobody: %d", code)
	}
	l.approves(id, "loan_stage_wrong")
	l.officer.ask("GET", at+id+"/facts/"+almaz, nil, "no_offer")
	l.goes(id, "contact", nil, "stage_same")
	l.goes(id, "checks", object{"owner_id": newID()}, "not_found")
	l.goes(id, "checks", nil, "")
	l.moveBusinessDate("2026-12-26")
	if lists := l.officer.read("/loan-applications/form")["lists"].(object); len(lists) != 3 || lists["purpose"] == nil {
		t.Errorf("the lists: %v", lists)
	}
	stages := l.officer.read("/loan-applications/summary")["stages"].([]any)
	if texts(stages, "stage") != "contact, documents, checks, offer, ready" || texts(stages, "longest") != "0, 0, 2, 0, 0" || texts(stages, "count") != "0, 0, 1, 0, 0" {
		t.Errorf("the stages: %v", stages)
	}

	// The decision. Nobody gives more than what was asked for here.
	yes := l.approval(id, nil)
	l.officer.does(at+id+"/approve", with(yes, object{"amounts": []object{{"client_id": almaz, "amount": "41000"}}}), "above_asked")
	l.officer.does(at+id+"/approve", with(yes, object{"amounts": []object{{"client_id": tigist, "amount": "4100"}}}), "not_a_member")
	l.officer.does(at+id+"/approve", with(yes, object{"payout_on": "2026-12-25"}), "date_wrong")
	l.officer.does(at+id+"/approve", with(yes, object{"amounts": []object{{"client_id": almaz, "amount": "30000"}}, "condition": "Opens a savings account"}), "")
	a = l.loan(id)
	member = a["members"].([]any)[0].(object)
	if words(a["approved_on"], a["offer_until"], a["condition"], a["may_change"], member["approved"], member["terms"].(object)["installments"].([]any)[0].(object)["payment"]) != "2026-12-26 2027-01-09 Opens a savings account false 30000.00 2750.40" ||
		a["application"].(object)["amount"] != "30000.00" {
		t.Errorf("after the yes: %v", a)
	}
	l.officer.put(at+id, with(form, object{"version": a["version"]}), "loan_decided")
	l.officer.does("/clients/"+almaz+"/status", object{"version": l.version(almaz), "status": "closed", "reason": "Moved away"}, "client_holds")

	// The facts sheet, with the figures of the schedule (A16.1).
	facts := l.officer.read(at + id + "/facts/" + almaz)
	if cost := texts(facts["cost"], "says"); !strings.HasPrefix(cost, "ETB 30000.00, ETB 30000.00, ETB 0.00, ETB 3004.") || facts["title"] != "Your loan facts" || facts["until"] != "2027-01-09" || string(jsonOf(t, facts["terms"])) != string(jsonOf(t, member["terms"])) {
		t.Errorf("the facts: %v", facts)
	}
	l.officer.ask("GET", at+id+"/facts/"+almaz+"?language=xx", nil, "language_unknown")
	l.officer.ask("GET", at+id+"/facts/"+tigist, nil, "not_found")
	if am := l.officer.read(at + id + "/facts/" + almaz + "?language=am"); am["in_language"] != false || am["language"] != "am" {
		t.Errorf("without words in Amharic: %v", am)
	}
	l.accepts(id, almaz, object{"files": []any{}}, "paper_missing")
	l.accepts(id, almaz, object{"language": "am"}, "read_out_needed")
	l.accepts(id, almaz, object{"language": "am", "read_out": true}, "")
	a = l.loan(id)
	if words(a["application"].(object)["stage"], a["members"].([]any)[0].(object)["answer"], texts(a["steps"], "stage"), len(a["files"].([]any))) != "ready yes ready, offer, checks, contact 2" {
		t.Errorf("after the client said yes: %v", a)
	}
	if kept := l.officer.read(at + id + "/facts/" + almaz); words(kept["language"], kept["answer"]) != "am yes" {
		t.Errorf("the sheet that the client saw: %v", kept)
	}
	l.accepts(id, almaz, nil, "answered_already")

	// The yes is taken back, and the client changes the mind after the next one.
	l.goes(id, "documents", nil, "field_missing")
	l.goes(id, "checks", object{"reason": "The shop has moved"}, "")
	l.approves(id, "")
	l.moveBusinessDate("2027-01-10")
	l.accepts(id, almaz, nil, "offer_over")
	l.accepts(id, almaz, object{"answer": "no"}, "")
	if a = l.loan(id); a["application"].(object)["stage"] != "withdrawn" || a["reason"] == nil {
		t.Errorf("after the client said no: %v", a)
	}
	l.goes(id, "checks", nil, "loan_stage_wrong")

	// Rejected.
	other := l.asks(l.form(tigist, "5000", object{"payout_on": "2027-01-11"}))
	l.officer.does(at+other+"/end", object{"version": 2, "how": "rejected", "reason": " "}, "field_missing")
	l.officer.does(at+other+"/end", object{"version": 2, "how": "rejected", "reason": "No papers"}, "")
	if got := l.officer.items("/loan-applications?stage=rejected"); len(got) != 1 || len(l.officer.items("/loan-applications")) != 0 {
		t.Errorf("rejected: %v", got)
	}
}

// One application of a group is one loan for each member, and the totals are
// the same (A1.9).
func TestLoanForAGroup(t *testing.T) {
	t.Parallel()
	l := lends(t)
	people := l.people(l.bole, "Almaz", "Tigist", "Hana", "Sara", "Ruth")
	members := people[:4]
	group := l.group(l.bole, "Abeba", members, nil)
	list := []object{}
	for n, m := range members {
		list = append(list, object{"client_id": m, "amount": []string{"10000", "20000", "30000", "5000.50"}[n], "income": "30000"})
	}
	form := l.form(group, "", object{"members": list})
	l.officer.put("/loan-applications/"+newID(), with(form, object{"members": append(list[:3:3], object{"client_id": people[4], "amount": "5000"})}), "not_a_member")
	l.officer.put("/loan-applications/"+newID(), with(form, object{"members": append(list[:3:3], list[0])}), "row_twice")
	id := l.asks(form)
	a := l.loan(id)
	if a["application"].(object)["amount"] != "65000.50" || texts(a["members"], "asked") != "10000.00, 20000.00, 30000.00, 5000.50" {
		t.Errorf("the loans of the group: %v", a)
	}
	// A member of an open application stays.
	l.changes("POST", group, "/members", object{"add": []any{}, "remove": []any{members[0]}, "reason": "Moves"}, "group_loan")
	yes := l.approval(id, nil)
	l.officer.does("/loan-applications/"+id+"/approve", with(yes, object{"amounts": yes["amounts"].([]any)[:3]}), "member_missing")
	l.approves(id, "")
	for n, m := range members {
		l.accepts(id, m.(string), object{"answer": []string{"yes", "no", "yes", "yes"}[n]}, "")
		if stage := l.loan(id)["application"].(object)["stage"]; (stage == "ready") != (n == 3) {
			t.Errorf("after %d answers: %v", n+1, stage)
		}
	}
	if a = l.loan(id); a["application"].(object)["amount"] != "45000.50" {
		t.Errorf("without the one who said no: %v", a["application"])
	}
}

func TestWhatALoanNeeds(t *testing.T) {
	t.Parallel()
	l := lends(t)
	people := l.people(l.bole, "Almaz", "Tigist", "Hana")
	almaz, tigist, hana := people[0].(string), people[1].(string), people[2].(string)
	committee := []tester{}
	for _, name := range []string{"abel.committee", "beza.committee", "chala.committee", "dagim.committee"} {
		_, code := l.newUser(name, object{"roles": []any{l.as("Credit committee")}})
		committee = append(committee, l.begin(name, code))
	}
	gold := l.add("/risk-rules/collateral_type", "Gold", object{"quality": "21 carat", "unit": "gram", "currency": "ETB", "price": "1000", "share": "80"}, object{"quantity": "10"})
	chain := newID()
	thing := object{"version": 0, "type_id": gold, "name": "Gold chain", "quantity": "50", "files": []any{}, "status": "here"}
	l.officer.put("/clients/"+almaz+"/collateral/"+chain, thing, "") // 40,000 can be lent on it

	allowed := []object{{"client_id": almaz, "amount": "60000", "income": "30000", "bureau_agreed_on": "2026-12-20"}}
	form := l.form(almaz, "60000", object{"product_id": l.strict, "members": allowed})
	l.officer.put("/loan-applications/"+newID(), with(form, object{"count": 6}), "terms_stay")
	a := l.officer.does("/loan-applications/check", form, "")
	for what, expected := range map[string]string{"guarantors": "stops", "security": "stops", "employer": "stops", "committee": "higher", "bureau": "look", "score": "look", "age": "fine", "client": "fine", "debt": "fine", "one_client": "fine"} {
		if got := checksOf(a, what); got != expected {
			t.Errorf("%s: %s, expected %s", what, got, expected)
		}
	}
	guarantor := object{"client_id": tigist, "amount": "12000", "relationship": "Family", "answer": "waiting"}
	id := l.asks(with(form, object{"employer": "Company 7", "guarantors": []object{guarantor}, "security": []object{{"client_id": almaz, "item_id": chain, "amount": "30000"}}}))
	l.approves(id, "guarantee_missing")
	guarantor["answer"] = "yes"
	form = with(form, object{"version": 2, "employer": "Company 7", "guarantors": []object{guarantor}, "security": []object{{"client_id": almaz, "item_id": chain, "amount": "30000"}}})
	l.officer.put("/loan-applications/"+id, form, "")
	l.approves(id, "committee_needed")
	// The committee is two persons at least, whatever the rules say.
	asked := l.officer.waits("POST", "/loan-applications/"+id+"/committee", l.approval(id, nil))
	// Everybody votes once, and one no does not end it (A2.5).
	committee[2].says(asked, "reject", "Too much", 409, "votes_only")
	committee[2].says(asked, "against", "", 422, "field_missing")
	committee[2].says(asked, "against", "Too much for this shop", 200, "waiting")
	committee[2].says(asked, "approve", "", 409, "answered_already")
	committee[3].says(asked, "abstain", "I know the family", 200, "waiting")
	committee[0].says(asked, "approve", "", 200, "waiting")
	r := committee[0].read("/requests/" + asked)["request"].(object)
	l.expect("the votes", words(r["yes"], r["votes"].(object)["no"], r["votes"].(object)["abstained"], r["checkers"]), "[abel committee] [chala committee] [dagim committee] 2")
	if stage := l.loan(id)["application"].(object)["stage"]; stage != "checks" {
		t.Errorf("after one of the committee: %v", stage)
	}
	committee[1].says(asked, "approve", "", 200, "approved")
	if a = l.loan(id); a["application"].(object)["stage"] != "offer" || a["committee"] != true {
		t.Errorf("after the committee: %v", a)
	}
	one := object{"version": 0, "action": "loans.committee.approve", "steps": []object{{"from_amount": "0", "who": []object{{"kind": "right"}}}}, "then_higher": true, "reason": "Faster", "status": "active"}
	l.put("/approval-rules/"+newID(), one, "people_missing")

	// The chain counts once, and it stays as long as the loan needs it (A16.5).
	second := l.form(hana, "20000", object{"security": []object{{"client_id": almaz, "item_id": chain, "amount": "15000"}}})
	a = l.officer.does("/loan-applications/check", second, "")
	if checksOf(a, "security") != "stops fine" && checksOf(a, "security") != "stops" {
		t.Errorf("the same chain twice: %v", a["checks"])
	}
	l.approves(l.asks(second), "security_used")
	l.approves(l.asks(l.form(hana, "20000", object{"security": []object{{"client_id": almaz, "item_id": chain, "amount": "10000"}}})), "")
	l.officer.put("/clients/"+almaz+"/collateral/"+chain, with(thing, object{"version": 1, "quantity": "49"}), "security_in_use")
	l.officer.put("/clients/"+almaz+"/collateral/"+chain, with(thing, object{"version": 1, "status": "gone", "reason": "Sold"}), "security_in_use")
	l.officer.put("/clients/"+almaz+"/collateral/"+chain, with(thing, object{"version": 1, "quantity": "51"}), "")
	l.approves(l.asks(with(l.form(almaz, "10000", nil), object{"product_id": l.strict, "members": []object{{"client_id": almaz, "amount": "10000", "income": "30000", "bureau_agreed_on": "2026-12-20"}}, "employer": "Company 7", "guarantors": []object{{"client_id": tigist, "amount": "2000", "relationship": "Family", "answer": "yes"}},
		"security": []object{{"client_id": almaz, "item_id": chain, "amount": "100"}}})), "too_many_loans")

	// A client whom the compliance office has not agreed to, and the branch
	// does not learn why.
	l.useNames(sanctionsList, "Name\nHana Of Hana\n")
	l.worksOnClients()
	last := l.asks(l.form(hana, "5000", nil))
	code, answer := l.officer.sendOnly("POST", "/loan-applications/"+last+"/approve", l.approval(last, nil), uuid.Must(uuid.NewV7()))
	if words(code, answer["code"]) != "409 compliance_first" || strings.Contains(strings.ToLower(words(answer)), "list") {
		t.Errorf("a client on a list: %d %v", code, answer)
	}
	// Two records in the same application cannot be joined.
	l.joinsNot(almaz, tigist)
}

// As many as were needed for the yes say no, and it is over. Who looks after
// the client does not vote (A2.5), and the application goes along when somebody
// else does (A2.7).
func TestCommitteeSaysNo(t *testing.T) {
	t.Parallel()
	l := lends(t)
	almaz := l.people(l.bole, "Almaz")[0].(string)
	member := func(name string) tester {
		_, code := l.newUser(name, object{"roles": []any{l.as("Credit committee")}})
		return l.begin(name, code)
	}
	abel, beza := member("abel.committee"), member("beza.committee")
	own := l.officer
	l.put("/users/"+own.user.String()+"/roles", object{"version": l.read("/users/" + own.user.String())["version"], "roles": []any{l.as("Loan officer"), l.as("Credit committee")}}, "")
	id := l.asks(l.form(almaz, "5000", nil))
	request := l.waits("POST", "/loan-applications/"+id+"/committee", l.approval(id, nil))
	own.says(request, "approve", "", 409, "own_client")
	if len(own.items("/requests?list=to_check&kind=loans")) != 0 || len(abel.items("/requests?list=to_check&kind=loans")) != 1 || len(abel.items("/requests?list=to_check&kind=committee")) != 1 || len(abel.items("/requests?list=to_check&kind=clients")) != 0 {
		t.Error("what waits for the committee")
	}
	if n := abel.read("/requests/numbers"); words(n["to_check"], n["loans"], n["committee"], n["clients"], n["other"]) != "1 1 1 0 0" {
		t.Errorf("the numbers: %v", n)
	}
	abel.says(request, "against", "The shop is new", 200, "waiting")
	beza.says(request, "against", "No records", 200, "rejected")
	if stage := l.loan(id)["application"].(object)["stage"]; stage != "checks" {
		t.Errorf("after two times no: %v", stage)
	}
	history := beza.read("/requests/" + request)["history"].([]any)
	// Its meetings. Only who may vote is a member, and the members hear of it.
	who := l.items("/committee/members?office=" + l.bole)
	if got := names(who); !strings.Contains(got, "abel committee") || !strings.Contains(got, "beza committee") || strings.Contains(got, "manager bole") {
		t.Errorf("who may vote: %s", got)
	}
	members := []any{abel.user, beza.user}
	meeting, path := object{"version": 0, "office_id": l.bole, "held_on": "2026-12-28", "starts_at": "10:00", "place": "Bole branch", "members": members, "state": "planned"}, "/committee/meetings/"+newID()
	l.put(path, with(meeting, object{"held_on": "2026-12-23"}), "date_wrong")
	l.put(path, with(meeting, object{"starts_at": "25:00"}), "field_wrong")
	l.put(path, with(meeting, object{"members": []any{members[0], members[0]}}), "people_missing")
	l.put(path, with(meeting, object{"members": []any{members[0], l.manager.user}}), "not_in_list")
	l.put(path, with(meeting, object{"state": "held", "note": "Two loans"}), "date_wrong")
	l.put(path, meeting, "")
	if got := abel.items("/me/notices"); len(got) == 0 || !strings.Contains(words(got[0]), "28 Dec 2026, 10:00, Bole branch") {
		t.Errorf("the members hear of it: %v", got)
	}
	l.put(path, with(meeting, object{"version": 1, "held_on": "2026-12-24"}), "")
	l.put(path, with(meeting, object{"version": 2, "held_on": "2026-12-24", "state": "held"}), "field_missing")
	l.put(path, with(meeting, object{"version": 2, "held_on": "2026-12-24", "state": "held", "note": "One loan, two times no"}), "")
	l.put(path, with(meeting, object{"version": 3, "held_on": "2026-12-29"}), "meeting_over")
	if m := beza.items("/committee/meetings")[0].(object); words(m["state"], m["held_on"], m["note"], m["version"]) != "held 2026-12-24 One loan, two times no 3" {
		t.Errorf("the meeting: %v", m)
	}
	l.expect("each vote with its reason", words(history[1].(object)["what"], history[1].(object)["reason"], history[2].(object)["what"], history[2].(object)["reason"]), "against The shop is new against No records")
}

func (s tester) joinsNot(goes, stays string) {
	s.t.Helper()
	s.does("/clients/"+goes+"/merge", object{"version": s.version(goes), "into": stays, "reason": "Registered twice"}, "both_in_one_loan")
}

// Above a limit there is no loan, and the limits are those of the books
// (A15.6).
func TestLendingLimits(t *testing.T) {
	t.Parallel()
	l := lends(t)
	people := l.people(l.bole, "Almaz", "Tigist", "Hana", "Sara")
	almaz, tigist, hana, sara := people[0].(string), people[1].(string), people[2].(string), people[3].(string)
	ask := func(client, amount string, more object, expected string) string {
		t.Helper()
		id := l.asks(l.form(client, amount, with(object{"members": []object{{"client_id": client, "amount": amount, "income": "900000"}}}, more)))
		l.approves(id, expected)
		return id
	}
	ask(almaz, "100000.01", nil, "above_one_client") // 5% of two million
	ask(almaz, "100000", nil, "")
	ask(almaz, "5000", nil, "above_one_client")

	// Connected clients count as one borrower, also through somebody else.
	connect := func(client string, more object, expected string) string {
		t.Helper()
		id := newID()
		l.officer.put("/clients/"+client+"/connections/"+id, with(object{"version": 0, "why": "family", "ended": false}, more), expected)
		return id
	}
	connect(almaz, object{"with_id": almaz}, "same_client")
	connect(almaz, nil, "field_missing")
	connect(almaz, object{"with_id": tigist, "why": "director"}, "field_wrong")
	connect(almaz, object{"with_id": tigist, "note": "Husband and wife"}, "")
	connect(tigist, object{"with_id": almaz}, "connected_already")
	way := connect(hana, object{"with_id": tigist, "why": "same_money"}, "")
	if c := l.officer.read("/clients/" + almaz + "/connections"); texts(c["items"], "why") != "family" || len(c["together"].([]any)) != 2 || c["works_here"] != false {
		t.Errorf("who counts with Almaz: %v", c)
	}
	ask(tigist, "60000", nil, "")
	ask(hana, "40000.01", nil, "above_connected") // 10% of two million
	l.officer.put("/clients/"+tigist+"/connections/"+way, object{"version": 1, "why": "same_money", "ended": true}, "")
	ask(hana, "40000.01", nil, "")

	// Staff and directors.
	connect(sara, object{"why": "director"}, "")
	ask(sara, "60000.01", nil, "above_staff") // 3% of two million
	ask(sara, "60000", nil, "")

	limits := l.read("/loan-limits")
	if words(limits["currency"], limits["capital"], limits["loans"]) != "ETB 2000000.00 260000.01" || texts(limits["items"], "money") != "100000.00, 200000.00, 60000.00, 104000.00" ||
		texts(limits["items"], "used") != "100000.00, 160000.00, 60000.00, 260000.01" || !strings.HasPrefix(texts(limits["items"], "by"), "Almaz Of Almaz, ") {
		t.Errorf("the limits: %v", limits)
	}

	// The rules are settings.
	rules := l.read("/loan-rules")
	if words(rules["version"], rules["debt_most"]) != "0 40" {
		t.Errorf("the first rules: %v", rules)
	}
	l.put("/loan-rules", with(rules, object{"connected": "4"}), "order_wrong")
	l.put("/loan-rules", with(rules, object{"staff": "0"}), "percent_wrong")
	l.put("/loan-rules", with(rules, object{"debt_above": "refuse", "sector_from": "0", "one_client": "50", "connected": "50"}), "")
	l.put("/loan-rules", rules, "changed_meanwhile")
	ask(almaz, "5000", object{"members": []object{{"client_id": almaz, "amount": "5000", "income": "1000"}}, "sector": "Trade"}, "debt_too_high")
	ask(almaz, "5000", object{"members": []object{{"client_id": almaz, "amount": "5000"}}, "sector": "Trade"}, "income_missing")
	ask(almaz, "5000", nil, "sector_missing")
	ask(almaz, "5000", object{"sector": "Trade"}, "")
	ask(almaz, "300000", object{"sector": "Trade"}, "above_sector")

	// The connections go along when two records are joined.
	l.joins(hana, almaz)
	l.joins(almaz, tigist)
	if c := l.officer.read("/clients/" + tigist + "/connections"); len(c["items"].([]any)) != 0 {
		t.Errorf("after two records were joined: %v", c)
	}
	if got := l.officer.items("/loan-applications?client=" + tigist + "&stage=offer"); len(got) != 4 {
		t.Errorf("the applications after two records were joined: %v", got)
	}
}
