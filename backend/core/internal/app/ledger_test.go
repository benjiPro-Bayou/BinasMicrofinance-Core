package app

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/money"
)

// account gives the key of an account of the starting chart.
func (s tester) account(code string) string {
	s.t.Helper()
	for _, a := range s.items("/ledger/accounts") {
		if a := a.(object); a["code"] == code {
			return a["id"].(string)
		}
	}
	s.t.Fatalf("no account %s", code)
	return ""
}

func (s tester) does(path string, body object, expected string) object {
	s.t.Helper()
	var content any // nothing at all, and not "null"
	if body != nil {
		content = body
	}
	code, a := s.send("POST", path, content, uuid.Must(uuid.NewV7()))
	got, _ := a["code"].(string)
	if got != expected || (expected == "") != (code == 200) {
		s.t.Errorf("POST %s: %d %v, expected %q", path, code, a, expected)
	}
	return a
}

func part(account, amount string) object { return object{"account_id": account, "amount": amount} }

func (s tester) balance(code string) string {
	s.t.Helper()
	var list []string
	for _, b := range s.read("/ledger/accounts/" + s.account(code))["balances"].([]any) {
		b := b.(object)
		list = append(list, fmt.Sprint(b["currency"], " ", b["balance"]))
	}
	return strings.Join(list, ", ")
}

func TestChartOfAccounts(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	form := object{"version": 0, "code": "54400", "name": "Travel", "kind": "expense", "header": false, "parent_id": s.account("50000"), "tag": "Office cost",
		"manual": "both", "description": "", "status": "active"}
	id := newID()
	path := "/ledger/accounts/" + id
	s.put(path, with(form, object{"code": "5 44"}), "account_code_form")
	s.put(path, with(form, object{"code": "54100"}), "code_used")
	s.put(path, with(form, object{"parent_id": s.account("10000")}), "parent_wrong")
	s.put(path, with(form, object{"parent_id": s.account("54100")}), "parent_wrong")
	s.put(path, with(form, object{"parent_id": newID()}), "not_found")
	s.put(path, with(form, object{"header": true}), "header_not_manual")
	s.put(path, form, "")
	s.put(path, form, "changed_meanwhile")
	s.put(path, with(form, object{"version": 1, "manual": "debit"}), "")

	// A header below a header, and never below itself.
	travel := newID()
	header := with(form, object{"code": "54000", "name": "Office", "header": true, "manual": "none"})
	s.put("/ledger/accounts/"+travel, header, "")
	below := newID()
	s.put("/ledger/accounts/"+below, with(header, object{"code": "54001", "parent_id": travel}), "")
	s.put("/ledger/accounts/"+travel, with(header, object{"version": 1, "parent_id": below}), "parent_wrong")

	// Never used, so it can go; one that something needs stays.
	s.does(path+"/delete", object{"version": 1}, "changed_meanwhile")
	s.does(path+"/delete", object{"version": 2}, "")
	s.does(path+"/delete", object{"version": 2}, "not_found")
	s.does("/ledger/accounts/"+travel+"/delete", object{"version": 1}, "account_used")
	s.does("/ledger/accounts/"+s.account("18000")+"/delete", object{"version": 1}, "account_used")

	// Activities: the right kind of account only.
	if list := s.items("/ledger/activities"); len(list) != 14 {
		t.Errorf("%d activities", len(list))
	}
	s.put("/ledger/activities/cash_at_vault", object{"version": 1, "account_id": s.account("21100")}, "account_kind")
	s.put("/ledger/activities/cash_at_vault", object{"version": 1, "account_id": s.account("10000")}, "account_kind")
	s.put("/ledger/activities/cash_at_vault", object{"version": 1, "account_id": s.account("10200")}, "")
	// Two accounts belong to the system alone.
	s.put("/ledger/activities/suspense", object{"version": 1, "account_id": s.account("22100")}, "system_account")
	s.put("/ledger/activities/suspense", object{"version": 1, "account_id": s.account("22330")}, "")
	s.put("/ledger/accounts/"+s.account("22330"), object{"version": 1, "code": "22330", "name": "Partners, to pay", "kind": "liability", "header": false, "parent_id": s.account("20000"),
		"manual": "both", "description": "", "status": "active"}, "system_account")
	s.put("/ledger/accounts/"+s.account("22330"), object{"version": 1, "code": "22330", "name": "Partners, to pay", "kind": "liability", "header": false, "parent_id": s.account("20000"),
		"manual": "none", "cash_flow": "cash", "description": "", "status": "active"}, "cash_is_asset")
	s.put("/ledger/activities/unknown_thing", object{"version": 0, "account_id": s.account("10200")}, "not_found")
}

