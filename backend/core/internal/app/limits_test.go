package app

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/config"
)

// limited is an institution with two districts, and a counter that pays cash
// out at the branch in at.
type limited struct {
	tester
	east, bole, piassa, west, merkato string
	at                                *string
	product                           string
}

func withLimits(t testing.TB, also ...func(*config.Config)) limited {
	t.Helper()
	s := withMessages(t, "2026-12-22", true, append(also, func(c *config.Config) { withReports(t, c); keepFiles(t, &c.Institutions[0]) })...)
	testSenders(s)
	bole := s.branchForClients()
	l := limited{tester: s, bole: bole, at: new(string)}
	l.east = s.items("/offices?search=East")[0].(object)["id"].(string)
	l.piassa = s.office("Piassa", "PI", "Branch", l.east)
	l.west = s.office("West district", "DW", "District", s.top())
	l.merkato = s.office("Merkato", "ME", "Branch", l.west)
	*l.at = bole
	drawer := uuid.MustParse(s.account("10100"))
	s.app.accounts.Cash = func(_ context.Context, _ pgx.Tx, _ change.Record, p *accounts.Payment) (uuid.UUID, error) {
		p.Office = uuid.MustParse(*l.at)
		return drawer, nil
	}
	s.noLevelAmounts()
	l.product = s.savingsProduct("Plain savings", object{"rate": "0"})
	return l
}

// noLevelAmounts lets every client take out what the other limits allow.
func (s tester) noLevelAmounts() {
	s.t.Helper()
	rules := s.read("/client-rules")
	for _, l := range rules["levels"].([]any) {
		delete(l.(object), "most_a_day")
		delete(l.(object), "most")
	}
	s.put("/client-rules", rules, "")
}

func (s limited) cash() string { return s.item("/payment-types", "Cash") }

// saver is a client with money.
func (s limited) saver(office, name, amount string) (client, account string) {
	s.t.Helper()
	client = s.people(office, name)[0].(string)
	account = s.opens(client, s.product, nil, "")
	s.deposits(account, amount, nil, "")
	return client, account
}

// takes takes cash out at a branch.
func (s limited) takes(account, office, amount, expected string) object {
	s.t.Helper()
	*s.at = office
	return s.withdraws(account, amount, object{"payment_type_id": s.cash()}, expected)
}

func (s limited) could(client, office string) string {
	s.t.Helper()
	a := s.read("/clients/" + client + "/limits?cash=true&office=" + office)
	return words(a["most"], a["by"])
}

// filled leaves out what is nothing.
func filled(o object) object {
	maps.DeleteFunc(o, func(_ string, v any) bool { return v == nil })
	return o
}

func limit(office string, more object) object {
	return filled(with(object{"offices": []string{office}, "kind": "clients_of", "currency": "ETB", "transfers": false, "hours": "all", "temporary": false, "reason": "security",
		"starts_now": true, "review_on": "2027-06-30", "tell_clients": false, "tell_branch": false}, more))
}

func (s tester) limits(form object, expected string) string {
	s.t.Helper()
	id := newID()
	s.put("/office-limits/"+id, form, expected)
	return id
}

func soon(d time.Duration) string { return time.Now().Add(d).UTC().Format(time.RFC3339Nano) }

