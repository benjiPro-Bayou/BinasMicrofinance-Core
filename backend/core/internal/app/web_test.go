package app

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/platform/inside"
)

// web is a browser of a client: no key, only what the client types.
func (x *calling) web() *handset { return &handset{x: x} }

func (w *handset) opens(password string) (inside.PhoneTry, string) {
	w.x.t.Helper()
	return asks[inside.PhoneTry](w.x, "/web/sign-in", inside.WebSignIn{Browser: "Firefox on Windows", Username: "Marta.1", Password: password})
}

func (w *handset) comesIn(password, code string) string {
	w.x.t.Helper()
	try, no := w.opens(password)
	if no != "" {
		return no
	}
	if code == "" {
		code = try.TestCode
	}
	out, no := asks[inside.PhoneUser](w.x, "/web/in", inside.PhoneStep{Token: try.Token, Code: code})
	w.token = out.Token
	return no
}

// code is a new one by SMS.
func (w *handset) code() string {
	w.x.t.Helper()
	c, no := asks[inside.WebCode](w.x, "/web/code", inside.PhoneToken{Token: w.token})
	if no != "" {
		w.x.t.Fatalf("no code: %s", no)
	}
	return c.TestCode
}

func (w *handset) app(path, code, fresh string) ([]string, string) {
	w.x.t.Helper()
	out, no := asks[inside.WebRecovery](w.x, "/web/"+path, inside.WebAppStep{Token: w.token, Code: code, Fresh: fresh})
	return out.Codes, no
}

// onWeb opens online banking for a client with the app, who says yes there.
func (h *handset) onWeb() *handset {
	h.x.t.Helper()
	x, w := h.x, h.x.web()
	try, no := w.opens(martasPassword)
	x.expect("for the first time", words(no, try.Kind, try.Step), "web code")
	_, no = asks[inside.PhoneUser](x, "/web/in", inside.PhoneStep{Token: try.Token, Code: try.TestCode})
	if no == "" {
		x.t.Error("password and SMS alone opened a new browser")
	}
	next, no := x.step("code", inside.PhoneStep{Token: try.Token, Code: try.TestCode})
	x.expect("no PIN is asked for", words(no, next.Step), "proof")
	if next, no = x.step("proof", inside.PhoneStep{Token: try.Token, Proof: "old_phone"}); no != "" {
		x.t.Fatalf("asking the phone: %s", no)
	}
	q, no := asks[inside.PhoneQuestions](x, "/questions", inside.PhoneLook{Number: h.number, Proof: h.proof(inside.SignsLook, h.number)})
	if no != "" || len(q.Items) != 1 || q.Items[0].Shown != next.Shown || !q.Items[0].Web {
		x.t.Fatalf("the phone is asked: %v %s", q, no)
	}
	id := q.Items[0].ID
	if _, no = asks[inside.PhoneDone](x, "/questions/answer", inside.PhoneAnswer{Number: h.number, Question: id, Yes: true, Proof: h.proof(inside.SignsAnswer, h.number, id.String(), "yes")}); no != "" {
		x.t.Fatalf("the yes: %s", no)
	}
	x.expect("signing in", w.comesIn(martasPassword, ""), "")
	return w
}

