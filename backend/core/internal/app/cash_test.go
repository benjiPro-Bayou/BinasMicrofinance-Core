package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/cash"
	"binascore.local/backend/core/internal/jobs"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/money"
)

// desks is a branch with a manager, a supervisor and two tellers. The
// supervisor checks the tellers, and the manager checks the supervisor.
type desks struct {
	books
	bole               string
	manager, boss      *tester
	abel, hana         tester
	window, second     string // drawers
	bank               string
	abelWorks, hanaWks string
}

func withCounter(t *testing.T, also ...func(*config.Config)) *desks {
	t.Helper()
	s, bole := withStaff(t, "2026-12-24", also...)
	x := &desks{books: books{tester: s}, bole: bole, window: newID(), second: newID(), abelWorks: newID(), hanaWks: newID(), bank: s.account("10200")}
	var err error
	if x.birr, err = money.NewCurrency("ETB", 2, money.HalfUp); err != nil {
		t.Fatal(err)
	}
	staff := func(name, role string) tester {
		_, code := s.newUser(name, object{"office_id": bole, "roles": []any{s.as(role, object{"office_id": bole})}})
		return s.begin(name, code)
	}
	manager, boss := staff("marta.manager", "Branch manager"), staff("samuel.boss", "Supervisor")
	manager.second, boss.second = nil, &manager
	x.manager, x.boss = &manager, &boss
	x.abel, x.hana = staff("abel.teller", "Teller"), staff("hana.teller", "Teller")
	x.abel.second, x.hana.second = &boss, &boss
	x.boss.put("/drawers/"+x.window, x.drawer("Window 1", "5000.00"), "")
	x.boss.put("/drawers/"+x.second, x.drawer("Window 2", "5000.00"), "")
	x.boss.put("/drawers/"+x.window+"/cashiers/"+x.abelWorks, x.works(x.abel), "")
	x.boss.put("/drawers/"+x.second+"/cashiers/"+x.hanaWks, x.works(x.hana), "")
	return x
}

func (x *desks) drawer(name, most string) object {
	return object{"version": 0, "office_id": x.bole, "name": name, "most": []any{object{"currency": "ETB", "most": most}}, "status": "active"}
}

func (x *desks) works(who tester) object {
	return object{"version": 0, "user_id": who.user.String(), "starts_on": "2026-12-01", "ends_on": "2027-01-31"}
}

// fill brings cash from the bank to the vault.
func (x *desks) fill(notes object) {
	x.t.Helper()
	x.boss.does("/offices/"+x.bole+"/vault/bank", object{"direction": "from_bank", "account_id": x.bank, "currency": "ETB", "notes": notes, "slip": "S-1"}, "")
}

// open opens the drawer of a teller with cash of the vault.
func (x *desks) open(who tester, drawer string, notes object, amount string) {
	x.t.Helper()
	who.does("/my-drawer/open", object{"drawer_id": drawer, "cash": []any{object{"currency": "ETB", "amount": amount}}}, "")
	x.take(who, notes)
}

func (x *desks) take(who tester, notes object) {
	x.t.Helper()
	for _, m := range who.read("/my-drawer")["moves"].([]any) {
		if m := m.(object); m["to_me"] == true {
			who.does("/cash-moves/"+m["id"].(string)+"/accept", object{"notes": notes}, "")
			return
		}
	}
	x.t.Error("no cash on its way")
}

func (x *desks) moves(who tester) []any { return who.read("/my-drawer")["moves"].([]any) }

func turnID(who tester) string {
	who.t.Helper()
	turn, open := who.read("/my-drawer")["turn"].(object)
	if !open {
		who.t.Fatal("no open drawer")
	}
	return turn["id"].(string)
}

// has gives the cash of the own drawer: amount, held, in, out, difference.
func has(who tester) string {
	who.t.Helper()
	list := who.read("/my-drawer")["turn"].(object)["cash"].([]any)
	if len(list) != 1 {
		return fmt.Sprint(len(list), " currencies")
	}
	c := list[0].(object)
	return fmt.Sprint(c["amount"], " ", c["held"], " ", c["in"], " ", c["out"], " ", c["difference"])
}