func TestEntriesByHand(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	east := s.office("District East", "DE", "District", s.top())
	bole := s.office("Bole", "BL", "Branch", east)
	rent, bank, loans := s.account("54100"), s.account("10200"), s.account("12100")
	form := object{"office_id": bole, "currency": "ETB", "reference": "INV 7", "comment": "Rent of December",
		"debit": []object{part(rent, "18000.00")}, "credit": []object{part(bank, "17000.00"), part(s.account("10100"), "1000.00")}}
	for expected, change := range map[string]object{
		"not_balanced":        {"debit": []object{part(rent, "18000.01")}},
		"amount_wrong":        {"debit": []object{part(rent, "18000.001")}},
		"account_not_manual":  {"debit": []object{part(loans, "18000.00")}},
		"entry_date_wrong":    {"date": "2026-12-25"},
		"currency_not_active": {"currency": "USD"},
		"not_found":           {"debit": []object{part(newID(), "18000.00")}},
	} {
		s.does("/ledger/entries", with(form, change), expected)
	}
	s.does("/ledger/entries", with(form, object{"debit": []object{part(rent, "0.00")}}), "amount_wrong")
	s.does("/ledger/entries", with(form, object{"debit": []object{part(rent, "-5.00")}}), "field_wrong")
	// Credit only, debit only.
	s.does("/ledger/entries", with(form, object{"debit": []object{part(s.account("10320"), "18000.00")}}), "account_not_manual")
	s.does("/ledger/entries", with(form, object{"debit": []object{part(s.account("22310"), "18000.00")}, "date": "2026-12-01"}), "")

	// Nothing is booked before the second person said yes.
	request := s.waits("POST", "/ledger/entries", form)
	if got := s.balance("54100"); got != "" {
		t.Errorf("booked before the yes: %s", got)
	}
	if r := s.second.read("/requests/" + request)["request"].(object); r["amount"] != "18000" || r["money"] != true {
		t.Errorf("request: %v", r)
	}
	shown := fmt.Sprint(s.second.read("/requests/" + request)["lines"])
	if !strings.Contains(shown, "54100 Rent and admin 18000.00") || !strings.Contains(shown, "Bole") {
		t.Errorf("the checker reads: %s", shown)
	}
	s.second.says(request, "approve", "", 200, "approved")
	if got := s.balance("54100"); got != "ETB 18000.00" {
		t.Errorf("rent: %s", got)
	}
	if got := s.balance("10200"); got != "ETB -34000.00" {
		t.Errorf("bank: %s", got)
	}

	list := s.read("/ledger/entries?account=" + rent)["items"].([]any)
	if len(list) != 1 {
		t.Fatalf("entries of rent: %v", list)
	}
	e := list[0].(object)
	if e["by"] != "abel desta" || e["may_reverse"] != true || len(e["lines"].([]any)) != 3 || e["office"].(object)["name"] != "Bole" || e["reference"] != "INV 7" {
		t.Errorf("entry: %v", e)
	}
	one := "/ledger/entries/" + e["id"].(string)
	for query, want := range map[string]int{"": 2, "number=" + fmt.Sprint(e["number"]): 1, "kind=manual": 2, "kind=system": 0, "from=2026-12-24": 1, "until=2026-12-01": 1,
		"below=" + east: 2, "below=" + s.top() + "&limit=1": 1, "account=" + bank + "&from=2026-12-02": 1} {
		if got := len(s.read("/ledger/entries?" + query)["items"].([]any)); got != want {
			t.Errorf("%q: %d entries, expected %d", query, got, want)
		}
	}
	first := s.read("/ledger/entries?limit=1&account=" + bank)
	rest := s.read("/ledger/entries?limit=1&account=" + bank + "&cursor=" + first["next"].(string))
	if a, b := first["items"].([]any)[0].(object), rest["items"].([]any)[0].(object); a["date"] != "2026-12-24" || b["date"] != "2026-12-01" || rest["next"] != nil {
		t.Errorf("pages: %v %v", a, b)
	}
	lines := s.read("/ledger/accounts/" + bank + "/lines?limit=1")
	more := s.read("/ledger/accounts/" + bank + "/lines?limit=1&cursor=" + strings.ReplaceAll(lines["next"].(string), "+", "%2B"))
	if a, b := lines["items"].([]any)[0].(object), more["items"].([]any)[0].(object); a["amount"] != "17000.00" || b["date"] != "2026-12-01" || a["side"] != "credit" {
		t.Errorf("lines: %v %v", a, b)
	}

	// Reversed once, by an entry that cannot be reversed itself. A closed
	// account does not stop it.
	s.does("/ledger/accounts/"+rent+"/delete", object{"version": 1}, "account_used")
	s.put("/ledger/accounts/"+rent, object{"version": 1, "code": "54100", "name": "Rent and admin", "kind": "expense", "header": false, "parent_id": s.account("50000"),
		"manual": "both", "description": "", "status": "disabled"}, "")
	s.put("/ledger/accounts/"+rent, object{"version": 2, "code": "54100", "name": "Rent and admin", "kind": "income", "header": false,
		"manual": "both", "description": "", "status": "disabled"}, "account_in_use")
	s.does("/ledger/entries", form, "account_not_manual")
	back := s.does(one+"/reverse", object{"comment": "Booked twice"}, "")
	s.does(one+"/reverse", object{"comment": "Booked twice"}, "reversed_already")
	s.does("/ledger/entries/"+back["id"].(string)+"/reverse", object{"comment": "No"}, "not_by_hand")
	if got := s.balance("54100"); got != "ETB 0.00" {
		t.Errorf("rent after the reversal: %s", got)
	}
	if e := s.read(one); e["reversed_by"].(object)["id"] != back["id"] || e["may_reverse"] != false {
		t.Errorf("reversed: %v", e)
	}
	if e := s.read("/ledger/entries/" + back["id"].(string)); e["reverses"].(object)["number"] != list[0].(object)["number"] || e["kind"] != "reversal" {
		t.Errorf("reversal: %v", e)
	}
	s.booksFit()
}

