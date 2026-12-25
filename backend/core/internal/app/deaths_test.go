package app

import (
	"strings"
	"testing"
)

type dead struct {
	lent
	id, at string
}

func (d dead) acts(path string, body object, expected string) {
	d.t.Helper()
	if strings.HasSuffix(path, "/claim") {
		body = with(object{"files": []any{}}, body)
	}
	d.does(d.at+path, with(object{"version": d.read(d.at)["version"]}, body), expected)
}

// A client dies with a loan and four accounts (A16.6). Nothing is added since
// that day, the insurer pays most of the loan, and the family gets the rest.
func TestDeathOfAClient(t *testing.T) {
	t.Parallel()
	l := pays(t)
	almaz, account := l.saver("Almaz")
	tigist, _ := l.saver("Tigist")
	yonas, heir := l.saver("Yonas")
	costly := l.opens(almaz, l.savingsProduct("Costly savings", object{"rate": "0", "charges": []string{l.charge("Monthly fee", "monthly", "10", nil)}}), nil, "")
	l.deposits(costly, "500", nil, "")
	joint := l.opens(almaz, l.savingsProduct("Together savings", object{"rate": "0", "account_type": l.accountType("Joint", object{"owners_least": 2, "owners_most": 3, "signing": "two"})}), object{"people": []any{object{"client_id": tigist, "role": "owner"}}}, "")
	l.deposits(joint, "5000", nil, "")
	fixed := l.opens(almaz, l.deposit("fixed_deposit", "Fixed", object{"renewal": "renew_all", "early_penalty": true, "early_penalty_rate": "8", "early_penalty_on": "whole", "charges": []string{l.charge("Closing fee", "closing", "3", nil)}}), object{"deposit": object{"amount": "10000", "term": 28}}, "")
	l.deposits(fixed, "10000", nil, "")
	loan := l.lendsTo(almaz, account, "40000", nil)
	l.nights("2026-02-10")
	l.expect("before", l.stands(loan)+" "+words(len(l.items("/late-loans?list=late")), l.money(costly)), "active 40000.00 3667.20 12 2026-02-28 3667.20 221.60 1 490.00 490.00")

	paper := l.upload("death.pdf", "%PDF-1.7 certificate", "")
	d := dead{l, newID(), ""}
	d.at = "/deaths/" + d.id
	in := object{"client_id": almaz, "died_on": "2026-01-15", "told_by": "Yonas, her son", "family": "Yonas", "relation": "Son", "files": []any{paper}, "payer": "insurer"}
	for _, wrong := range []struct {
		more object
		code string
	}{{object{"died_on": "2026-02-11"}, "date_wrong"}, {object{"died_on": "1900-01-01"}, "date_wrong"}, {object{"family": ""}, "field_missing"}, {object{"client_id": newID()}, "client_unknown"}} {
		l.does(d.at+"/record", with(in, wrong.more), wrong.code)
	}
	l.does(d.at+"/record", in, "")
	l.does("/deaths/"+newID()+"/record", with(in, object{"files": []any{l.upload("second.pdf", "%PDF-1.7 second", "")}}), "death_there")
	x := l.read(d.at)
	if code, got := l.file("GET", d.at+"/files/"+paper, ""); code != 200 || got != "%PDF-1.7 certificate" {
		t.Errorf("the paper: %d %s", code, got)
	}
	first := x["loans"].([]any)[0].(object)
	// 40,000 and the interest of 17 days.
	l.expect("the loan", words(first["stopped_on"], first["owed"], first["payer"], first["claim"].(object)["state"], first["loan"].(object)["late_days"]), "2026-01-15 40329.03 insurer asked 0")
	l.expect("what is left", words(len(x["accounts"].([]any)), x["went"], len(x["holds"].([]any))), "4 false 5")
	l.expect("the client", words(l.read("/clients/" + almaz)["client"].(object)["status"], l.read("/clients/" + almaz)["died_on"]), "deceased 2026-01-15")
	l.expect("the fee came back", l.money(costly), "500.00 0.00")
	l.withdraws(account, "10", nil, "account_blocked")
	l.does("/loans/"+loan+"/charges", object{"version": l.read("/loans/" + loan)["version"], "what": "fee", "amount": "10", "reason": "Cost of the court"}, "death_stopped")
	l.deposits(account, "10", nil, "")
	l.does("/clients/"+almaz+"/status", object{"version": l.read("/clients/" + almaz)["version"], "status": "active", "reason": "Again"}, "status_wrong")
	l.loansFit()

	l.nights("2026-03-05")
	if list := l.items("/late-loans?list=late"); len(list) != 0 {
		t.Errorf("a letter for the dead: %v", list)
	}
	l.expect("three weeks later", words(l.read(d.at)["loans"].([]any)[0].(object)["owed"], l.money(costly), l.term(fixed)["status"]), "40329.03 500.00 0.00 ended")

	about, family := "/loans/"+loan, func(id string) string { return "/accounts/" + id + "/family" }
	d.acts(family(costly), object{"to_id": heir, "files": []any{paper}}, "death_loan_first")
	d.acts(about+"/claim", object{"paid": "40329.04"}, "too_much")
	d.acts(about+"/claim", object{"paid": "30000"}, "")
	l.takesBack(loan, l.last(loan)["id"], "insurer_paid")
	d.acts(about+"/claim", object{"paid": "40000", "note": "The rest of the claim"}, "")
	l.expect("the insurer", split(l.last(loan)), "payment 40000.00 39670.97 329.03 0.00 0.00 0.00 329.03")
	l.loansFit()
	d.acts("/withdrawal", object{"reason": "She lives"}, "death_went_on")
	d.acts(about+"/payer", object{"payer": "savings"}, "")
	d.acts(about+"/savings", object{"account_id": joint, "amount": "329.03"}, "savings_wrong")
	d.acts(about+"/savings", object{"account_id": account, "amount": "329.04"}, "too_much")
	d.acts(about+"/savings", object{"account_id": account, "amount": "329.03"}, "")
	l.expect("the loan is paid", words(l.read("/loans/" + loan)["loan"].(object)["status"], l.money(account)), "closed 39780.97 0.00")

	d.acts("/end", nil, "client_holds")
	d.acts(family(joint), object{"to_id": heir, "files": []any{paper}}, "other_owner")
	d.acts("/accounts/"+joint+"/owner", object{"client_id": yonas, "files": []any{paper}}, "owner_wrong")
	d.acts("/accounts/"+joint+"/owner", object{"client_id": tigist, "files": []any{paper}}, "")
	l.withdraws(joint, "10", nil, "")
	if a := l.read("/accounts/" + joint); a["account"].(object)["client"].(object)["id"] != tigist || len(a["people"].([]any)) != 0 {
		t.Errorf("the account of two: %v", a)
	}
	d.acts(family(account), object{"to_id": costly, "files": []any{paper}}, "field_wrong")
	for _, id := range []string{account, fixed} {
		d.acts(family(id), object{"to_id": heir, "files": []any{paper}}, "")
	}
	// A new account begins with this money.
	began := l.opens(yonas, l.savingsProduct("First savings", object{"rate": "0"}), nil, "")
	d.acts(family(costly), object{"to_id": began, "files": []any{paper}}, "")
	l.expect("a new account", words(l.money(began), l.read("/accounts/" + began)["account"].(object)["status"]), "500.00 500.00 active")
	// 100, 39,780.97 and 10,000 with 76.71 and 77.30 of interest for
	// two rounds of 28 days: the second began before anybody told us.
	l.expect("the family", l.money(heir), "50034.98 50034.98")
	d.acts("/end", nil, "")
	c := l.read("/clients/" + almaz)
	l.expect("the end", words(c["client"].(object)["status"], c["reason"], l.read(d.at)["death"].(object)["state"], len(l.items("/deaths?state=finished&client="+almaz))), "closed Death finished 1")
	d.acts("/end", nil, "death_over")
	l.loansFit()
}