// Online banking opens with a password and a code, beside the app and never in
// its place (A9.1).
func TestOnlineBanking(t *testing.T) {
	t.Parallel()
	x := withPhones(t)
	h := x.uses()
	w := h.onWeb()
	who, no := w.who()
	x.expect("who is in", words(no, who.Name, who.Web, who.LowerMost != ""), "Marta Of Marta true true")
	_, no = h.who()
	x.expect("the app goes on", no, "")
	mine, _ := asks[inside.PhoneList](x, "/mine", inside.PhoneToken{Token: h.token})
	x.expect("the phone shows the browser", words(len(mine.Items), mine.Items[0].Web || mine.Items[1].Web), "2 true")

	x.expect("a wrong password", x.web().comesIn("wrong-password", ""), "sign_in_wrong")
	x.expect("a wrong code", x.web().comesIn(martasPassword, "000000"), "code_wrong")

	// An authenticator app in place of the SMS.
	start, no := asks[inside.WebApp](x, "/web/app/start", inside.PhoneToken{Token: w.token})
	if no != "" || start.Key == "" {
		t.Fatalf("a new app: %v %s", start, no)
	}
	_, no = w.app("app/link", "000000", appCode(t, start.Key, 0))
	x.expect("without the proof from before", no, "code_wrong")
	_, no = w.app("app/link", w.code(), "000000")
	x.expect("with a wrong code of the app", no, "app_code_wrong")
	other := x.web()
	x.expect("another browser", other.comesIn(martasPassword, ""), "")
	codes, no := w.app("app/link", w.code(), appCode(t, start.Key, -1))
	x.expect("it is linked", words(no, len(codes)), "10")
	_, no = other.who()
	x.expect("the others are out", no, "signed_out")
	_, no = w.who()
	x.expect("this one stays", no, "")
	try, _ := other.opens(martasPassword)
	x.expect("no SMS any more", words(try.By, try.TestCode == ""), "app true")
	x.expect("with the app", other.comesIn(martasPassword, appCode(t, start.Key, 0)), "")
	x.expect("with a recovery code", other.comesIn(martasPassword, codes[0]), "")
	x.expect("the same once more", other.comesIn(martasPassword, codes[0]), "code_wrong")

	// A lost password needs the app or a recovery code, and the SMS.
	_, no = asks[inside.PhoneTry](x, "/web/forgot", inside.WebForgot{Username: "marta.1", Code: "000000"})
	x.expect("forgotten, with nothing", words(no != ""), "true")
	try, no = asks[inside.PhoneTry](x, "/web/forgot", inside.WebForgot{Username: "marta.1", Code: codes[1]})
	x.expect("forgotten", words(no, try.Step), "code")
	_, no = x.step("code", inside.PhoneStep{Token: try.Token, Code: try.TestCode})
	x.expect("the SMS", no, "")
	last, no := x.step("password", inside.PhoneStep{Token: try.Token, Password: "brown-Coffee-52"})
	x.expect("a new password", words(no, last.Step), "done")
	_, no = w.who()
	x.expect("every browser is out", no, "signed_out")
	x.expect("the old password", w.comesIn(martasPassword, codes[2]), "sign_in_wrong")
	x.expect("the new one", w.comesIn("brown-Coffee-52", codes[2]), "")

	// The phone can take online banking away.
	id := uuid.Nil
	for _, p := range mine.Items {
		if p.Web {
			id = p.Registration
		}
	}
	_, no = asks[inside.PhoneDone](x, "/mine/stop", inside.PhoneStop{Token: h.token, Registration: id, Reason: "lost", PIN: martasPIN})
	x.expect("taken away", no, "")
	_, no = w.who()
	x.expect("it is out at once", no, "signed_out")
	_, no = h.who()
	x.expect("the phone stays", no, "")
}

// Somebody without a phone registers alone, and staff look at the ID.
func TestOnlineBankingWithoutThePhone(t *testing.T) {
	t.Parallel()
	x := withPhones(t)
	try, no := asks[inside.PhoneTry](x, "/web/join", inside.WebJoin{Browser: "Chrome on Mac", Account: x.numberOf(x.savings), FirstName: "marta", LastName: "Of Marta", Mobile: "09" + name4("Marta"), Username: "Marta.1", Password: martasPassword})
	x.expect("registering", words(no, try.Kind), "web_join")
	next, no := x.step("code", inside.PhoneStep{Token: try.Token, Code: try.TestCode})
	x.expect("no PIN", words(no, next.Step), "proof")
	if _, no = x.step("proof", inside.PhoneStep{Token: try.Token, Proof: "papers", Papers: papers()}); no != "" {
		t.Fatal(no)
	}
	w := x.web()
	x.expect("before staff looked", words(w.comesIn(martasPassword, "") != ""), "true")
	r := x.latest(x.marta, "waiting")
	x.expect("what staff see", words(r["kind"]), "web")
	x.officer.does("/phone-registrations/"+r["id"].(string)+"/decision", object{"version": r["version"], "decision": "allow", "note": "The face fits"}, "")
	x.expect("after it", w.comesIn(martasPassword, ""), "")

	// The app comes later, with its own PIN.
	h := x.phone("Galaxy A15")
	try, no = h.comes("marta.1", martasPassword)
	x.expect("the app", words(no, try.Kind), "new_phone")
	x.untilProof(try, martasPIN)
	_, no = w.who()
	x.expect("the browser goes on", no, "")
}