func (s tester) booksFit() {
	s.t.Helper()
	for range 2 { // before and after counting
		wrong, err := ledger.Check(ctx, s.copy.db.App)
		if err != nil {
			s.t.Fatal(err)
		}
		if len(wrong) > 0 {
			s.t.Errorf("the books do not fit: %v", wrong)
		}
		if err := ledger.Count(ctx, s.in()); err != nil {
			s.t.Fatal(err)
		}
	}
}

func TestFrequentPostings(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	east := s.office("District East", "DE", "District", s.top())
	bole := s.office("Bole", "BL", "Branch", east)
	rent, fuel, bank, cash := s.account("54100"), s.account("54200"), s.account("10200"), s.account("10100")
	side := func(tag any, many bool, accounts ...string) object {
		o := object{"accounts": append([]string{}, accounts...), "many": many}
		if tag != nil {
			o["tag"] = tag
		}
		return o
	}
	id := newID()
	form := object{"version": 0, "name": "Office costs", "description": "", "office_id": east, "debit": side("Office cost", true), "credit": side(nil, false, bank), "status": "active"}
	s.put("/ledger/rules/"+id, with(form, object{"debit": side("Office cost", true, rent)}), "rule_side")
	s.put("/ledger/rules/"+id, with(form, object{"debit": side(nil, true)}), "rule_side")
	s.put("/ledger/rules/"+id, with(form, object{"debit": side("Nothing", true)}), "tag_unknown")
	s.put("/ledger/rules/"+id, with(form, object{"debit": side(nil, false, s.account("12100"))}), "account_not_manual")
	s.put("/ledger/rules/"+id, form, "")
	s.put("/ledger/rules/"+newID(), form, "name_used")
	if r := s.items("/ledger/rules")[0].(object); r["office"].(object)["name"] != "District East" || r["debit"].(object)["tag"] != "Office cost" {
		t.Errorf("rule: %v", r)
	}
	entry := object{"rule_id": id, "office_id": bole, "currency": "ETB", "debit": []object{part(rent, "10.00"), part(fuel, "5.00")}, "credit": []object{part(bank, "15.00")}}
	s.does("/ledger/entries", with(entry, object{"credit": []object{part(cash, "15.00")}}), "rule_account")
	s.does("/ledger/entries", with(entry, object{"credit": []object{part(bank, "5.00"), part(bank, "10.00")}}), "rule_one_line")
	s.does("/ledger/entries", with(entry, object{"office_id": s.top()}), "rule_office")
	b := s.does("/ledger/entries", entry, "")
	if e := s.read("/ledger/entries/" + b["id"].(string)); e["rule"].(object)["name"] != "Office costs" {
		t.Errorf("entry: %v", e)
	}
	s.put("/ledger/rules/"+id, with(form, object{"version": 1, "status": "disabled"}), "")
	s.does("/ledger/entries", entry, "not_found")
}

