package app

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/devices"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/money"
)

// calling are clients with phones, in front of the door that the program for
// clients uses.
type calling struct {
	tester
	door           *inside.Other
	bole           string
	marta, savings string
	product        string
	officer        tester
	manager        tester
}

func withPhones(t *testing.T) *calling {
	t.Helper()
	s, bole := withStaff(t, "2026-12-24")
	server := httptest.NewServer(s.app.Inside())
	t.Cleanup(server.Close)
	x := &calling{tester: s, bole: bole, door: inside.NewOther(server.URL, inside.CoreClient())}
	s.noLevelAmounts()
	x.officer, x.manager, _ = s.staffOf(bole, "bole")
	x.product = s.savingsProduct("Plain savings", object{"rate": "0"})
	x.marta = s.people(bole, "Marta")[0].(string)
	x.savings = s.opens(x.marta, x.product, nil, "")
	s.deposits(x.savings, "100000", nil, "")
	return x
}

func (x *calling) numberOf(account string) string {
	return x.read("/accounts/" + account)["account"].(object)["number"].(string)
}

// handset is a phone with its own key.
type handset struct {
	x      *calling
	key    *ecdsa.PrivateKey
	facts  inside.PhoneFacts
	number string
	token  string // of the session
}

func (x *calling) phone(model string) *handset {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		x.t.Fatal(err)
	}
	return &handset{x: x, key: key, facts: inside.PhoneFacts{Model: model, System: "android", SystemVersion: "15", AppVersion: "1.0", Hint: model}}
}

func (h *handset) public() []byte {
	der, err := x509.MarshalPKIXPublicKey(&h.key.PublicKey)
	if err != nil {
		h.x.t.Fatal(err)
	}
	return der
}

func asks[Out any](x *calling, path string, in any) (Out, string) {
	x.t.Helper()
	out, err := inside.Ask[Out](ctx, x.door, x.in(), "POST", "/phones"+path, in)
	return out, code(err)
}

func (h *handset) proof(what string, about ...string) inside.PhoneProof {
	h.x.t.Helper()
	c, no := asks[inside.PhoneChallenge](h.x, "/challenge", struct{}{})
	if no != "" {
		h.x.t.Fatalf("no challenge: %s", no)
	}
	sum := sha256.Sum256(inside.PhoneText(h.x.in().Code, what, c.Nonce, about...))
	sign, err := ecdsa.SignASN1(rand.Reader, h.key, sum[:])
	if err != nil {
		h.x.t.Fatal(err)
	}
	return inside.PhoneProof{Nonce: c.Nonce, Signature: sign}
}

const martasPassword, martasPIN = "green-Coffee-41", "738204"

func (h *handset) joins(change func(*inside.PhoneJoin)) (inside.PhoneTry, string) {
	h.x.t.Helper()
	in := inside.PhoneJoin{Key: h.public(), Phone: h.facts, Account: h.x.numberOf(h.x.savings), FirstName: "marta", LastName: "Of Marta", Mobile: "09" + name4("Marta"), Username: "Marta.1", Password: martasPassword}
	if change != nil {
		change(&in)
	}
	in.Proof = h.proof(inside.SignsJoin, in.Account, in.Username)
	out, no := asks[inside.PhoneTry](h.x, "/join", in)
	if no == "" {
		h.number = out.Number
	}
	return out, no
}

func (h *handset) comes(name, password string) (inside.PhoneTry, string) {
	h.x.t.Helper()
	out, no := asks[inside.PhoneTry](h.x, "/new", inside.PhoneNew{Key: h.public(), Phone: h.facts, Proof: h.proof(inside.SignsNewPhone, name), Username: name, Password: password})
	if no == "" {
		h.number = out.Number
	}
	return out, no
}

func (x *calling) step(path string, in inside.PhoneStep) (inside.PhoneTry, string) {
	x.t.Helper()
	return asks[inside.PhoneTry](x, "/tries/"+path, in)
}

func papers() []inside.PhonePaper {
	return []inside.PhonePaper{{Name: "front.png", Content: []byte(picture())}, {Name: "back.png", Content: []byte(picture())}, {Name: "face.png", Content: []byte(picture())}}
}

// until goes through code and PIN.
func (x *calling) untilProof(try inside.PhoneTry, pin string) inside.PhoneTry {
	x.t.Helper()
	if next, no := x.step("code", inside.PhoneStep{Token: try.Token, Code: try.TestCode}); no != "" || next.Step != "pin" {
		x.t.Fatalf("the code: %v %s", next, no)
	}
	next, no := x.step("pin", inside.PhoneStep{Token: try.Token, PIN: pin})
	if no != "" || next.Step != "proof" {
		x.t.Fatalf("the PIN: %v %s", next, no)
	}
	return next
}

func (h *handset) signsIn(client, pin string) string {
	h.x.t.Helper()
	out, no := asks[inside.PhoneUser](h.x, "/sign-in", inside.PhoneSignIn{Number: h.number, Client: uuid.MustParse(client), Phone: h.facts, Proof: h.proof(inside.SignsIn, h.number, client), PIN: pin})
	h.token = out.Token
	return no
}

func (h *handset) who() (inside.PhoneUser, string) {
	h.x.t.Helper()
	return asks[inside.PhoneUser](h.x, "/session", inside.PhoneToken{Token: h.token})
}