func TestLimitsOfOffices(t *testing.T) {
	t.Parallel()
	s := withLimits(t)
	marta, savings := s.saver(s.bole, "Marta", "500000")
	hana, other := s.saver(s.merkato, "Hana", "500000")
	s.expect("without a limit", s.could(marta, s.bole), "<nil> <nil>")

	// What a limit needs.
	s.limits(limit(s.east, nil), "field_missing")
	s.limits(limit(s.east, object{"each": "0"}), "field_wrong")
	s.limits(limit(s.east, object{"each": "60000", "client_day": "50000"}), "order_wrong")
	s.limits(limit(s.east, object{"each": "100", "review_on": nil}), "field_missing")
	s.limits(limit(s.east, object{"each": "100", "review_on": "2026-12-22"}), "date_past")
	s.limits(limit(s.east, object{"each": "100", "reason": "other"}), "field_missing")
	s.limits(limit(s.east, object{"each": "100", "temporary": true}), "field_missing")
	s.limits(limit(s.east, object{"each": "100", "temporary": true, "ends_at": soon(-time.Hour)}), "date_order")

	// A district limit counts in every branch of it, for its clients anywhere.
	district := s.limits(limit(s.east, object{"client_day": "50000", "transfers": true}), "")
	s.takes(savings, s.bole, "30000", "")
	s.takes(savings, s.merkato, "20000.01", "above_limit")
	s.expect("what is left", s.could(marta, s.merkato), "20000.00 Clients of East district, one client in a day")
	s.takes(other, s.merkato, "60000", "")
	s.expect("no change for the west", s.could(hana, s.bole), "<nil> <nil>")
	to := s.opens(marta, s.product, nil, "")
	s.does("/accounts/"+savings+"/transfers", object{"to_id": other, "amount": "20001"}, "above_limit")
	s.does("/accounts/"+savings+"/transfers", object{"to_id": to, "amount": "20001"}, "") // it stays with the client
	booked := s.does("/accounts/"+savings+"/transfers", object{"to_id": other, "amount": "15000"}, "")
	s.expect("after a transfer", s.could(marta, s.bole), "5000.00 Clients of East district, one client in a day")
	s.does("/account-entries/"+booked["entry_id"].(string)+"/undoing", object{"reason": "The wrong account"}, "")
	s.expect("after it was undone", s.could(marta, s.bole), "20000.00 Clients of East district, one client in a day")

	// A lower office is only stricter, and a temporary limit is lower.
	s.limits(limit(s.bole, object{"client_day": "50001", "transfers": true}), "above_higher_office")
	branch := s.limits(limit(s.bole, object{"client_day": "45000", "transfers": true}), "")
	s.limits(limit(s.bole, object{"client_day": "40000", "transfers": true}), "has_limit")
	temporary := object{"client_day": "45000", "transfers": true, "temporary": true, "review_on": nil, "ends_at": soon(time.Hour)}
	s.limits(limit(s.bole, temporary), "not_lower")
	short := s.limits(limit(s.bole, with(temporary, object{"client_day": "35000"})), "")
	s.expect("the lowest one decides", s.could(marta, s.bole), "5000.00 Clients of Bole, one client in a day")
	lines := s.read("/clients/" + marta + "/limits?cash=true")["lines"].([]any)
	s.expect("every limit", texts(lines, "set"), "50000.00, 45000.00, 35000.00")
	if x := s.read("/clients/" + marta + "/limits?cash=true&amount=5000.01"); words(x["fits"], x["possible"]) != "false true" {
		t.Errorf("trying an amount: %v", x)
	}
	s.put("/office-limits/"+short+"/end", object{"version": 1, "reason": " "}, "field_missing")
	s.put("/office-limits/"+short+"/end", object{"version": 2, "reason": "The road is open"}, "changed_meanwhile")
	s.put("/office-limits/"+short+"/end", object{"version": 1, "reason": "The road is open"}, "")
	s.put("/office-limits/"+short+"/end", object{"version": 2, "reason": "Again"}, "over_already")
	s.expect("the standing one works again", s.could(marta, s.bole), "15000.00 Clients of Bole, one client in a day")

	// It ends by itself, in its minute.
	s.limits(limit(s.bole, with(temporary, object{"client_day": "31000", "ends_at": soon(4 * time.Second)})), "")
	s.expect("for a few seconds", s.could(marta, s.bole), "1000.00 Clients of Bole, one client in a day")
	s.limits(limit(s.bole, with(temporary, object{"client_day": "30500", "starts_now": false, "starts_at": soon(4 * time.Second), "ends_at": soon(8 * time.Second)})), "")
	time.Sleep(5 * time.Second)
	s.expect("the second one began", s.could(marta, s.bole), "500.00 Clients of Bole, one client in a day")
	time.Sleep(4 * time.Second)
	s.expect("both are over", s.could(marta, s.bole), "15000.00 Clients of Bole, one client in a day")

	// A new one takes the place of an old one.
	s.limits(limit(s.bole, object{"client_day": "48000", "transfers": true, "replaces_id": branch}), "")
	s.expect("the new one", s.could(marta, s.bole), "18000.00 Clients of Bole, one client in a day")
	if x := s.read("/office-limits/" + branch); words(x["state"], x["end_reason"]) != "ended A new limit took its place" {
		t.Errorf("the old one: %v", x)
	}

	// Cash of a branch: what Bole pays out, also to clients of others.
	s.limits(limit(s.bole, object{"kind": "cash_at", "each": "25000", "office_day": "70000"}), "")
	s.limits(limit(s.bole, object{"kind": "cash_at", "each": "25000", "transfers": true}), "field_wrong")
	s.expect("a client of Merkato at Bole", s.could(hana, s.bole), "25000.00 Cash at Bole, one withdrawal")
	s.takes(other, s.bole, "25000.01", "above_limit")
	s.takes(other, s.bole, "25000", "")
	s.expect("what Bole has left", s.could(hana, s.bole), "15000.00 Cash at Bole, whole branch in a day")
	s.expect("Merkato pays more", s.could(hana, s.merkato), "<nil> <nil>")

	// Only outside working hours, and only in one channel.
	s.limits(limit(s.merkato, object{"each": "10", "hours": "outside"}), "")
	s.limits(limit(s.merkato, object{"each": "20", "channels": []string{"app"}}), "")
	open := s.could(hana, s.merkato)
	if open != "<nil> <nil>" && open != "10.00 Clients of Merkato, one withdrawal" {
		t.Errorf("outside working hours: %s", open)
	}

	// The list, and what was stopped.
	list := s.items("/office-limits?state=ended")
	if len(list) != 4 {
		t.Errorf("%d limits ended", len(list))
	}
	x := s.read("/office-limits/" + district)
	made := x["made"].(object)
	if words(x["stopped"], len(made["approved_by"].([]any))) != "2 1" || made["asked_by"] == made["approved_by"].([]any)[0] || made["request_id"] == nil {
		t.Errorf("the district limit: %v", x)
	}
	stopped := s.items("/stopped-payments?by=" + district + "")
	if len(stopped) != 2 {
		t.Errorf("stopped payments: %v", stopped)
	}
	if x := stopped[0].(object); words(x["amount"], x["possible"], x["client"].(object)["id"], x["cash"], x["channel"]) != words("20001.00", "20000.00", marta, false, "teller") || x["staff"] == nil {
		t.Errorf("a stopped payment: %v", x)
	}
	numbers := s.read("/office-limits/numbers")
	if words(numbers["limits"], numbers["offices"], numbers["stopped_today"]) != "5 3 3" {
		t.Errorf("numbers: %v", numbers)
	}
	check := s.ask("POST", "/office-limits/check", limit(s.west, object{"client_day": "50000"}), "")
	if words(check["branches"], check["withdrawals"], check["clients"]) != "1 2 1" {
		t.Errorf("what it would have stopped: %v", check)
	}
	try := s.ask("POST", "/limit-trial", object{"home_id": s.bole, "kind": "person", "currency": "ETB", "cash": true, "channel": "teller", "amount": "3000", "taken": "46000"}, "")
	if words(try["most"], try["fits"], try["by"]) != "2000.00 false Clients of Bole, one client in a day" {
		t.Errorf("trying without a client: %v", try)
	}
	s.balanced()
	for _, sql := range []string{`DELETE FROM limits.office_limit`, `DELETE FROM limits.stopped`, `UPDATE limits.stopped SET amount = 1`, `UPDATE limits.office_limit SET client_day = 1000000`} {
		if _, err := s.copy.db.App.Exec(ctx, sql); err == nil {
			t.Errorf("%s was possible", sql)
		}
	}
}