func TestOpeningBalances(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	bole := s.office("Bole", "BL", "Branch", s.office("District East", "DE", "District", s.top()))
	form := object{"office_id": bole, "currency": "ETB", "date": "2026-07-07",
		"debit": []object{part(s.account("10200"), "300.00"), part(s.account("12100"), "700.00")}, "credit": []object{part(s.account("21100"), "600.00"), part(s.account("31100"), "400.00")}}
	s.does("/ledger/opening-balances", with(form, object{"debit": []object{part(s.account("10200"), "300.00")}}), "not_balanced")
	s.does("/ledger/opening-balances", with(form, object{"date": "2026-12-25"}), "date_later")
	b := s.does("/ledger/opening-balances", form, "")
	s.does("/ledger/opening-balances", form, "opening_there")
	s.does("/ledger/entries/"+b["id"].(string)+"/reverse", object{"comment": "A wrong list"}, "")
	s.does("/ledger/opening-balances", form, "")
	if got := s.balance("21100"); got != "ETB 600.00" {
		t.Errorf("savings: %s", got)
	}
	s.booksFit()
}

// A person of one branch sees and books only there, and only up to the amount
// of the role. Who checks has a limit too.
func TestLedgerRights(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true)
	testSenders(s)
	east := s.office("District East", "DE", "District", s.top())
	bole, arada := s.office("Bole", "BL", "Branch", east), s.office("Arada", "AR", "Branch", east)
	s.put("/roles/"+newID(), with(roleForm, object{"name": "Bookkeeper", "offices": "own"}), "")
	s.put("/roles/"+newID(), with(roleForm, object{"name": "Head bookkeeper", "offices": "all"}), "")
	matrix := s.read("/role-matrix")
	cell := func(role, level, largest string) object {
		return object{"role_id": s.role(role)["id"], "action": "ledger.entry.book", "level": level, "largest": largest}
	}
	s.put("/role-matrix", object{"version": matrix["version"], "cells": []object{cell("Bookkeeper", "make", "1000.00"), cell("Head bookkeeper", "check", "500.00")}}, "")
	_, code := s.newUser("sara.girma", object{"office_id": bole, "roles": []any{s.as("Bookkeeper")}})
	sara := s.begin("sara.girma", code)
	_, code = s.newUser("yonas.bekele", object{"roles": []any{s.as("Head bookkeeper")}})
	yonas := s.begin("yonas.bekele", code)

	entry := func(office, amount string) object {
		return object{"office_id": office, "currency": "ETB", "debit": []object{part(s.account("54100"), amount)}, "credit": []object{part(s.account("10200"), amount)}}
	}
	other := s.does("/ledger/entries", entry(arada, "5.00"), "")
	if code, a := sara.sendOnly("POST", "/ledger/entries", entry(arada, "5.00"), uuid.Must(uuid.NewV7())); code != 403 {
		t.Errorf("another office: %d %v", code, a)
	}
	if code, a := sara.sendOnly("POST", "/ledger/entries", entry(bole, "1000.01"), uuid.Must(uuid.NewV7())); code != 403 || a["code"] != "above_your_limit" {
		t.Errorf("above the limit: %d %v", code, a)
	}
	small, large := sara.waits("POST", "/ledger/entries", entry(bole, "500.00")), sara.waits("POST", "/ledger/entries", entry(bole, "500.01"))
	list := fmt.Sprint(yonas.items("/requests?list=to_check"))
	if !strings.Contains(list, small) || strings.Contains(list, large) {
		t.Errorf("the list of a checker with a limit: %s", list)
	}
	yonas.says(large, "approve", "", 403, "not_allowed")
	yonas.says(small, "approve", "", 200, "approved")
	s.second.says(large, "approve", "", 200, "approved")

	if got := len(sara.items("/ledger/entries")); got != 2 {
		t.Errorf("a person of one branch sees %d entries", got)
	}
	sara.refused("/ledger/entries/"+other["id"].(string), "outside_office")
	sara.refused("/ledger/entries?below="+arada, "outside_office")
	if got := len(sara.items("/ledger/accounts/" + s.account("10200") + "/lines")); got != 2 {
		t.Errorf("a person of one branch sees %d lines", got)
	}
	if got := sara.balance("54100"); got != "ETB 1000.01" {
		t.Errorf("the balance for one branch: %s", got)
	}
	if got := s.balance("54100"); got != "ETB 1005.01" {
		t.Errorf("the balance for everybody: %s", got)
	}
}