// latest is the newest registration of a client.
func (x *calling) latest(client, state string) object {
	x.t.Helper()
	for _, r := range x.read("/clients/" + client + "/phones")["items"].([]any) {
		if r.(object)["state"] == state {
			return r.(object)
		}
	}
	x.t.Fatalf("no phone is %s", state)
	return nil
}

// uses brings a client all the way into the app.
func (x *calling) uses() *handset {
	x.t.Helper()
	h := x.phone("Galaxy A15")
	try, no := h.joins(nil)
	if no != "" {
		x.t.Fatalf("joining: %s", no)
	}
	x.untilProof(try, martasPIN)
	if next, no := x.step("proof", inside.PhoneStep{Token: try.Token, Proof: "papers", Papers: papers()}); no != "" || next.Step != "waiting" {
		x.t.Fatalf("the pictures: %v %s", next, no)
	}
	r := x.latest(x.marta, "waiting")
	x.officer.does("/phone-registrations/"+r["id"].(string)+"/decision", object{"version": r["version"], "decision": "allow", "note": "The face fits"}, "")
	if no := h.signsIn(x.marta, martasPIN); no != "" {
		x.t.Fatalf("signing in: %s", no)
	}
	return h
}

// pays sends money from the app, as the payments of the app will.
func (x *calling) pays(amount string) string {
	x.t.Helper()
	birr, err := money.NewCurrency("ETB", 2, money.HalfUp)
	if err != nil {
		x.t.Fatal(err)
	}
	much, err := money.Parse(amount, birr)
	if err != nil {
		x.t.Fatal(err)
	}
	err = pgx.BeginFunc(ctx, x.in().Pool, func(tx pgx.Tx) error {
		date, err := organisation.HoldBusinessDate(ctx, tx)
		if err != nil {
			return err
		}
		c, err := change.Direct(ctx, tx, "accounts.transfer.make", change.Actor{Kind: change.Client, ID: uuid.MustParse(x.marta)}, date, change.ServerWork)
		if err != nil {
			return err
		}
		_, err = x.app.accounts.Book(ctx, tx, c, accounts.Other{Account: uuid.MustParse(x.savings), Kind: coreapi.MoveWithdrawal, Amount: decimal.RequireFromString(amount).Neg(), Source: "test.app", SourceID: uuid.New(),
			Lines: []ledger.Line{{Office: uuid.MustParse(x.bole), Account: uuid.MustParse(x.account("10200")), Credit: much}}, What: "from the app", Channel: coreapi.ChannelApp, Office: uuid.MustParse(x.bole)})
		if err == nil {
			r := x.latest(x.marta, "active")
			sum, currency := decimal.RequireFromString(amount), "ETB"
			err = devices.Made(ctx, tx, c, uuid.MustParse(r["id"].(string)), "Transfer", &sum, &currency)
		}
		return err
	})
	if err != nil {
		return strings.SplitN(err.Error(), ":", 2)[0]
	}
	return ""
}

func (x *calling) alerted() string {
	x.t.Helper()
	return x.sees("/client-phones/alerts", "kind") + " " + x.sees("/client-phones/alerts", "happened")
}

func (x *calling) texts(kind string) int {
	return x.copy.db.Count(x.t, `SELECT count(*) FROM messages.outgoing WHERE kind = '`+kind+`'`)
}