func (x *desks) vault() object {
	x.t.Helper()
	return x.boss.read("/offices/" + x.bole + "/vault")
}

func (x *desks) inVault() string {
	x.t.Helper()
	for _, c := range x.vault()["cash"].([]any) {
		if c := c.(object); c["currency"] == "ETB" {
			return fmt.Sprint(c["amount"], " ", c["held"], " ", c["with_drawers"], " ", c["books"])
		}
	}
	return ""
}

// pay is what a deposit or withdrawal will do: cash first, then the entry.
func (x *desks) pay(who tester, in bool, amount string) (paid cash.Paid, err error) {
	x.t.Helper()
	err = x.book(func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		c.Actor = change.Actor{Kind: change.User, ID: who.user}
		id := uuid.Must(uuid.NewV7())
		var err error
		if paid, err = cash.Pay(ctx, tx, c, cash.Payment{Amount: x.amount(amount), In: in, Source: "test.payment", SourceID: id, Reference: "R-1"}); err != nil {
			return err
		}
		mine, other := ledger.Line{Office: paid.Office, Account: paid.Account}, ledger.Line{Office: paid.Office, Account: uuid.MustParse(x.bank)}
		if in {
			mine.Debit, other.Credit = x.amount(amount), x.amount(amount)
		} else {
			mine.Credit, other.Debit = x.amount(amount), x.amount(amount)
		}
		_, err = ledger.Post(ctx, tx, c, ledger.Entry{Source: "test.payment", SourceID: id, Office: paid.Office, Lines: []ledger.Line{mine, other}})
		return err
	})
	return paid, err
}

func notesOf(expected string, notes object, reason string) object {
	c := object{"currency": "ETB", "expected": expected, "notes": notes}
	if reason != "" {
		c["reason"] = reason
	}
	return c
}

func same[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s: %v, expected %v", what, got, want)
	}
}