// books is a ledger with branches and client accounts, for what no screen
// does yet: the modules of the next pieces book like this.
type books struct {
	tester
	birr              money.Currency
	offices           []uuid.UUID
	savings, cash     uuid.UUID
	clients, business []uuid.UUID
}

func (b books) book(work func(ctx context.Context, tx pgx.Tx, c change.Record) error) error {
	return pgx.BeginFunc(ctx, b.in().Pool, func(tx pgx.Tx) error {
		var date day.Date
		if err := tx.QueryRow(ctx, `SELECT date FROM organisation.business_date`).Scan(&date); err != nil {
			return err
		}
		c, err := change.OnServer(ctx, tx, "ledger.test.book", date, change.ServerWork)
		if err != nil {
			return err
		}
		if err := work(ctx, tx, c); err != nil {
			return err
		}
		return audit.Changed(ctx, tx, c, audit.Line{Record: "ledger.test", New: object{"name": "test"}})
	})
}

func (b books) amount(text string) money.Amount {
	b.t.Helper()
	a, err := money.Parse(text, b.birr)
	if err != nil {
		b.t.Fatal(err)
	}
	return a
}

func openBooks(t testing.TB, offices, clients, business int) books {
	b := books{tester: signedIn(t, "2026-12-24")}
	var err error
	if b.birr, err = money.NewCurrency("ETB", 2, money.HalfUp); err != nil {
		t.Fatal(err)
	}
	east := b.office("District East", "DE", "District", b.top())
	for n := range offices {
		b.offices = append(b.offices, uuid.MustParse(b.office(fmt.Sprint("Branch ", n), fmt.Sprint("B", n), "Branch", east)))
	}
	b.savings, b.cash = uuid.MustParse(b.account("21100")), uuid.MustParse(b.account("10110"))
	if err := b.book(func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		for n := range clients + business {
			id := uuid.Must(uuid.NewV7())
			office := b.offices[n%offices]
			if err := ledger.OpenCustomer(ctx, tx, c, ledger.CustomerAccount{ID: id, Account: b.savings, Office: office, Currency: "ETB", Busy: n >= clients}); err != nil {
				return err
			}
			if n >= clients {
				b.business = append(b.business, id)
				continue
			}
			b.clients = append(b.clients, id)
			if _, err := ledger.Post(ctx, tx, c, ledger.Entry{Source: "savings.deposit", Office: office, Lines: []ledger.Line{
				{Office: office, Account: b.cash, Debit: b.amount("1000.00")}, {Office: office, Account: b.savings, Customer: id, Credit: b.amount("1000.00")}}}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return b
}

func (b books) of(client uuid.UUID) uuid.UUID {
	if n := slices.Index(b.clients, client); n >= 0 {
		return b.offices[n%len(b.offices)]
	}
	return b.offices[(len(b.clients)+slices.Index(b.business, client))%len(b.offices)]
}

func (b books) pay(from, to uuid.UUID, amount string) error {
	return b.book(func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		_, err := ledger.Post(ctx, tx, c, ledger.Entry{Source: "payment.internal", Office: b.of(from), Lines: []ledger.Line{
			{Office: b.of(from), Account: b.savings, Customer: from, Debit: b.amount(amount)}, {Office: b.of(to), Account: b.savings, Customer: to, Credit: b.amount(amount)}}})
		return err
	})
}

func (b books) has(client uuid.UUID) string {
	b.t.Helper()
	x, err := ledger.CustomerBalance(ctx, b.copy.db.App, client)
	if err != nil {
		b.t.Fatal(err)
	}
	return x.Balance.StringFixed(2)
}

func TestClientBalances(t *testing.T) {
	t.Parallel()
	b := openBooks(t, 2, 4, 1)
	if err := b.pay(b.clients[0], b.clients[1], "400.00"); err != nil {
		t.Fatal(err)
	}
	if err := b.pay(b.clients[0], b.clients[1], "600.01"); !errors.Is(err, ledger.ErrNotEnough) {
		t.Errorf("more than there is: %v", err)
	}
	if x, y := b.has(b.clients[0]), b.has(b.clients[1]); x != "600.00" || y != "1400.00" {
		t.Errorf("balances: %s %s", x, y)
	}
	// Two offices: what one owes the other is booked on both sides.
	if got := b.balance("18000"); got != "ETB 0.00" {
		t.Errorf("between offices: %s", got)
	}
	var lines int
	if err := b.copy.db.App.QueryRow(ctx, `SELECT count(*) FROM ledger.line WHERE account_id = $1`, b.account("18000")).Scan(&lines); err != nil || lines != 2 {
		t.Errorf("%d lines between offices, %v", lines, err)
	}

	// A busy account: the money counts at once, and it can be spent at once.
	shop := b.business[0]
	for range 3 {
		if err := b.pay(b.clients[1], shop, "100.00"); err != nil {
			t.Fatal(err)
		}
	}
	if got := b.has(shop); got != "300.00" {
		t.Errorf("busy: %s", got)
	}
	b.booksFit()
	if err := b.pay(b.clients[1], shop, "50.00"); err != nil {
		t.Fatal(err)
	}
	if err := b.pay(shop, b.clients[2], "350.01"); !errors.Is(err, ledger.ErrNotEnough) {
		t.Errorf("more than a busy account has: %v", err)
	}
	if err := b.pay(shop, b.clients[2], "350.00"); err != nil {
		t.Errorf("all of a busy account: %v", err)
	}
	b.booksFit()

	// A new business date keeps the balance of the day before.
	b.moveBusinessDate("2026-12-25")
	if err := b.pay(b.clients[2], b.clients[0], "1.00"); err != nil {
		t.Fatal(err)
	}
	x, err := ledger.CustomerBalance(ctx, b.copy.db.App, b.clients[2])
	if err != nil || x.OfPreviousClose.String() != "1350" || x.Balance.String() != "1349" {
		t.Errorf("after the day: %+v %v", x, err)
	}
}

// The database itself refuses, whatever a program tries.
func TestTheDatabaseKeepsTheBooks(t *testing.T) {
	t.Parallel()
	b := openBooks(t, 2, 2, 0)
	app := b.in().Pool
	refused := func(what, expected string, work func(tx pgx.Tx, change uuid.UUID) error) {
		t.Helper()
		err := b.book(func(ctx context.Context, tx pgx.Tx, c change.Record) error { return work(tx, c.ID) })
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.ConstraintName != expected && pg.Code != expected {
			t.Errorf("%s: %v, expected %s", what, err, expected)
		}
	}
	entry := func(tx pgx.Tx, change uuid.UUID) (id uuid.UUID) {
		if err := tx.QueryRow(ctx, `INSERT INTO ledger.entry (change_id, kind, source, business_date, office_id) VALUES ($1, 'system', 'test.entry', '2026-12-24', $2) RETURNING id`,
			change, b.offices[0]).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	line := func(tx pgx.Tx, id uuid.UUID, second string, args ...any) error {
		_, err := tx.Exec(ctx, `INSERT INTO ledger.line (entry_id, number, business_date, office_id, account_id, customer_id, currency, debit, credit)
			VALUES ($1, 1, '2026-12-24', $2, $3, NULL, 'ETB', 5, 0), ($1, 2, `+second+`)`, append([]any{id, b.offices[0], b.cash}, args...)...)
		return err
	}
	refused("not equal", "entry_balanced", func(tx pgx.Tx, c uuid.UUID) error {
		return line(tx, entry(tx, c), `'2026-12-24', $2, $3, NULL, 'ETB', 0, 4.99`)
	})
	refused("another office", "entry_balanced", func(tx pgx.Tx, c uuid.UUID) error {
		return line(tx, entry(tx, c), `'2026-12-24', $4, $3, NULL, 'ETB', 0, 5`, b.offices[1])
	})
	refused("another day", "line_date", func(tx pgx.Tx, c uuid.UUID) error {
		return line(tx, entry(tx, c), `'2026-12-23', $2, $3, NULL, 'ETB', 0, 5`)
	})
	refused("a header", "account_header", func(tx pgx.Tx, c uuid.UUID) error {
		return line(tx, entry(tx, c), `'2026-12-24', $2, $4, NULL, 'ETB', 0, 5`, b.account("10000"))
	})
	refused("the account of another client office", "customer_fits", func(tx pgx.Tx, c uuid.UUID) error {
		return line(tx, entry(tx, c), `'2026-12-24', $2, $4, $5, 'ETB', 0, 5`, b.savings, b.clients[1])
	})
	refused("both sides", "line_one_side", func(tx pgx.Tx, c uuid.UUID) error {
		return line(tx, entry(tx, c), `'2026-12-24', $2, $3, NULL, 'ETB', 5, 5`)
	})
	var old uuid.UUID
	if err := app.QueryRow(ctx, `SELECT id FROM ledger.entry ORDER BY id LIMIT 1`).Scan(&old); err != nil {
		t.Fatal(err)
	}
	refused("more lines for an old entry", "entry_closed", func(tx pgx.Tx, _ uuid.UUID) error {
		_, err := tx.Exec(ctx, `INSERT INTO ledger.line (entry_id, number, business_date, office_id, account_id, currency, debit, credit)
			VALUES ($1, 11, '2026-12-24', $2, $3, 'ETB', 5, 0), ($1, 12, '2026-12-24', $2, $3, 'ETB', 0, 5)`, old, b.offices[0], b.cash)
		return err
	})
	for _, sql := range []string{`UPDATE ledger.line SET debit = debit + 1`, `DELETE FROM ledger.line`, `TRUNCATE ledger.line`, `UPDATE ledger.entry SET comment = 'x'`, `DELETE FROM ledger.entry`,
		`UPDATE ledger.customer_account SET balance = 1000000`, `DELETE FROM ledger.busy_amount`, `UPDATE ledger.account_total SET debit = 0`, `DELETE FROM ledger.reversal`,
		`INSERT INTO ledger.entry (change_id, kind, source, business_date, office_id, transaction_id) SELECT change_id, kind, source, business_date, office_id, '1' FROM ledger.entry LIMIT 1`} {
		refused(sql, "42501", func(tx pgx.Tx, _ uuid.UUID) error { _, err := tx.Exec(ctx, sql); return err })
	}
	// Not even the owner of the tables changes a booked line.
	for _, sql := range []string{`UPDATE ledger.line SET debit = debit + 1`, `DELETE FROM ledger.entry`} {
		if _, err := b.copy.db.Owner.Exec(ctx, sql); err == nil {
			t.Errorf("the owner may: %s", sql)
		}
	}
	b.booksFit()
}

// Payments at the same time, between the same accounts in both directions,
// lose nothing (A11.1). TEST_PAYMENTS sets how many; one million were made
// for the decision record.
func TestManyPaymentsAtOnce(t *testing.T) {
	t.Parallel()
	count, workers := 3000, 16
	if n, err := strconv.Atoi(os.Getenv("TEST_PAYMENTS")); err == nil {
		count = n
	}
	clients := min(20_000, 100+count/50)
	b := openBooks(t, 8, clients, 2)
	started := time.Now()
	stop := make(chan struct{})
	var counting, paying sync.WaitGroup
	counting.Go(func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(200 * time.Millisecond):
				if err := ledger.Count(ctx, b.in()); err != nil {
					t.Error(err)
				}
			}
		}
	})
	var mu sync.Mutex
	paid := 0
	next := make(chan int, 1000)
	for w := range workers {
		paying.Go(func() {
			r := rand.New(rand.NewPCG(uint64(w), 7))
			done := 0
			for n := range next {
				from, to := b.clients[r.IntN(clients)], b.clients[r.IntN(clients)]
				if n%10 == 0 { // some accounts are in many payments
					from, to = b.clients[r.IntN(5)], b.clients[r.IntN(5)]
				}
				if n%4 == 0 {
					to = b.business[r.IntN(2)]
				}
				if from == to {
					to = b.business[0]
				}
				switch err := b.pay(from, to, fmt.Sprintf("%d.%02d", r.IntN(30), 1+r.IntN(99))); {
				case err == nil:
					done++
				case !errors.Is(err, ledger.ErrNotEnough):
					t.Error(err)
				}
			}
			mu.Lock()
			paid += done
			mu.Unlock()
		})
	}
	for n := range count {
		next <- n
	}
	close(next)
	paying.Wait()
	took := time.Since(started)
	close(stop)
	counting.Wait()
	t.Logf("%d of %d payments in %s, %d a second", paid, count, took.Round(time.Millisecond), int64(paid)*1000/max(took.Milliseconds(), 1))
	if paid < count/2 {
		t.Errorf("only %d of %d payments were made", paid, count)
	}
	b.booksFit()
	var sum string
	if err := b.copy.db.App.QueryRow(ctx, `SELECT (sum(balance) + coalesce((SELECT sum(amount) FROM ledger.busy_amount), 0))::numeric(20, 2)::text FROM ledger.customer_account`).Scan(&sum); err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("%d.00", clients*1000); sum != want {
		t.Errorf("all clients together have %s, expected %s", sum, want)
	}
}