// A client joins with a phone, a code and the ID, and only on that phone
// (A8.1, A8.13, A10.5, A10.15, A23.1, A23.2, A23.9, A23.11, A23.13, A23.14).
func TestClientJoinsWithAPhone(t *testing.T) {
	t.Parallel()
	x := withPhones(t)
	h := x.phone("Galaxy A15")

	// Who does not fit hears only that, and not what is wrong.
	for what, change := range map[string]func(*inside.PhoneJoin){
		"another name":    func(j *inside.PhoneJoin) { j.LastName = "Bekele" },
		"another mobile":  func(j *inside.PhoneJoin) { j.Mobile = "0911223344" },
		"no such account": func(j *inside.PhoneJoin) { j.Account = "1234567890123" },
	} {
		if _, no := x.phone("Nokia").joins(change); no != "details_wrong" {
			t.Errorf("%s: %s", what, no)
		}
	}
	for want, change := range map[string]func(*inside.PhoneJoin){
		"username_form": func(j *inside.PhoneJoin) { j.Username = "ab" }, "password_short": func(j *inside.PhoneJoin) { j.Password = "short" }, "password_name": func(j *inside.PhoneJoin) { j.Password = "marta-12345" },
		"phone_facts": func(j *inside.PhoneJoin) { j.Phone.System = "other" }, "key_wrong": func(j *inside.PhoneJoin) { j.Key = []byte("no key") }, "proof_wrong": func(j *inside.PhoneJoin) { j.Key = x.phone("Other").public() },
	} {
		if _, no := h.joins(change); no != want {
			t.Errorf("wanted %s: %s", want, no)
		}
	}

	// Joint accounts and those of companies never open, also when the core is
	// asked directly.
	yonas := x.people(x.bole, "Yonas")[0].(string)
	together := x.savingsProduct("Together savings", object{"rate": "0", "account_type": x.accountType("Joint", object{"owners_most": 2})})
	joint := x.opens(x.marta, together, object{"people": []any{object{"client_id": yonas, "role": "owner"}}}, "")
	company := x.registers(object{"client": object{"version": 0, "office_id": x.bole, "mobile": "0911223366", "company": object{"name": "Ayele Trading", "legal_form": "Partnership", "business_line": "Trade"},
		"addresses": []any{object{"type": "business", "current": true, "city": "Addis Ababa"}}, "owners": []any{object{"id": newID(), "name": "Marta Ayele", "share": "100", "controls": true, "client_id": x.marta}}},
		"papers": attached(x.paper("identity", object{"type": "Tax number", "number": "T-1"}))})
	trade := x.opens(company, x.product, nil, "")
	for account, want := range map[string]string{joint: "account_joint", trade: "account_company"} {
		if _, no := h.joins(func(j *inside.PhoneJoin) { j.Account = x.numberOf(account) }); no != want {
			t.Errorf("wanted %s: %s", want, no)
		}
	}

	try, no := h.joins(nil)
	x.expect("joining", words(no, try.Step, try.Kind, len(try.TestCode)), "code join 6")
	if _, no := x.step("pin", inside.PhoneStep{Token: try.Token, PIN: martasPIN}); no != "step_wrong" {
		t.Errorf("without the code: %s", no)
	}
	if _, no := x.step("code", inside.PhoneStep{Token: try.Token, Code: "000000"}); no != "code_wrong" {
		t.Errorf("a wrong code: %s", no)
	}
	next, no := x.step("code", inside.PhoneStep{Token: try.Token, Code: try.TestCode})
	x.expect("the code", words(no, next.Step), "pin")
	for _, pin := range []string{"123456", "111111", "654321", "901234", "121212", "140590", "900514", "051490", "12345", "12345a"} {
		want := "pin_easy"
		if len(pin) != 6 || strings.Contains(pin, "a") {
			want = "pin_form"
		}
		if _, no := x.step("pin", inside.PhoneStep{Token: try.Token, PIN: pin}); no != want {
			t.Errorf("the PIN %s: %s", pin, no)
		}
	}
	next, no = x.step("pin", inside.PhoneStep{Token: try.Token, PIN: martasPIN})
	x.expect("the PIN", words(no, next.Step, next.Proofs), "proof [papers branch]")
	if no := h.signsIn(x.marta, martasPIN); no != "phone_waits" {
		t.Errorf("before the proof: %s", no)
	}
	if _, no := x.step("proof", inside.PhoneStep{Token: try.Token, Proof: "papers", Papers: papers()[:2]}); no != "papers_wrong" {
		t.Errorf("two pictures: %s", no)
	}
	next, no = x.step("proof", inside.PhoneStep{Token: try.Token, Proof: "papers", Papers: papers()})
	x.expect("the pictures", words(no, next.Step, next.Proof), "waiting papers")

	// Staff see the last four signs, the pictures, and decide together.
	r := x.latest(x.marta, "waiting")
	id, last4 := r["id"].(string), h.number[len(h.number)-4:]
	x.expect("what staff see", words(r["last4"], r["model"], r["kind"], r["proof"]), last4+" Galaxy A15 join papers")
	full := x.officer.read("/phone-registrations/" + id)
	if strings.Contains(string(jsonOf(t, full)), h.number) || len(full["files"].([]any)) != 3 {
		t.Errorf("the whole number is there, or not three pictures: %v", full)
	}
	file := full["files"].([]any)[0].(object)["id"].(string)
	if code, _ := x.officer.file("GET", "/phone-registrations/"+id+"/files/"+file, ""); code != 200 {
		t.Errorf("a picture: %d", code)
	}
	x.officer.ask("GET", "/client-phones/"+r["phone_id"].(string)+"/number", nil, "not_allowed")
	if got := x.read("/client-phones/" + r["phone_id"].(string) + "/number")["number"]; got != h.number {
		t.Errorf("the whole number: %v", got)
	}
	if n := x.copy.db.Count(t, `SELECT count(*) FROM platform.audit_line WHERE kind = 'look' AND action IN ('devices.phone.number', 'devices.registration.view')`); n != 2 {
		t.Errorf("%d looks in the trail", n)
	}
	officer := x.officer
	officer.second = nil
	request := officer.waits("POST", "/phone-registrations/"+id+"/decision", object{"version": r["version"], "decision": "allow", "note": "The face fits"})
	if no := h.signsIn(x.marta, martasPIN); no != "phone_waits" {
		t.Errorf("before the second person: %s", no)
	}
	x.manager.says(request, "approve", "", 200, "approved")
	if x.texts("devices.opened") != 1 {
		t.Error("the client did not hear that the phone is open")
	}
	look, no := x.step("look", inside.PhoneStep{Token: try.Token})
	x.expect("the app hears", words(no, look.Step), "done")

	// Only this phone opens it: a copied number on another phone does not.
	x.expect("signing in", h.signsIn(x.marta, martasPIN), "")
	thief := x.phone("Galaxy A15")
	thief.number = h.number
	x.expect("a copied number", thief.signsIn(x.marta, martasPIN), "proof_wrong")
	used := h.proof(inside.SignsIn, h.number, x.marta)
	for _, want := range []string{"", "proof_wrong"} {
		if _, no := asks[inside.PhoneUser](x, "/sign-in", inside.PhoneSignIn{Number: h.number, Client: uuid.MustParse(x.marta), Phone: h.facts, Proof: used, PIN: martasPIN}); no != want {
			t.Errorf("the same signature again: %s, expected %q", no, want)
		}
	}
	me, no := h.who()
	x.expect("who is in", words(no, me.Name, me.LowerMost), "Marta Of Marta")

	// The app shows what only this client owns, and not any more once there is
	// a second owner.
	sees := func() string {
		out, no := asks[clientapi.Accounts](x, "/accounts", inside.PhoneToken{Token: h.token})
		list := []string{no}
		for _, a := range out.Items {
			list = append(list, a.Number)
		}
		return strings.TrimSpace(strings.Join(list, " "))
	}
	x.expect("the accounts", sees(), x.numberOf(x.savings))
	later := x.opens(x.marta, together, nil, "")
	x.deposits(later, "100", nil, "")
	x.expect("one more", sees(), x.numberOf(x.savings)+" "+x.numberOf(later))
	a := x.read("/accounts/" + later)
	x.put("/accounts/"+later+"/people", object{"version": a["version"], "people": []any{object{"client_id": yonas, "role": "owner"}}, "signing": "any"}, "")
	x.expect("with a second owner", sees(), x.numberOf(x.savings))

	// What was done is beside the phone, and neither PIN nor password is
	// anywhere.
	uses := x.officer.read("/phone-registrations/" + id)["uses"].([]any)
	var done []string
	for _, u := range uses {
		done = append(done, words(u.(object)["what"], u.(object)["result"]))
	}
	x.expect("what was done", strings.Join(done, ", "), "sign_in done, sign_in done, new_phone done, join done")
	for _, table := range []string{"devices.access", "devices.attempt", "devices.use", "platform.audit_line", "platform.request", "messages.outgoing"} {
		if n := x.copy.db.Count(t, `SELECT count(*) FROM `+table+` x WHERE x::text LIKE '%`+martasPIN+`%' OR x::text LIKE '%`+martasPassword+`%'`); n != 0 {
			t.Errorf("%s holds a PIN or password", table)
		}
	}
}