// A day at the counter, from the bank to the closed office (A3.1, A3.8, A3.10, A3.15).
func TestCashDay(t *testing.T) {
	t.Parallel()
	x := withCounter(t)
	x.fill(object{"200": 40, "100": 20})
	same(t, "vault", x.inVault(), "10000.00 0.00 0.00 10000.00")
	same(t, "books of the vault", x.balance("10100"), "ETB 10000.00")

	// One approval opens the drawer and sends the cash. It moves when it is counted.
	if d := x.abel.read("/my-drawer"); d["turn"] != nil || len(d["drawers"].([]any)) != 1 || d["day_closed"] != false {
		t.Errorf("before opening: %v", d)
	} else {
		same(t, "notes", fmt.Sprint(d["currencies"].([]any)[0].(object)["notes"]), "[200 100 50 10 5 1 0.50 0.25 0.10 0.05]")
	}
	x.abel.does("/my-drawer/open", object{"drawer_id": x.window, "cash": []any{object{"currency": "ETB", "amount": "3000.00", "note": "For the morning"}}}, "")
	same(t, "vault while the cash is on its way", x.inVault(), "10000.00 3000.00 0.00 10000.00")
	way := x.moves(x.abel)[0].(object)
	accept := "/cash-moves/" + way["id"].(string) + "/accept"
	x.abel.does(accept, object{"notes": object{"200": 14}}, "cash_not_same")
	x.abel.does(accept, object{"notes": object{"300": 10}}, "not_a_note")
	x.hana.does(accept, object{"notes": object{"200": 15}}, "not_your_cash")
	x.abel.does(accept, object{"notes": object{"200": 15}}, "")
	x.abel.does(accept, object{"notes": object{"200": 15}}, "move_over")
	same(t, "drawer", has(x.abel), "3000.00 0.00 3000.00 0.00 0.00")
	same(t, "vault", x.inVault(), "7000.00 0.00 3000.00 7000.00")
	same(t, "books of the tellers", x.balance("10110"), "ETB 3000.00")

	// Teller to teller: the other one must count it.
	x.open(x.hana, x.second, object{"200": 5}, "1000.00")
	if others := x.abel.read("/my-drawer")["others"].([]any); len(others) != 1 || others[0].(object)["name"] != "Window 2" {
		t.Errorf("others: %v", others)
	}
	x.abel.does("/my-drawer/give", object{"turn_id": turnID(x.hana), "currency": "ETB", "amount": "400.00"}, "")
	same(t, "drawer of the giver", has(x.abel), "3000.00 400.00 3000.00 0.00 0.00")
	x.take(x.hana, object{"200": 2})
	same(t, "drawer of the giver", has(x.abel), "2600.00 0.00 3000.00 400.00 0.00")
	same(t, "drawer of the taker", has(x.hana), "1400.00 0.00 1400.00 0.00 0.00")
	same(t, "books of the tellers", x.balance("10110"), "ETB 4000.00")

	// More cash, a return, payments, and a count on the way.
	x.abel.does("/my-drawer/ask", object{"currency": "ETB", "amount": "500.00"}, "")
	x.take(x.abel, object{"100": 5})
	x.abel.does("/my-drawer/return", object{"currency": "ETB", "notes": object{"200": 3}, "note": "Too much"}, "")
	if paid, err := x.pay(x.abel, true, "250.50"); err != nil || paid.Left.String() != "2750.50" || paid.Over || paid.Account.String() != x.account("10110") || paid.Office.String() != x.bole || paid.Turn.String() != turnID(x.abel) {
		t.Errorf("deposit: %+v %v", paid, err)
	}
	if paid, err := x.pay(x.abel, false, "750.00"); err != nil || paid.Left.String() != "2000.50" {
		t.Errorf("withdrawal: %+v %v", paid, err)
	}
	if look := x.abel.does("/my-drawer/count", object{"currency": "ETB", "notes": object{"200": 10}}, ""); look["difference"] != "-0.50" || look["expected"] != "2000.50" {
		t.Errorf("count: %v", look)
	}
	same(t, "drawer", has(x.abel), "2000.50 0.00 3750.50 1750.00 0.00")
	if lines := x.abel.items("/my-drawer/lines"); len(lines) != 6 || lines[0].(object)["reference"] != "R-1" || lines[0].(object)["after"] != "2000.50" {
		t.Errorf("lines: %v", lines)
	}
	if first := x.abel.read("/my-drawer/lines?limit=4"); len(first["items"].([]any)) != 4 || len(x.abel.items("/my-drawer/lines?limit=4&cursor="+first["next"].(string))) != 2 {
		t.Errorf("pages of lines: %v", first)
	}
	if n := len(x.abel.items("/my-drawer/moves")); n != 4 {
		t.Errorf("%d moves of the teller", n)
	}

	// A drawer with a difference closes with a reason and a second person.
	closing := object{"turn_id": turnID(x.abel), "counts": []any{notesOf("2000.50", object{"200": 10}, "")}}
	x.abel.does("/my-drawer/close", closing, "field_missing")
	x.abel.does("/my-drawer/close", with(closing, object{"counts": []any{}}), "count_missing")
	x.abel.does("/my-drawer/close", with(closing, object{"counts": []any{notesOf("1999.00", object{"200": 10}, "Coins")}}), "cash_changed")
	x.boss.does("/offices/"+x.bole+"/vault/close-day", object{"counts": []any{}}, "drawers_open")
	x.abel.does("/my-drawer/close", with(closing, object{"counts": []any{notesOf("2000.50", object{"200": 10}, "Coins given by mistake")}}), "")
	if x.abel.read("/my-drawer")["turn"] != nil {
		t.Error("the drawer is still open")
	}
	same(t, "shortage", x.balance("54500"), "ETB 0.50")
	x.hana.does("/my-drawer/close", object{"turn_id": turnID(x.hana), "counts": []any{notesOf("1400.00", object{"200": 7, "1": 2}, "Two birr too much")}}, "")
	same(t, "surplus", x.balance("41600"), "ETB 2.00")
	same(t, "tellers", x.balance("10110"), "ETB 0.00")
	same(t, "vault", x.inVault(), "9502.00 0.00 0.00 9502.00")

	// The vault is counted, and the day is over for this office.
	day := object{"counts": []any{notesOf("9502.00", object{"200": 47, "100": 1, "1": 2}, "")}}
	x.boss.does("/offices/"+x.bole+"/vault/close-day", object{"counts": []any{}}, "count_missing")
	x.boss.does("/offices/"+x.bole+"/vault/close-day", day, "")
	x.boss.does("/offices/"+x.bole+"/vault/close-day", day, "day_closed")
	x.abel.does("/my-drawer/open", object{"drawer_id": x.window, "cash": []any{}}, "day_closed")
	if v := x.vault(); v["day_closed"] != true || v["closed_by"] == nil || fmt.Sprint(v["open_drawers"]) != "0" {
		t.Errorf("vault: %v", v)
	}
	if x.abel.read("/my-drawer")["day_closed"] != true {
		t.Error("the teller does not see that the day is closed")
	}

	// Start, in and out give what was counted, or the difference shows.
	period := "from=2026-12-24&until=2026-12-24"
	rows := map[string]object{}
	for _, r := range x.boss.items("/offices/" + x.bole + "/cash-book?currency=ETB&" + period) {
		rows[r.(object)["place"].(string)] = r.(object)
	}
	for place, want := range map[string]string{"Window 1": "0.00 3750.50 1750.00 -0.50 2000.00 0.00 2000.00", "Window 2": "0.00 1400.00 0.00 2.00 1402.00 0.00 1402.00", "Vault": "0.00 14002.00 4500.00 0.00 0.00 9502.00 9502.00"} {
		r := rows[place]
		same(t, place, fmt.Sprint(r["start"], " ", r["in"], " ", r["out"], " ", r["difference"], " ", r["returned"], " ", r["end"], " ", r["counted"]), want)
	}
	if n := len(x.boss.items("/offices/" + x.bole + "/cash-counts?" + period)); n != 4 {
		t.Errorf("%d counts", n)
	}
	if wrong := x.boss.items("/offices/" + x.bole + "/cash-counts?only_wrong=true&" + period); len(wrong) != 2 || wrong[1].(object)["reason"] != "Coins given by mistake" || fmt.Sprint(wrong[1].(object)["notes"].(object)["200"]) != "10" {
		t.Errorf("wrong counts: %v", wrong)
	}
	if n := len(x.boss.items("/offices/" + x.bole + "/cash-moves")); n != 8 {
		t.Errorf("%d moves of the office", n)
	}
	if n := len(x.boss.items("/drawers/" + x.window + "/lines")); n != 8 {
		t.Errorf("%d lines of the drawer", n)
	}
	x.booksFit()
}