func TestTwoWithdrawalsAtOnce(t *testing.T) {
	t.Parallel()
	s := withLimits(t)
	_, first := s.saver(s.bole, "Marta", "500000")
	_, second := s.saver(s.bole, "Yonas", "500000")
	s.limits(limit(s.bole, object{"client_day": "50000"}), "")
	s.limits(limit(s.bole, object{"kind": "cash_at", "office_day": "60000"}), "")
	cash := s.cash()
	try := func(accounts ...string) (done int) {
		var both sync.WaitGroup
		results, requests := make([]int, len(accounts)), make([]string, len(accounts))
		for n, account := range accounts {
			requests[n] = s.alone().waits("POST", "/accounts/"+account+"/withdrawals", object{"amount": "30000", "payment_type_id": cash})
		}
		for n, request := range requests {
			both.Go(func() { results[n], _ = s.second.answer(request, "approve", "") })
		}
		both.Wait()
		for _, code := range results {
			if code == 200 {
				done++
			}
		}
		return done
	}
	if n := try(first, first, first); n != 1 {
		t.Errorf("one client took money out %d times", n)
	}
	if n := try(second, second, second); n != 1 {
		t.Errorf("the branch paid %d times more", n)
	}
	s.balanced()
}

func (s tester) national(more object, expected string) {
	s.t.Helper()
	s.put("/national-limits/"+newID(), with(object{"person_day": "200000", "person_month": "1000000", "company_day": "300000", "company_month": "2000000", "directive": "FIS/03/2020", "starts_on": "2026-12-22", "files": []any{}}, more), expected)
}