// A new phone needs more than password, code and PIN. The phone in use can let
// it in or stop it, and less money leaves for some days
// (A8.8, A23.3, A23.4, A23.5, A23.6).
// The app shows the institution before anybody signs in, and messages come in
// the language of the app.
func TestLanguageOfTheApp(t *testing.T) {
	t.Parallel()
	x := withPhones(t)
	start, _ := asks[inside.PhoneStart](x, "/start", struct{}{})
	if start.Name == "" || start.Color == "" || start.OldestApp != "1" || start.Test != x.app.messages.ShowsCodes() || start.MainLanguage == "" || len(start.Languages) == 0 {
		t.Errorf("start: %+v", start)
	}
	h := x.uses()
	kept := func(what, want string) {
		t.Helper()
		if n := x.copy.db.Count(t, `SELECT count(*) FROM clients.client WHERE id = '`+x.marta+`' AND details->>'language' = '`+want+`'`); n != 1 {
			t.Errorf("%s: not in %s", what, want)
		}
	}
	for range 2 { // the second time there is nothing to change
		if out, no := asks[inside.PhoneDone](x, "/language", inside.PhoneSpeaks{Token: h.token, Language: "om"}); no != "" || !out.Done {
			t.Errorf("language: %v %s", out, no)
		}
	}
	kept("chosen", "om")
	_, no := asks[inside.PhoneDone](x, "/language", inside.PhoneSpeaks{Token: h.token, Language: "de"})
	x.expect("a language that nobody offers", no, "not_offered")
	_, no = asks[inside.PhoneDone](x, "/language", inside.PhoneSpeaks{Token: "x", Language: "fr"})
	x.expect("nobody", no, "signed_out")
	kept("still", "om")

	// Who is not in yet reads the code in the language of the phone.
	other := x.phone("Tecno")
	tries := func(language, want string) {
		t.Helper()
		if _, no := other.joins(func(in *inside.PhoneJoin) { in.Language = language }); no != "" {
			t.Fatal(no)
		}
		if n := x.copy.db.Count(t, `SELECT count(*) FROM devices.attempt WHERE id = (SELECT max(id::text)::uuid FROM devices.attempt) AND coalesce(language, '') = '`+want+`'`); n != 1 {
			t.Errorf("a try in %q does not speak %q", language, want)
		}
	}
	tries("am", "am")
	tries("de", "")
}