// What is refused, and who may do what.
func TestCashRules(t *testing.T) {
	t.Parallel()
	x := withCounter(t)
	vaultPath := "/offices/" + x.bole + "/vault"
	bank := object{"direction": "from_bank", "account_id": x.bank, "currency": "ETB", "notes": object{"100": 80}}
	x.boss.does(vaultPath+"/bank", with(bank, object{"account_id": x.account("10100")}), "not_found")
	x.boss.does(vaultPath+"/bank", with(bank, object{"notes": object{}}), "field_missing")
	x.boss.does(vaultPath+"/bank", with(bank, object{"direction": "to_bank"}), "vault_not_enough")
	x.boss.does(vaultPath+"/bank", bank, "")
	x.boss.does(vaultPath+"/bank", with(bank, object{"direction": "to_bank", "notes": object{"100": 10}}), "")
	same(t, "vault", x.inVault(), "7000.00 0.00 0.00 7000.00")

	// Without an open drawer nothing works.
	x.abel.does("/my-drawer/ask", object{"currency": "ETB", "amount": "5.00"}, "no_open_drawer")
	x.abel.does("/my-drawer/return", object{"currency": "ETB", "notes": object{"5": 1}}, "no_open_drawer")
	x.abel.does("/my-drawer/count", object{"currency": "ETB", "notes": object{"5": 1}}, "no_open_drawer")
	if _, err := x.pay(x.abel, true, "5.00"); !errors.Is(err, cash.ErrNoDrawer) {
		t.Errorf("payment without a drawer: %v", err)
	}
	if n := len(x.abel.items("/my-drawer/lines")); n != 0 {
		t.Errorf("%d lines", n)
	}

	// One open drawer for one person, and one person at a drawer.
	open := func(drawer string, cash ...any) object {
		return object{"drawer_id": drawer, "cash": append([]any{}, cash...)}
	}
	five := object{"currency": "ETB", "amount": "5.00"}
	x.abel.does("/my-drawer/open", open(x.second), "not_your_drawer")
	x.abel.does("/my-drawer/open", open(newID()), "not_your_drawer")
	x.abel.does("/my-drawer/open", open(x.window, five, five), "used_twice")
	x.abel.does("/my-drawer/open", open(x.window, object{"currency": "ETB", "amount": "5000.05"}), "above_drawer_limit")
	x.abel.does("/my-drawer/open", open(x.window, object{"currency": "ETB", "amount": "1.03"}), "cash_step")
	x.boss.put("/drawers/"+x.second+"/cashiers/"+newID(), x.works(x.abel), "")
	x.open(x.abel, x.window, object{"100": 40}, "4000.00")
	x.abel.does("/my-drawer/open", open(x.second), "drawer_open_already")
	x.boss.put("/drawers/"+x.window+"/cashiers/"+newID(), x.works(x.hana), "")
	x.hana.does("/my-drawer/open", open(x.window), "drawer_in_use")
	x.hana.does("/my-drawer/open", open(x.second), "")

	// The most cash in a drawer: nobody sends more, and a payment above warns.
	x.abel.does("/my-drawer/ask", object{"currency": "ETB", "amount": "1100.00"}, "above_drawer_limit")
	x.boss.does(vaultPath+"/give", object{"turn_id": turnID(x.abel), "currency": "ETB", "amount": "1100.00"}, "above_drawer_limit")
	x.hana.does("/my-drawer/ask", object{"currency": "ETB", "amount": "3500.00"}, "vault_not_enough")
	if paid, err := x.pay(x.abel, true, "1000.05"); err != nil || !paid.Over {
		t.Errorf("above the limit: %+v %v", paid, err)
	}
	if c := x.abel.read("/my-drawer")["turn"].(object)["cash"].([]any)[0].(object); c["over"] != true || c["most"] != "5000.00" {
		t.Errorf("the warning: %v", c)
	}

	// Cash that is on its way cannot be used twice.
	give := object{"turn_id": turnID(x.hana), "currency": "ETB", "amount": "4900.00"}
	x.abel.does("/my-drawer/give", with(give, object{"turn_id": turnID(x.abel)}), "own_drawer")
	x.abel.does("/my-drawer/give", with(give, object{"turn_id": newID()}), "drawer_not_open")
	x.abel.does("/my-drawer/give", give, "")
	x.abel.does("/my-drawer/give", with(give, object{"amount": "1000.00"}), "above_drawer_limit")
	if _, err := x.pay(x.abel, false, "200.00"); !errors.Is(err, cash.ErrDrawerLess) {
		t.Errorf("promised cash was paid out: %v", err)
	}
	x.abel.does("/my-drawer/return", object{"currency": "ETB", "notes": object{"100": 2}}, "drawer_not_enough")
	x.abel.does("/my-drawer/close", object{"turn_id": turnID(x.abel), "counts": []any{}}, "cash_on_the_way")
	way := x.moves(x.hana)[0].(object)
	x.hana.does("/cash-moves/"+way["id"].(string)+"/refuse", object{"reason": "Two notes are missing"}, "")
	x.hana.does("/cash-moves/"+way["id"].(string)+"/refuse", object{"reason": "Again"}, "move_over")
	x.hana.does("/cash-moves/"+newID()+"/refuse", object{"reason": "Again"}, "not_found")
	same(t, "nothing moved", has(x.abel), "5000.05 0.00 5000.05 0.00 0.00")

	// Two payments at the same time never use the same money.
	var group sync.WaitGroup
	results := make([]error, 8)
	for n := range results {
		group.Go(func() { _, results[n] = x.pay(x.abel, false, "1500.00") })
	}
	group.Wait()
	good := 0
	for _, err := range results {
		if err == nil {
			good++
		} else if !errors.Is(err, cash.ErrDrawerLess) {
			t.Errorf("payment: %v", err)
		}
	}
	same(t, "payments", good, 3)
	same(t, "drawer", has(x.abel), "500.05 0.00 5000.05 4500.00 0.00")

	// The supervisor closes for somebody else. What was on its way stays.
	x.boss.does(vaultPath+"/give", object{"turn_id": turnID(x.abel), "currency": "ETB", "amount": "300.00", "note": "Small notes"}, "")
	closing := object{"turn_id": turnID(x.abel), "counts": []any{notesOf("500.05", object{"100": 5, "0.05": 1}, "")}}
	x.boss.does("/drawers/"+x.second+"/close", closing, "drawer_not_open")
	x.boss.does("/drawers/"+newID()+"/close", closing, "not_found")
	x.boss.does("/drawers/"+x.window+"/close", closing, "")
	x.boss.does("/drawers/"+x.window+"/close", closing, "drawer_not_open")
	same(t, "vault", x.inVault(), "3500.05 0.00 0.00 3500.05")
	if _, err := x.pay(x.abel, true, "5.00"); !errors.Is(err, cash.ErrNoDrawer) {
		t.Errorf("payment after closing: %v", err)
	}

	// The vault is counted on its own too.
	x.boss.does(vaultPath+"/count", notesOf("3500.05", object{"100": 35}, ""), "field_missing")
	x.boss.does(vaultPath+"/count", notesOf("3500.05", object{"100": 35}, "A coin is lost"), "")
	same(t, "vault", x.inVault(), "3500.00 0.00 0.00 3500.00")

	// A request that waits is tried again when it is approved.
	first := x.hana.waits("POST", "/my-drawer/ask", object{"currency": "ETB", "amount": "3000.00"})
	second := x.boss.waits("POST", vaultPath+"/bank", with(bank, object{"direction": "to_bank", "notes": object{"100": 30}}))
	x.manager.says(second, "approve", "", 200, "approved")
	x.boss.says(first, "approve", "", 409, "vault_not_enough")

	// Rights: a teller sees only the own drawer, and nobody checks the own work.
	x.abel.refused(vaultPath, "not_allowed")
	x.abel.refused("/offices/"+x.bole+"/drawers", "not_allowed")
	x.boss.refused("/offices/"+x.top()+"/vault", "outside_office")
	x.boss.refused("/offices/"+x.top()+"/drawers", "outside_office")
	x.boss.ask("GET", "/offices/"+x.bole+"/cash-counts?from=2026-01-01&until=2026-12-24", nil, "too_many_days")
	x.boss.ask("GET", "/offices/"+x.bole+"/cash-book?currency=ETB&from=2026-12-24&until=2026-12-23", nil, "date_order")
	x.booksFit()
}