func (s tester) permit(client string, more object, expected string) string {
	s.t.Helper()
	id := newID()
	s.put("/special-limits/"+id, with(object{"client_id": client, "reason": "tax_payer", "permit_number": "NBE/77", "permit_on": "2026-12-01", "last_on": "2026-12-24", "day": "800000", "month": "3000000",
		"files": []any{s.upload("permit.png", picture(), "")}}, more), expected)
	return id
}

func TestPermitsAndExceptions(t *testing.T) {
	t.Parallel()
	s := withLimits(t)
	marta, savings := s.saver(s.bole, "Marta", "5000000")
	yonas, other := s.saver(s.bole, "Yonas", "5000000")

	s.national(object{"person_month": "100"}, "order_wrong")
	s.national(object{"starts_on": "2026-12-21"}, "date_past")
	s.national(nil, "")
	s.national(nil, "day_used")
	directive := s.upload("letter.png", picture(), "")
	s.national(object{"person_day": "250000", "starts_on": "2027-01-01", "files": []any{directive}}, "")
	for _, item := range s.items("/national-limits") {
		one := item.(object)
		code, _ := s.file("GET", "/national-limits/"+one["id"].(string)+"/files/"+directive, "")
		if has := len(one["files"].([]any)) == 1; has != (code == 200) {
			t.Errorf("the letter of the limits from %v: %d", one["starts_on"], code)
		}
	}
	s.limits(limit(s.bole, object{"each": "200000.01"}), "above_national")
	s.limits(limit(s.bole, object{"client_day": "100000"}), "")
	s.takes(other, s.bole, "100000.01", "above_limit")

	// The permit: with its paper, its number and its last day, and approved at
	// head office.
	s.permit(marta, object{"files": []any{}}, "field_wrong")
	s.permit(marta, object{"permit_number": " "}, "field_missing")
	s.permit(marta, object{"last_on": "2026-12-21"}, "date_past")
	s.permit(marta, object{"month": "10"}, "order_wrong")
	officer, manager, _ := s.staffOf(s.bole, "bole")
	form := object{"client_id": marta, "reason": "tax_payer", "permit_number": "NBE/77", "permit_on": "2026-12-01", "last_on": "2026-12-24", "day": "800000", "month": "3000000",
		"files": []any{officer.upload("permit.png", picture(), "")}}
	id := newID()
	request := officer.alone().waits("PUT", "/special-limits/"+id, form)
	s.expect("before the yes", s.could(marta, s.bole), "100000.00 Clients of Bole, one client in a day")
	manager.says(request, "approve", "", 403, "not_allowed")
	officer.says(request, "approve", "", 409, "own_request")
	s.says(request, "approve", "", 200, "approved")
	s.permit(marta, nil, "permit_used")
	s.takes(savings, s.merkato, "600000", "")
	s.takes(savings, s.bole, "200001", "above_limit")
	s.takes(other, s.bole, "600000", "above_limit")
	x := s.read("/clients/" + marta + "/limits?cash=true")
	if words(x["most"], x["special"].(object)["permit_number"]) != "200000.00 NBE/77" {
		t.Errorf("with a permit: %v", x)
	}
	paper := x["special"].(object)["files"].([]any)[0].(object)["id"].(string)
	if code, _ := manager.file("GET", "/special-limits/"+id+"/files/"+paper, ""); code != 200 {
		t.Errorf("reading the permit: %d", code)
	}

	// A temporary limit counts for this client too, and so does a block.
	short := s.limits(limit(s.bole, object{"client_day": "90000", "temporary": true, "review_on": nil, "ends_at": soon(time.Hour)}), "")
	s.expect("a temporary limit", s.could(marta, s.bole), "0.00 Clients of Bole, one client in a day")
	s.put("/office-limits/"+short+"/end", object{"version": 1, "reason": "Over"}, "")
	s.expect("the permit again", s.could(marta, s.bole), "200000.00 Special limit until 24 Dec 2026, one client in a day")

	// Stopping works at once. When the second person says no, it counts again.
	stops := func() (request string) {
		t.Helper()
		version := s.items("/special-limits?client=" + marta)[0].(object)["version"]
		if code, a := s.alone().sendOnly("PUT", "/special-limits/"+id+"/stop", object{"version": version, "reason": "The permit is false"}, uuid.Must(uuid.NewV7())); code != 200 {
			t.Fatalf("stopping: %d %v", code, a)
		}
		s.expect("stopped at once", s.could(marta, s.bole), "0.00 Clients of Bole, one client in a day")
		return s.second.items("/requests?list=to_check")[0].(object)["id"].(string)
	}
	s.second.says(stops(), "reject", "The permit is fine", 200, "rejected")
	s.expect("not confirmed", s.could(marta, s.bole), "200000.00 Special limit until 24 Dec 2026, one client in a day")

	// An exception works once, on its day, and after a yes of a higher office.
	once := object{"client_id": yonas, "currency": "ETB", "amount": "150000", "on": "2026-12-22", "reason": "hospital", "files": []any{}}
	exception := func(more object, expected string) {
		t.Helper()
		s.put("/limit-exceptions/"+newID(), with(once, more), expected)
	}
	exception(object{"amount": "200001"}, "above_national")
	exception(object{"on": "2026-12-21"}, "not_in_30_days")
	exception(object{"reason": "other"}, "field_missing")
	_, code := s.newUser("district.east", object{"office_id": s.east, "roles": []any{s.as("District manager", object{"office_id": s.east})}})
	district := s.begin("district.east", code)
	request = manager.alone().waits("PUT", "/limit-exceptions/"+newID(), with(once, object{"files": []any{manager.upload("letter.png", picture(), "")}}))
	s.takes(other, s.bole, "150000", "above_limit")
	district.says(request, "approve", "", 200, "approved")
	granted := s.items("/limit-exceptions?client=" + yonas)[0].(object)
	letter := granted["files"].([]any)[0].(object)["id"].(string)
	if code, _ := manager.file("GET", "/limit-exceptions/"+granted["id"].(string)+"/files/"+letter, ""); code != 200 {
		t.Errorf("reading the letter: %d", code)
	}
	exception(object{"on": "2026-12-23", "amount": "120000"}, "")
	s.takes(other, s.bole, "150001", "above_limit")
	s.takes(other, s.bole, "50000", "") // this one needs no exception
	s.expect("still there", words(s.read("/clients/" + yonas + "/limits?cash=true")["exception"]), "150000.00")
	s.takes(other, s.bole, "150000", "")
	s.expect("used up", s.could(yonas, s.bole), "0.00 Clients of Bole, one client in a day")
	s.expect("the exceptions", texts(s.items("/limit-exceptions?client="+yonas), "status"), "open, used")

	// The report of the National Bank: everything above the limit, with the permit.
	week := object{"currency": "ETB", "from": "2026-12-16", "to": "2026-12-22"}
	number := words(s.client(marta)["client"].(object)["number"])
	s.expects("Cash above the National Bank limit", week, "2026-12-22 | Bole | Merkato | "+number+" | Marta Of Marta | 600000.00 | 600000.00 | 600000.00 | NBE/77 | 2026-12-24 | FIS/03/2020 | 000322122600003\n- | - | - | - | - | 600000.00 | - | - | - | - | - | -")

	// The permit is over the day after its last day. Before, both hear of it.
	if err := s.app.remindLimits(ctx, s.in()); err != nil {
		t.Fatal(err)
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM messages.outgoing WHERE kind = 'limits.permit_ends'`); n != 1 {
		t.Errorf("%d messages to the client about the permit", n)
	}
	if got := officer.notices(); !strings.Contains(got, "A special limit ends") {
		t.Errorf("what the branch hears: %s", got)
	}
	s.moveBusinessDate("2026-12-24")
	s.expect("the last day", s.could(marta, s.bole), "800000.00 Special limit until 24 Dec 2026, one client in a day")
	s.moveBusinessDate("2026-12-25")
	s.expect("the day after", s.could(marta, s.bole), "100000.00 Clients of Bole, one client in a day")

	// In the month, the National Bank counts all branches together.
	hana, west := s.saver(s.merkato, "Hana", "5000000")
	s.takes(west, s.merkato, "150000", "")
	s.expect("the rest of the day, elsewhere", s.could(hana, s.piassa), "50000.00 National Bank, one client in a day")
	s.takes(west, s.piassa, "50001", "above_limit")
	s.takes(west, s.piassa, "50000", "")
	s.balanced()
}

func (s tester) helpNumber(phone string) {
	s.t.Helper()
	o := s.read("/offices/" + s.top())
	s.put("/offices/"+s.top(), object{"version": o["version"], "name": o["name"], "external_id": o["external_id"], "level_id": o["level"].(object)["id"], "country_code": o["country_code"], "opened_on": o["opened_on"], "details": object{"phone": phone}}, "")
}

func block(offices []string, more object) object {
	return filled(with(object{"offices": offices, "who": "all", "level": "money", "reason": "security", "note": "Riots near the market", "starts_now": true, "ends_at": soon(48 * time.Hour),
		"pause_penalties": true, "left_out": []any{}, "texts": []any{}, "tell": false}, more))
}

func (s tester) blocks(form object, expected string) string {
	s.t.Helper()
	id := newID()
	s.put("/client-blocks/"+id, form, expected)
	return id
}

func (s tester) ends(block, expected string) {
	s.t.Helper()
	x := s.read("/client-blocks/" + block)["block"].(object)
	s.put("/client-blocks/"+block+"/change", object{"version": x["version"], "reason": "It is quiet again", "ends_now": true, "left_out": []any{}}, expected)
}

func TestClientBlocks(t *testing.T) {
	t.Parallel()
	s := withLimits(t)
	marta, savings := s.saver(s.bole, "Marta", "50000")
	yonas, left := s.saver(s.piassa, "Yonas", "50000")
	_, west := s.saver(s.merkato, "Hana", "50000")
	east := []string{s.east}

	s.blocks(block(east, nil), "help_missing")
	s.helpNumber("0115000000")
	s.blocks(block(east, object{"reason": "other", "note": nil}), "field_missing")
	s.blocks(block(east, object{"ends_at": soon(15 * 24 * time.Hour)}), "too_long")
	s.blocks(block(east, object{"ends_at": soon(-time.Hour)}), "date_order")
	s.blocks(block(east, object{"who": "product"}), "field_missing")
	s.blocks(block(east, object{"texts": []object{{"language": "en", "text": "Closed until [until]."}}}), "help_missing")
	s.blocks(block([]string{s.bole}, object{"left_out": []object{{"client_id": yonas, "reason": "Hospital"}}}), "other_office")

	out := []object{{"client_id": yonas, "reason": "Pays a hospital"}}
	check := s.ask("POST", "/client-blocks/check", block(east, object{"left_out": out}), "")
	if words(check["branches"], check["clients"]) != "2 1" {
		t.Errorf("whom it touches: %v", check)
	}

	// No money out, for the clients of a district anywhere.
	id := s.blocks(block(east, object{"left_out": out, "tell": true, "texts": []object{{"language": "en", "text": "No cash until [until]. Call [phone]."}}}), "")
	s.takes(savings, s.merkato, "10", "client_blocked")
	s.withdraws(savings, "10", nil, "client_blocked")
	s.does("/accounts/"+savings+"/transfers", object{"to_id": west, "amount": "10"}, "client_blocked")
	s.does("/accounts/"+west+"/transfers", object{"to_id": savings, "amount": "10"}, "")
	s.deposits(savings, "10", nil, "")
	s.opens(marta, s.product, nil, "no_new_services")
	s.takes(left, s.bole, "10", "")
	s.takes(west, s.bole, "10", "")
	x := s.read("/clients/" + marta + "/limits?cash=true")
	blocked := x["blocks"].([]any)[0].(object)
	if words(x["most"], x["possible"], blocked["services"], blocked["money"], blocked["access"]) != "0.00 false false false true" {
		t.Errorf("a blocked client: %v", x)
	}
	if text := blocked["text"].(string); !strings.HasPrefix(text, "No cash until ") || !strings.HasSuffix(text, "Call 0115000000.") {
		t.Errorf("what the client reads: %s", text)
	}
	if err := s.app.tellLimits(ctx, s.in(), time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	full := s.read("/client-blocks/" + id)
	b := full["block"].(object)
	if words(b["told"], b["stopped"], b["left_out"], full["clients"], b["state"], b["pause_penalties"]) != "1 3 1 1 active true" {
		t.Errorf("the block: %v", full)
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM messages.outgoing WHERE kind = 'limits.block'`); n != 1 {
		t.Errorf("%d clients hear of it", n)
	}

	// Another end, and nobody left out any more.
	change := object{"version": b["version"], "reason": "It takes longer", "ends_at": soon(72 * time.Hour), "left_out": []any{}}
	s.put("/client-blocks/"+id+"/change", with(change, object{"ends_at": soon(20 * 24 * time.Hour)}), "too_long")
	s.put("/client-blocks/"+id+"/change", change, "")
	s.put("/client-blocks/"+id+"/change", change, "changed_meanwhile")
	s.takes(left, s.bole, "10", "client_blocked")
	compliance := s.third("dawit.compliance")
	compliance.put("/accounts/"+savings+"/orders/"+newID(), object{"what": "debit", "reason": "Court of Bole"}, "")
	s.ends(id, "")
	s.ends(id, "over_already")
	s.takes(left, s.bole, "10", "")
	s.takes(savings, s.bole, "10", "account_blocked") // the order of the court stays

	// The other two levels, and a part of the clients.
	services := s.blocks(block([]string{s.piassa}, object{"level": "services"}), "")
	s.opens(yonas, s.product, nil, "no_new_services")
	s.takes(left, s.bole, "10", "")
	s.ends(services, "")
	more := s.savingsProduct("Children", object{"rate": "0"})
	some := s.blocks(block(east, object{"who": "product", "product_id": more, "level": "access"}), "")
	s.takes(left, s.bole, "10", "")
	s.opens(yonas, more, nil, "no_new_services")
	s.opens(yonas, s.product, nil, "")
	s.ends(some, "")
	child := s.opens(yonas, more, nil, "")
	s.deposits(child, "100", nil, "")
	some = s.blocks(block(east, object{"who": "product", "product_id": more, "level": "access"}), "")
	s.withdraws(child, "10", nil, "client_blocked")
	s.deposits(child, "10", nil, "")
	s.takes(left, s.bole, "10", "")
	s.ends(some, "")
	companies := s.blocks(block(east, object{"who": "companies"}), "")
	s.takes(left, s.bole, "10", "")
	s.ends(companies, "")
	level := s.blocks(block(east, object{"who": "level", "client_level": 1}), "")
	s.takes(left, s.bole, "10", "client_blocked")
	s.ends(level, "")

	// An urgent one of one person works at once, and ends early without a yes.
	urgent := func() (id, request string) {
		t.Helper()
		id = newID()
		if code, a := s.alone().sendOnly("PUT", "/client-blocks/"+id+"/urgent", block(east, nil), uuid.Must(uuid.NewV7())); code != 200 {
			t.Fatalf("an urgent block: %d %v", code, a)
		}
		s.takes(left, s.bole, "10", "client_blocked")
		return id, s.second.items("/requests?list=to_check")[0].(object)["id"].(string)
	}
	lasts := func(id string) string {
		t.Helper()
		b := s.read("/client-blocks/" + id)["block"].(object)
		from, err := time.Parse(time.RFC3339, b["starts_at"].(string))
		if err != nil {
			t.Fatal(err)
		}
		to, err := time.Parse(time.RFC3339, b["ends_at"].(string))
		if err != nil {
			t.Fatal(err)
		}
		return words(b["state"], b["urgent"], fmt.Sprintf("%.0f", to.Sub(from).Hours()))
	}
	first, request := urgent()
	s.expect("without a yes", lasts(first), "active true 4")
	s.ends(first, "not_confirmed")
	s.second.says(request, "approve", "", 200, "approved")
	s.expect("with a yes", lasts(first), "active false 48")
	s.ends(first, "")
	second, request := urgent()
	s.second.says(request, "reject", "Nothing happened", 200, "rejected")
	s.expect("with a no", lasts(second), "ended false 0")
	s.takes(left, s.bole, "10", "")

	rules := s.read("/block-rules")
	s.put("/block-rules", with(rules, object{"urgent": false}), "")
	s.put("/block-rules", rules, "changed_meanwhile")
	s.put("/client-blocks/"+newID()+"/urgent", block(east, nil), "no_urgent")
	if list := s.items("/client-blocks?state=ended"); len(list) != 8 {
		t.Errorf("%d blocks are over", len(list))
	}

	// Who decides: a person at the higher office. A branch cannot start one.
	_, manager, _ := s.staffOf(s.bole, "bole")
	manager.put("/client-blocks/"+newID(), block([]string{s.bole}, nil), "not_allowed")
	_, code := s.newUser("district.east", object{"office_id": s.east, "roles": []any{s.as("District manager", object{"office_id": s.east})}})
	district := s.begin("district.east", code)
	district.put("/client-blocks/"+newID(), block([]string{s.merkato}, nil), "outside_office")
	request = district.waits("PUT", "/client-blocks/"+newID(), block([]string{s.bole}, nil))
	district.says(request, "approve", "", 409, "own_request")
	s.says(request, "approve", "", 200, "approved")
	if got := manager.notices(); !strings.Contains(got, "Clients of Bole are blocked") {
		t.Errorf("what the branch hears: %s", got)
	}
	s.balanced()
}

// A standing instruction that a block stops is not tried again.
func TestInstructionsAndLimits(t *testing.T) {
	t.Parallel()
	s := withLimits(t)
	_, savings := s.saver(s.bole, "Marta", "50000")
	_, west := s.saver(s.merkato, "Hana", "50000")
	s.put("/accounts/"+savings+"/instructions/"+newID(), object{"name": "Rent share", "to_id": west, "amount": "1000", "every": 1, "unit": "weeks", "first_on": "2026-12-23", "tries": 2}, "")
	s.limits(limit(s.bole, object{"each": "500", "transfers": true}), "")
	check := s.ask("POST", "/office-limits/check", limit(s.east, object{"each": "600", "transfers": true}), "")
	if words(check["standing"]) != "1" {
		t.Errorf("instructions that would fail: %v", check)
	}
	s.nights("2026-12-25")
	s.expect("nothing went out", s.money(savings), "50000.00 50000.00")
	x := s.items("/stopped-payments")
	if len(x) != 1 || words(x[0].(object)["channel"], x[0].(object)["staff"]) != "standing <nil>" {
		t.Errorf("what was stopped: %v", x)
	}
}