func TestNewPhoneOfAClient(t *testing.T) {
	t.Parallel()
	x := withPhones(t)
	old := x.uses()
	x.expect("before", x.pays("20000"), "")
	fresh := x.phone("Pixel 9")
	if _, no := fresh.comes("marta.1", "wrong-password"); no != "sign_in_wrong" {
		t.Errorf("a wrong password: %s", no)
	}
	if _, no := fresh.comes("nobody.here", martasPassword); no != "sign_in_wrong" {
		t.Errorf("a wrong name: %s", no)
	}
	try, no := fresh.comes("marta.1", martasPassword)
	x.expect("a new phone", words(no, try.Step, try.Kind), "code new_phone")
	next := x.untilProof(try, martasPIN)
	x.expect("what can be shown", words(next.Proofs), "[old_phone papers branch]")
	x.expect("only password, code and PIN", fresh.signsIn(x.marta, martasPIN), "phone_waits")
	if x.texts("devices.new_phone") != 1 {
		t.Error("the client did not hear of the new phone")
	}
	asked := func() []inside.PhoneQuestion {
		out, no := asks[inside.PhoneQuestions](x, "/questions", inside.PhoneLook{Number: old.number, Proof: old.proof(inside.SignsLook, old.number)})
		if no != "" {
			t.Errorf("the question: %s", no)
		}
		return out.Items
	}
	answers := func(from *handset, q uuid.UUID, yes bool) string {
		said := "no"
		if yes {
			said = "yes"
		}
		_, no := asks[inside.PhoneDone](x, "/questions/answer", inside.PhoneAnswer{Number: old.number, Question: q, Yes: yes, Proof: from.proof(inside.SignsAnswer, old.number, q.String(), said)})
		return no
	}

	// One tap stops it, whatever else it would have shown.
	q := asked()
	if len(q) != 1 || q[0].Model != "Pixel 9" || q[0].MayYes {
		t.Fatalf("the old phone is asked: %v", q)
	}
	x.expect("the new phone answers itself", answers(fresh, q[0].ID, true), "proof_wrong")
	x.expect("yes, before it was asked for", answers(old, q[0].ID, true), "question_over")
	x.expect("no", answers(old, q[0].ID, false), "")
	stopped, no := x.step("look", inside.PhoneStep{Token: try.Token})
	x.expect("the new phone hears", words(no, stopped.Step), "refused")
	x.expect("the old one goes on", words(old.signsIn(x.marta, martasPIN)), "")
	if got := x.sees("/client-phones/alerts", "kind"); got != "stopped_by_client" {
		t.Errorf("the alerts: %s", got)
	}

	// With the yes it is in, and the old one is out at once.
	try, _ = fresh.comes("marta.1", martasPassword)
	x.untilProof(try, martasPIN)
	next, no = x.step("proof", inside.PhoneStep{Token: try.Token, Proof: "old_phone"})
	q = asked()
	if no != "" || len(q) != 1 || next.Shown != q[0].Shown || next.Shown < 10 || !q[0].MayYes {
		t.Fatalf("both phones show the same number: %v %v %s", next, q, no)
	}
	x.expect("yes", answers(old, q[0].ID, true), "")
	_, no = old.who()
	x.expect("the old phone is out", no, "signed_out")
	x.expect("and stays out", old.signsIn(x.marta, martasPIN), "phone_replaced")
	x.expect("the new one is in", fresh.signsIn(x.marta, martasPIN), "")
	me, _ := fresh.who()
	x.expect("the lower limit", words(me.LowerMost, me.LowerCurrency, me.Currency, me.LowerUntil), "5000.00 ETB ETB 2026-12-26")

	// Several payments count together, until the last day is over.
	x.expect("the limit itself", x.pays("5000"), "phone_lower_limit") // 20,000 left before the change of phone
	x.nights("2026-12-25")
	x.expect("the next day", x.pays("3000"), "")
	x.expect("two together", x.pays("2000.01"), "phone_lower_limit")
	x.expect("up to the limit", x.pays("2000"), "")
	x.expect("nothing more", x.pays("0.01"), "phone_lower_limit")
	x.nights("2026-12-27")
	x.expect("after the last day", x.pays("20000"), "")
	r := x.latest(x.marta, "active")
	uses := x.read("/phone-registrations/" + r["id"].(string))["uses"].([]any)
	if u := uses[0].(object); words(u["what"], u["amount"], u["currency"]) != "payment 20000 ETB" {
		t.Errorf("the payment beside the phone: %v", u)
	}
}

// Wrong PINs lock, and a forgotten one is changed after two proofs (A8.13).
func TestPINOfAClient(t *testing.T) {
	t.Parallel()
	x := withPhones(t)
	h := x.uses()
	later := func() {
		x.copy.db.Exec(t, `UPDATE devices.access SET pin_until = clock_timestamp() - interval '1 second' WHERE pin_until IS NOT NULL`)
	}
	for lock := 1; lock <= 3; lock++ {
		for n := 1; n <= 4; n++ {
			x.expect("a wrong PIN", h.signsIn(x.marta, "500501"), "pin_wrong")
		}
		want := "pin_locked"
		if lock == 3 {
			want = "pin_must_change"
		}
		x.expect("the fifth", h.signsIn(x.marta, "500501"), want)
		x.expect("the right one while locked", h.signsIn(x.marta, martasPIN), want)
		later()
	}
	x.expect("after three locks", h.signsIn(x.marta, martasPIN), "pin_must_change")
	if got := x.sees("/client-phones/alerts", "kind"); got != "pin_locked" {
		t.Errorf("the alerts: %s", got)
	}
	forgot := func(what, other string) (inside.PhoneTry, string) {
		return asks[inside.PhoneTry](x, "/forgot", inside.PhoneForgot{Number: h.number, Client: uuid.MustParse(x.marta), What: what, Other: other, Proof: h.proof(inside.SignsForgot, h.number, x.marta, what)})
	}
	_, no := forgot("pin", "wrong-password")
	x.expect("without the password", no, "sign_in_wrong")
	try, no := forgot("pin", martasPassword)
	x.expect("with the password", words(no, try.Step), "code")
	if _, no := x.step("pin", inside.PhoneStep{Token: try.Token, PIN: "804417"}); no != "step_wrong" {
		t.Errorf("without the code: %s", no)
	}
	x.step("code", inside.PhoneStep{Token: try.Token, Code: try.TestCode})
	done, no := x.step("pin", inside.PhoneStep{Token: try.Token, PIN: "804417"})
	x.expect("a new PIN", words(no, done.Step), "done")
	x.expect("it counts", h.signsIn(x.marta, "804417"), "")
	me, _ := h.who()
	x.expect("with the lower limit", me.LowerMost, "5000.00")

	// The password the other way round, and a change by who knows it.
	try, _ = forgot("password", "804417")
	next, no := x.step("code", inside.PhoneStep{Token: try.Token, Code: try.TestCode})
	x.expect("the code", words(no, next.Step), "password")
	done, no = x.step("password", inside.PhoneStep{Token: try.Token, Password: "blue-Teapot-77"})
	x.expect("a new password", words(no, done.Step), "done")
	x.expect("in again", h.signsIn(x.marta, "804417"), "")
	changes := func(what, old, fresh string) string {
		_, no := asks[inside.PhoneDone](x, "/mine/secret", inside.PhoneSecret{Token: h.token, What: what, Old: old, New: fresh})
		return no
	}
	x.expect("the old password", changes("password", martasPassword, "another-One-5"), "sign_in_wrong")
	x.expect("an easy PIN", changes("pin", "804417", "222222"), "pin_easy")
	x.expect("another PIN", changes("pin", "804417", martasPIN), "")
	if x.texts("devices.secret_changed") != 3 {
		t.Errorf("%d messages about a changed PIN or password", x.texts("devices.secret_changed"))
	}

	// Staff take the sign in away, and the client joins again.
	x.officer.does("/clients/"+x.marta+"/app-access/reset", object{"note": "Forgot everything"}, "")
	_, no = h.who()
	x.expect("out", no, "signed_out")
	x.officer.does("/clients/"+x.marta+"/app-access/reset", object{"note": "Again"}, "phone_no_access")
	_, no = h.joins(nil)
	x.expect("joins again", no, "")
}