func TestDrawersAndCashiers(t *testing.T) {
	t.Parallel()
	x := withCounter(t)
	form := with(x.drawer("Window 1", "9000.00"), object{"note": "Next to the door"})
	x.boss.put("/drawers/"+newID(), form, "name_used")
	x.boss.put("/drawers/"+newID(), with(form, object{"name": "Window 3", "office_id": x.top()}), "outside_office")
	x.boss.put("/drawers/"+newID(), with(form, object{"name": "Window 3", "most": []any{object{"currency": "ETB", "most": "0.00"}}}), "amount_wrong")
	x.boss.put("/drawers/"+newID(), with(form, object{"name": "Window 3", "most": []any{object{"currency": "XYZ", "most": "5.00"}}}), "currency_not_active")
	x.boss.put("/drawers/"+x.window, form, "changed_meanwhile")
	x.boss.put("/drawers/"+x.window, with(form, object{"version": 1}), "")
	d := x.boss.read("/drawers/" + x.window)
	if d["note"] != "Next to the door" || fmt.Sprint(d["version"]) != "2" || d["most"].([]any)[0].(object)["most"] != "9000.00" || len(d["cashiers"].([]any)) != 1 {
		t.Errorf("drawer: %v", d)
	}

	works := x.works(x.abel)
	x.boss.put("/drawers/"+x.window+"/cashiers/"+newID(), works, "cashier_twice")
	x.boss.put("/drawers/"+x.window+"/cashiers/"+newID(), with(works, object{"starts_on": "2026-01-01", "ends_on": "2026-01-31"}), "date_past")
	x.boss.put("/drawers/"+x.window+"/cashiers/"+newID(), with(works, object{"starts_on": "2027-03-01", "ends_on": "2027-02-01"}), "date_order")
	x.boss.put("/drawers/"+x.window+"/cashiers/"+newID(), with(works, object{"user_id": newID()}), "not_active")
	x.boss.put("/drawers/"+newID()+"/cashiers/"+newID(), works, "not_found")
	x.boss.put("/drawers/"+x.window+"/cashiers/"+x.abelWorks, with(x.works(x.hana), object{"version": 1}), "stays")
	// The last day is set earlier: from the next day on the drawer is not theirs.
	x.boss.put("/drawers/"+x.window+"/cashiers/"+x.abelWorks, with(works, object{"version": 1, "ends_on": "2026-12-23"}), "")
	x.abel.does("/my-drawer/open", object{"drawer_id": x.window, "cash": []any{}}, "not_your_drawer")

	list := x.boss.items("/offices/" + x.bole + "/drawers")
	if len(list) != 2 || len(list[0].(object)["cashiers"].([]any)) != 0 || len(list[1].(object)["cashiers"].([]any)) != 1 {
		t.Errorf("drawers: %v", list)
	}
	if found := x.boss.items("/offices/" + x.bole + "/cashier-choices?search=hana"); len(found) != 1 || found[0].(object)["id"] != x.hana.user.String() {
		t.Errorf("choices: %v", found)
	}

	x.hana.does("/my-drawer/open", object{"drawer_id": x.second, "cash": []any{}}, "")
	x.boss.put("/drawers/"+x.second, with(x.drawer("Window 2", "5000.00"), object{"version": 1, "status": "disabled"}), "drawer_in_use")
	x.hana.does("/my-drawer/close", object{"turn_id": turnID(x.hana), "counts": []any{}}, "")
	x.boss.put("/drawers/"+x.second, with(x.drawer("Window 2", "5000.00"), object{"version": 1, "status": "disabled"}), "")
	x.hana.does("/my-drawer/open", object{"drawer_id": x.second, "cash": []any{}}, "drawer_disabled")
	x.boss.put("/drawers/"+x.second+"/cashiers/"+newID(), x.works(x.abel), "drawer_disabled")
}