// A death that was a mistake leaves nothing behind.
func TestTheClientLives(t *testing.T) {
	t.Parallel()
	l := pays(t)
	almaz, account := l.saver("Almaz")
	tigist, hers := l.saver("Tigist")
	first, second := l.ready(almaz, "40000", nil), l.ready(tigist, "40000", nil)
	l.nights("2025-12-29")
	loan, other := l.paysOut(first, almaz, account, nil, ""), l.paysOut(second, tigist, hers, nil, "")
	l.nights("2026-02-10")
	paper := l.upload("death.pdf", "%PDF-1.7 certificate", "")
	d := dead{l, newID(), ""}
	d.at = "/deaths/" + d.id
	l.does(d.at+"/record", object{"client_id": almaz, "died_on": "2026-01-15", "told_by": "A neighbour", "family": "Nobody", "files": []any{paper}}, "")
	l.nights("2026-03-02")
	d.acts("/loans/"+loan+"/claim", object{"paid": "10"}, "claim_not_asked")
	d.acts("/withdrawal", object{"reason": "It was her sister"}, "")
	l.expect("as if nothing happened", l.stands(loan), l.stands(other))
	l.nights("2026-03-04")
	l.expect("two days later", l.stands(loan), l.stands(other))
	l.paid(loan, account, "2026-03-04", "4000", nil, "")
	l.withdraws(account, "10", nil, "")
	l.expect("the client", words(l.read("/clients/" + almaz)["client"].(object)["status"], l.read(d.at)["death"].(object)["state"]), "active withdrawn")
	l.does("/deaths/"+newID()+"/record", object{"client_id": almaz, "died_on": "2026-03-03", "told_by": "Her son", "family": "Her son", "files": []any{l.upload("death.pdf", "%PDF-1.7 again", "")}}, "")
	l.loansFit()

	// The family goes on with new terms, and only then interest is added.
	x := l.items("/deaths?client=" + almaz + "&state=open")[0].(object)
	d.at = "/deaths/" + x["id"].(string)
	d.acts("/loans/"+loan+"/payer", object{"payer": "family"}, "")
	owed := l.read(d.at)["loans"].([]any)[0].(object)["owed"]
	l.does("/loans/"+loan+"/terms", object{"version": l.read("/loans/" + loan)["version"], "count": 6, "first_on": "2026-04-04", "everything": false, "reason": "The son pays", "files": []any{}}, "")
	a := l.read("/loans/" + loan)
	l.expect("new terms", words(a["loan"].(object)["balance"], a["stopped_on"]), words(owed, nil))
	l.loansFit()
}