// A lost phone is blocked at once by the client or by staff, and opens only
// with an ID (A23.6 to A23.8, A23.10).
func TestBlockedAndChangedPhones(t *testing.T) {
	t.Parallel()
	x := withPhones(t)
	h := x.uses()
	r := x.latest(x.marta, "active")
	path := "/phone-registrations/" + r["id"].(string)
	block := object{"version": r["version"], "reason": "stolen", "checked_by": "questions", "note": "Called from a neighbour"}
	officer := x.officer
	officer.second = nil // nobody has to agree first
	officer.does(path+"/block", block, "")
	_, no := h.who()
	x.expect("out at once", no, "signed_out")
	x.expect("and cannot come back", h.signsIn(x.marta, martasPIN), "phone_blocked")
	x.expect("the salary arrives", words(x.deposits(x.savings, "7000", nil, "")["code"]), "<nil>")
	if x.texts("devices.blocked") != 1 {
		t.Error("the client did not hear of the block")
	}
	blocked := x.latest(x.marta, "blocked")
	again := object{"version": blocked["version"], "files": []any{}}
	x.officer.does(path+"/open", again, "field_wrong")
	again["files"] = []any{x.officer.upload("id.png", picture(), ""), x.officer.upload("face.png", picture(), "")}
	x.officer.does(path+"/open", again, "")
	x.expect("open again", h.signsIn(x.marta, martasPIN), "")
	if by := x.read(path)["decided_by"].(object)["name"]; by != "officer.bole" && by == nil {
		t.Errorf("who opened it: %v", by)
	}

	// The client does the same, with the PIN.
	stops := func(reason, pin string) string {
		_, no := asks[inside.PhoneDone](x, "/mine/stop", inside.PhoneStop{Token: h.token, Registration: uuid.MustParse(r["id"].(string)), Reason: reason, PIN: pin})
		return no
	}
	x.expect("with a wrong PIN", stops("lost", "500501"), "pin_wrong")
	x.expect("lost", stops("lost", martasPIN), "")
	_, no = h.who()
	x.expect("out again", no, "signed_out")

	// A phone with a changed system: lower limit and alert, or refused.
	blocked = x.latest(x.marta, "blocked")
	x.officer.does(path+"/open", object{"version": blocked["version"], "files": []any{x.officer.upload("id.png", picture(), ""), x.officer.upload("face.png", picture(), "")}}, "")
	rule := x.read("/client-phones/rule")
	x.put("/client-phones/rule", with(rule, object{"lower_days": 0}), "")
	x.copy.db.Exec(t, `UPDATE devices.registration SET lower_until = NULL`)
	h.facts.ChangedSystem = true
	x.expect("a changed system", h.signsIn(x.marta, martasPIN), "")
	me, _ := h.who()
	x.expect("has the lower limit", words(me.LowerMost, me.LowerUntil), "5000.00")
	x.expect("which counts", x.pays("5000.01"), "phone_lower_limit")
	x.expect("below it", x.pays("10"), "")
	x.expect("the alert", x.alerted(), "changed_system lower_limit")
	rule = x.read("/client-phones/rule")
	x.put("/client-phones/rule", with(rule, object{"changed_system": "refuse", "oldest_app": "1.2"}), "")
	x.expect("an old app", h.signsIn(x.marta, martasPIN), "app_too_old")
	h.facts.AppVersion = "1.10"
	x.expect("refused", h.signsIn(x.marta, martasPIN), "system_changed")
	h.facts.ChangedSystem, h.facts.ChangedApp = false, true
	x.expect("a changed app", h.signsIn(x.marta, martasPIN), "app_changed")
	alert := x.items("/client-phones/alerts")[0].(object)
	x.does("/client-phones/alerts/"+alert["id"].(string)+"/look", object{"note": "Called the client"}, "")
	x.does("/client-phones/alerts/"+alert["id"].(string)+"/look", object{"note": "Again"}, "alert_looked")
}