// Money in online banking: no code between own accounts, a new one for every
// other payment, and little for somebody new (A9.2, A9.3, A9.6, A9.7).
func TestPayingInOnlineBanking(t *testing.T) {
	t.Parallel()
	x, h := withPaying(t)
	rule := x.read("/client-phones/rule")
	x.put("/client-phones/rule", with(rule, object{"lower_days": 0}), "")
	web := x.read("/online-banking/rule")
	x.expect("before anybody changed it", words(web["new_days"], web["new_most"], web["currency"]), "3 5000.00 ETB")
	x.put("/online-banking/rule", object{"version": 0, "new_days": 2, "new_most": "1000.555"}, "too_many_decimals")
	x.put("/online-banking/rule", object{"version": 0, "new_days": 2, "new_most": "1000"}, "")
	w := h.onWeb()
	yes := func(q clientapi.PayQuestion, code, expected string) clientapi.Receipt {
		t.Helper()
		in := object{"id": q.Id, "total": *q.Total}
		if code != "" {
			in["pin"] = code
		}
		r, no := sees[clientapi.Receipt](w, "/pay/make", in)
		if no != expected {
			t.Errorf("paying %s: %q, expected %q", q.Name, no, expected)
		}
		return r
	}

	second := x.opens(x.marta, x.product, nil, "")
	x.deposits(second, "60", nil, "")
	q := w.ask(object{"kind": "own", "to_account_id": second, "amount": "20000"}, "")
	r := yes(q, "", "")
	x.expect("to an own account without a code", words(r.State, x.lies(second)), "paid 20060.00")

	found, _ := sees[clientapi.Receiver](w, "/pay/find", object{"value": h.x.numberOf(x.other), "currency": "ETB"})
	q = w.ask(object{"kind": "person", "found_id": found.Id, "amount": "1000.01"}, "")
	x.expect("too much for somebody new", words(q.Problem != nil && *q.Problem == clientapi.NewReceiver, opt(q.NewMost), q.Total == nil), "true 1000.00 true")
	q = w.ask(object{"kind": "person", "found_id": found.Id, "amount": "700"}, "")
	yes(q, "", "code_wrong")
	yes(q, "000000", "code_wrong")
	code := w.code()
	yes(q, code, "")
	x.expect("it arrived", x.lies(x.other), "100700.00")
	next := w.ask(object{"kind": "person", "found_id": found.Id, "amount": "300"}, "")
	yes(next, code, "code_wrong") // each code is good for one payment
	next = w.ask(object{"kind": "person", "found_id": found.Id, "amount": "300.01"}, "")
	x.expect("together", opt(next.NewMost), "300.00")
	h.ask(object{"kind": "person", "found_id": found.Id, "amount": "300.01"}, "")
	inApp := h.ask(object{"kind": "person", "found_id": found.Id, "amount": "300.01"}, "")
	x.expect("the app is not held up", words(inApp.Problem == nil && inApp.Total != nil), "true")

	// Payments that repeat themselves.
	again := object{"id": newID(), "name": "Rent", "account_id": x.savings, "found_id": found.Id, "amount": "400", "every": 1, "unit": "months", "first_on": "2026-12-25"}
	h.says("/repeats/new", with(again, object{"pin": martasPIN}), "only_online_banking")
	w.says("/repeats/new", again, "code_wrong")
	w.says("/repeats/new", with(again, object{"pin": w.code()}), "new_receiver")
	again["amount"] = "200"
	w.says("/repeats/new", with(again, object{"pin": w.code()}), "")
	w.says("/repeats/new", object{"id": newID(), "name": "Save", "account_id": x.savings, "to_account_id": second, "amount": "50", "every": 1, "unit": "weeks", "first_on": "2026-12-25"}, "")
	x.sql(`UPDATE cash.turn SET state = 'closed', closed_at = now(), closed_by = user_id WHERE state = 'open'`)
	x.nights("2026-12-26")
	list, no := sees[clientapi.Repeats](w, "/repeats", object{})
	if no != "" || len(list.Items) != 2 {
		t.Fatalf("the repeating payments: %v %s", list, no)
	}
	rent := list.Items[1]
	x.expect("the rent", words(rent.Name, rent.To, rent.Amount, rent.State, *rent.Last, rent.NextOn), "Rent …"+x.end(h, x.other)+" 200.00 active paid 2027-01-25")
	x.expect("both are paid", words(x.lies(x.other), x.lies(second)), "100900.00 20110.00")
	w.says("/repeats/stop", object{"id": rent.Id}, "")
	w.says("/repeats/stop", object{"id": rent.Id}, "")
	w.says("/repeats/stop", object{"id": newID()}, "not_found")

	// After two days the receiver is known.
	q = w.ask(object{"kind": "person", "found_id": found.Id, "amount": "5000"}, "")
	yes(q, w.code(), "")

	// The statement of a month comes by itself, and the year for the taxes.
	w.says("/statements/monthly", object{"account_id": x.other, "on": true}, "not_found")
	w.says("/statements/monthly", object{"account_id": x.savings, "on": true}, "")
	x.nights("2027-01-03")
	ready, no := sees[clientapi.Statements](w, "/statements", object{})
	x.expect("the month of December", words(no, len(ready.Monthly), len(ready.Items), ready.Items[0].Until, ready.Items[0].AccountId.String() == x.savings), "1 1 2026-12-31 true")
	if n := x.copy.db.Count(t, `SELECT count(*) FROM accounts.tell WHERE kind = 'accounts.statement_ready'`) + h.x.texts("accounts.statement_ready"); n != 1 {
		t.Errorf("the client heard of it %d times", n)
	}
	w.says("/statements/monthly", object{"account_id": x.savings, "on": false}, "")
	tax, no := sees[clientapi.Year](w, "/year", object{"year": 2026})
	x.expect("the year", words(no, tax.Over, tax.Until, len(tax.Items), tax.Items[0].Balance, *tax.Items[0].Interest), "true 2026-12-31 2 "+x.before(w, x.savings)+" 0.00")
	tax, _ = sees[clientapi.Year](w, "/year", object{"year": 2027})
	x.expect("the year that runs", words(tax.Over, tax.Until), "false 2027-01-03")
	_, no = sees[clientapi.Year](w, "/year", object{"year": 2028})
	x.expect("next year", no, "day_to_come")

	// The same statement online, in the app and at the branch.
	days := object{"account": x.savings, "from": "2026-12-24", "until": "2027-01-03"}
	online, no := sees[clientapi.Statement](w, "/statement", days)
	onThePhone, _ := sees[clientapi.Statement](h, "/statement", days)
	here, _ := json.Marshal(online)
	there, _ := json.Marshal(onThePhone)
	x.expect("the statement", words(no, online.End, string(here) == string(there)), x.lies(x.savings)+" true")
}