// The day of the institution does not end while a drawer is open.
func TestDayEndWaitsForDrawers(t *testing.T) {
	t.Parallel()
	x := withCounter(t)
	x.fill(object{"100": 10})
	x.open(x.abel, x.window, object{"100": 5}, "500.00")
	e := x.engine("2026-12-24T21:31:00Z", jobs.Step{})
	x.app.jobs = e
	pool := x.in().Pool
	for range 4 {
		if err := e.Work(ctx, pool); err != nil {
			t.Fatal(err)
		}
	}
	last := x.job("day_end")["last_run"].(object)
	if x.businessDate() != "2026-12-24" || last["state"] != "failed" || !strings.Contains(fmt.Sprint(last["error"]), "Bole Window 1") {
		t.Errorf("%s %v", x.businessDate(), last)
	}
	x.abel.does("/my-drawer/close", object{"turn_id": turnID(x.abel), "counts": []any{notesOf("500.00", object{"100": 5}, "")}}, "")
	failed := ""
	for _, s := range x.read("/job-runs/" + last["id"].(string))["steps"].([]any) {
		for _, p := range s.(object)["parts"].([]any) {
			if p := p.(object); p["state"] == "failed" {
				failed = p["id"].(string)
			}
		}
	}
	x.does("/job-parts/"+failed+"/again", nil, "")
	if err := e.Work(ctx, pool); err != nil {
		t.Fatal(err)
	}
	same(t, "business date", x.businessDate(), "2026-12-25")
	x.abel.does("/my-drawer/open", object{"drawer_id": x.window, "cash": []any{}}, "")
}