// Above the set number of clients on one phone the next one waits for staff,
// who can also block the phone for everybody (A23.6, A23.12).
func TestManyClientsOnOnePhone(t *testing.T) {
	t.Parallel()
	x := withPhones(t)
	old := x.uses()
	rule := x.read("/client-phones/rule")
	x.put("/client-phones/rule", with(rule, object{"clients": 1}), "")
	yonas := x.people(x.bole, "Yonas")[0].(string)
	savings := x.opens(yonas, x.product, nil, "")
	x.deposits(savings, "100", nil, "")
	mine := x.phone("Redmi 13")
	join := func(h *handset) inside.PhoneTry {
		try, no := h.joins(func(j *inside.PhoneJoin) {
			j.Account, j.FirstName, j.LastName, j.Mobile, j.Username = x.numberOf(savings), "Yonas", "Of Yonas", "09"+name4("Yonas"), "yonas.1"
		})
		if no != "" {
			t.Fatalf("Yonas joins: %s", no)
		}
		x.untilProof(try, "804417")
		return try
	}
	try := join(mine)
	x.step("proof", inside.PhoneStep{Token: try.Token, Proof: "branch"})
	r := x.latest(yonas, "waiting")
	path := "/phone-registrations/" + r["id"].(string) + "/decision"
	x.officer.does(path, object{"version": r["version"], "decision": "allow", "note": "Came with the ID"}, "phone_papers")
	x.officer.does(path, object{"version": r["version"], "decision": "allow", "note": "Came with the ID", "files": []any{x.officer.upload("id.png", picture(), ""), x.officer.upload("face.png", picture(), "")}}, "")
	x.expect("Yonas is in", mine.signsIn(yonas, "804417"), "")

	// Yonas goes to the phone of Marta, where one client is the most.
	try, no := old.comes("yonas.1", martasPassword)
	x.expect("on the phone of Marta", no, "")
	x.untilProof(try, "804417")
	x.step("proof", inside.PhoneStep{Token: try.Token, Proof: "old_phone"})
	q, _ := asks[inside.PhoneQuestions](x, "/questions", inside.PhoneLook{Number: mine.number, Proof: mine.proof(inside.SignsLook, mine.number)})
	_, no = asks[inside.PhoneDone](x, "/questions/answer", inside.PhoneAnswer{Number: mine.number, Question: q.Items[0].ID, Yes: true, Proof: mine.proof(inside.SignsAnswer, mine.number, q.Items[0].ID.String(), "yes")})
	x.expect("the yes", no, "")
	x.expect("still waits", old.signsIn(yonas, "804417"), "phone_waits")
	x.expect("and the first one goes on", mine.signsIn(yonas, "804417"), "")
	x.expect("the alert", x.alerted(), "many_clients waits")
	r = x.latest(yonas, "waiting")
	x.officer.does("/phone-registrations/"+r["id"].(string)+"/decision", object{"version": r["version"], "decision": "allow", "note": "Husband and wife"}, "")
	x.expect("with the yes of staff", old.signsIn(yonas, "804417"), "")
	x.expect("Marta as well", old.signsIn(x.marta, martasPIN), "")
	phone := x.read("/client-phones/" + r["phone_id"].(string))
	x.expect("the phone", words(len(phone["items"].([]any)), phone["most"]), "2 1")
	x.expect("the numbers", words(x.read("/client-phones/numbers")["active"]), "2")
	x.expect("found by the end of the number", words(len(x.items("/client-phones?search="+old.number[len(old.number)-4:]))), "2")
	x.does("/client-phones/"+r["phone_id"].(string)+"/block", object{"reason": "fraud", "note": "Used for fraud"}, "")
	x.expect("nobody is in", words(old.signsIn(yonas, "804417"), old.signsIn(x.marta, martasPIN)), "phone_blocked phone_blocked")

	// Long after, what is known of the phone is deleted, and what was done with
	// it stays.
	x.copy.db.Exec(t, `UPDATE devices.phone SET last_at = now() - interval '3 years'`)
	x.copy.db.Exec(t, `UPDATE devices.registration SET ended_at = now() - interval '3 years' WHERE ended_at IS NOT NULL`)
	if err := pgx.BeginFunc(ctx, x.in().Pool, func(tx pgx.Tx) error { return devices.Forget(ctx, tx) }); err != nil {
		t.Fatal(err)
	}
	gone := x.read("/phone-registrations/" + r["id"].(string))
	if shown := gone["registration"].(object); shown["model"] != "" || shown["last4"] != r["last4"] || len(gone["uses"].([]any)) == 0 {
		t.Errorf("after the set time: %v", gone)
	}
}