func (x *billing) end(h *handset, account string) string {
	n := h.x.numberOf(account)
	return n[len(n)-4:]
}

// before is the balance at the end of December.
func (x *billing) before(w *handset, account string) string {
	s, no := sees[clientapi.Statement](w, "/statement", object{"account": account, "from": "2026-12-24", "until": "2026-12-31"})
	if no != "" {
		x.t.Error(no)
	}
	return s.End
}

// Questions that clients answer alone, once (A9.5).
func TestSurveyInOnlineBanking(t *testing.T) {
	t.Parallel()
	x := withPhones(t)
	w := x.uses().onWeb()
	card := object{"key": "service", "online": true, "questions": []any{object{"question": "How was your last visit?", "answers": []any{object{"answer": "Good", "score": 10}, object{"answer": "Bad", "score": 0}}}}}
	survey := x.add("/forms/survey", "Our service", card, nil)
	x.add("/forms/survey", "Only at home", with(card, object{"key": "home", "online": false}), nil)
	list, no := sees[clientapi.Surveys](w, "/surveys", object{})
	if no != "" || len(list.Items) != 1 || words(list.Items[0].Name, list.Items[0].Questions[0].Answers) != "Our service [Good Bad]" {
		t.Fatalf("the questions: %v %s", list, no)
	}
	reply := object{"survey": survey, "input": object{"id": newID(), "version": 1, "answers": []any{0}}}
	w.says("/surveys/answer", reply, "")
	w.says("/surveys/answer", with(reply, object{"input": object{"id": newID(), "version": 1, "answers": []any{1}}}), "survey_done")
	list, _ = sees[clientapi.Surveys](w, "/surveys", object{})
	x.expect("nothing is left", words(len(list.Items)), "0")
	taken := x.officer.items("/clients/" + x.marta + "/surveys")
	x.expect("what staff see", words(len(taken), taken[0].(object)["by"]), "1 The client, online")
}