// The real program for clients beside the real core: a client joins, staff say
// yes, and the client signs in, all through the address that the app uses.
func TestTheProgramForClients(t *testing.T) {
	t.Parallel()
	x := withPhones(t)
	listen := free(t)
	x.beside("client", listen)
	ask := func(method, path, token string, body any) object {
		t.Helper()
		var content []byte
		if body != nil {
			content = jsonOf(t, body)
		}
		r, _ := http.NewRequest(method, "http://"+listen+"/app/v1"+path, bytes.NewReader(content))
		r.Host = x.copy.config.Hosts[0]
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer w.Body.Close()
		out := object{}
		if err := json.NewDecoder(w.Body).Decode(&out); err != nil {
			t.Fatal(path, err)
		}
		return out
	}
	start := ask("GET", "/start", "", nil)
	if start["institution"] != x.in().Code || len(start["languages"].([]any)) != 7 {
		t.Errorf("start: %v", start)
	}
	is := func(what string, got any, want string) {
		t.Helper()
		x.expect(what, fmt.Sprint(got), want)
	}
	h := x.phone("Galaxy")
	// signs asks for a challenge through the program as well.
	signs := func(what string, about ...string) object {
		c := ask("POST", "/challenge", "", nil)
		nonce, there := c["nonce"].(string)
		if !there {
			t.Fatalf("no challenge: %v", c)
		}
		sum := sha256.Sum256(inside.PhoneText(start["institution"].(string), what, nonce, about...))
		sign, err := ecdsa.SignASN1(rand.Reader, h.key, sum[:])
		if err != nil {
			t.Fatal(err)
		}
		return object{"nonce": nonce, "signature": sign}
	}
	phone := object{"model": "Galaxy", "system": "android", "system_version": "15", "app_version": "1.0"}
	account := x.numberOf(x.savings)
	join := object{"key": h.public(), "phone": phone, "account": account, "first_name": "Marta", "last_name": "Of Marta", "mobile": "09" + name4("Marta"), "username": "marta.1", "password": martasPassword, "language": "am"}
	join["proof"] = signs(inside.SignsJoin, account, "marta.2")
	is("another name than signed", ask("POST", "/join", "", join)["code"], "proof_wrong")
	join["proof"] = signs(inside.SignsJoin, account, "marta.1")
	try := ask("POST", "/join", "", join)
	token, _ := try["token"].(string)
	is("the first step", try["step"], "code")
	is("the code", ask("POST", "/try/code", token, object{"code": try["test_code"]})["step"], "pin")
	is("an easy PIN", ask("POST", "/try/pin", token, object{"pin": "123456"})["code"], "pin_easy")
	is("the PIN", ask("POST", "/try/pin", token, object{"pin": martasPIN})["step"], "proof")
	pictures := []object{}
	for _, p := range papers() {
		pictures = append(pictures, object{"name": p.Name, "content": p.Content})
	}
	is("the pictures", ask("POST", "/try/proof", token, object{"proof": "papers", "papers": pictures})["step"], "waiting")
	r := x.latest(x.marta, "waiting")
	x.officer.does("/phone-registrations/"+r["id"].(string)+"/decision", object{"version": r["version"], "decision": "allow", "note": "The face fits"}, "")
	is("staff said yes", ask("GET", "/try", token, nil)["step"], "done")

	number, client := try["number"].(string), try["client"].(string)
	me := ask("POST", "/sign-in", "", object{"number": number, "client": client, "phone": phone, "proof": signs(inside.SignsIn, number, client), "pin": martasPIN})
	session, _ := me["token"].(string)
	is("who is in", me["client"], client)
	is("the language is saved", ask("PUT", "/me/settings", session, object{"language": "om", "look": "light"})["done"], "true")
	is("and comes back", ask("GET", "/me", session, nil)["settings"].(object)["language"], "om")
	is("the account", ask("GET", "/accounts", session, nil)["items"].([]any)[0].(object)["number"], account)
	is("out", ask("POST", "/sign-out", session, nil)["done"], "true")
	is("the session is over", ask("GET", "/me", session, nil)["code"], "signed_out")
}

// phoneSamples lets a browser test use the app as a client: the client joins
// with a phone, and signs in when a PIN is all that is asked for. Phones with
// the same name are the same phone.
func (s tester) phoneSamples() http.HandlerFunc {
	server := httptest.NewServer(s.app.Inside())
	s.t.Cleanup(server.Close)
	var mine sync.Mutex
	phones := map[string]*handset{}
	return func(w http.ResponseWriter, r *http.Request) {
		mine.Lock()
		defer mine.Unlock()
		q := r.URL.Query()
		x := &calling{tester: s, door: inside.NewOther(server.URL, inside.CoreClient())}
		h := phones[q.Get("phone")]
		if h == nil {
			h = x.phone("Galaxy A15")
			phones[q.Get("phone")] = h
		}
		h.x, h.facts.ChangedSystem = x, q.Get("changed") != ""
		no := ""
		if q.Get("signs") != "" {
			no = h.signsIn(q.Get("client"), q.Get("pin"))
		} else {
			in := inside.PhoneJoin{Key: h.public(), Phone: h.facts, Account: q.Get("account"), FirstName: q.Get("first"), LastName: q.Get("last"), Mobile: q.Get("mobile"), Username: q.Get("username"), Password: martasPassword}
			in.Proof = h.proof(inside.SignsJoin, in.Account, in.Username)
			var try inside.PhoneTry
			if try, no = asks[inside.PhoneTry](x, "/join", in); no == "" {
				h.number = try.Number
				step := inside.PhoneStep{Token: try.Token, Proof: q.Get("proof")}
				if step.Proof == "papers" {
					step.Papers = papers()
				}
				if _, no = x.step("code", inside.PhoneStep{Token: try.Token, Code: try.TestCode}); no == "" {
					if _, no = x.step("pin", inside.PhoneStep{Token: try.Token, PIN: martasPIN}); no == "" {
						_, no = x.step("proof", step)
					}
				}
			}
		}
		if no != "" {
			http.Error(w, no, http.StatusTeapot)
		}
	}
}
