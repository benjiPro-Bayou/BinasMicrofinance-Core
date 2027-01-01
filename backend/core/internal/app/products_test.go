package app

import (
	"fmt"
	"strings"
	"testing"
)

func named(list []any, name string) object {
	for _, x := range list {
		if o := x.(object); o["name"] == name {
			return o
		}
	}
	return nil
}

// item gives the key of a setting by its name.
func (s tester) item(path, name string) string {
	s.t.Helper()
	found := named(s.items(path), name)
	if found == nil {
		s.t.Fatalf("%s has no %s", path, name)
	}
	return found["id"].(string)
}

// try works out a sample and gives the facts by their names.
func (s tester) try(path string, content, sample object, expected string, changes ...string) (object, map[string]string) {
	s.t.Helper()
	body := object{"content": content, "sample": sample}
	if len(changes) > 0 {
		body["id"] = changes[0]
	}
	status, out := s.sendOnly("POST", path+"/try", body, [16]byte{})
	facts := map[string]string{}
	if expected != "" {
		if got := fmt.Sprint(out["code"]); got != expected {
			s.t.Errorf("%s: %d %v, expected %s", path, status, out, expected)
		}
		return nil, facts
	}
	if status != 200 {
		s.t.Fatalf("%s: %d %v", path, status, out)
	}
	for _, f := range out["facts"].([]any) {
		facts[f.(object)["name"].(string)] = f.(object)["value"].(string)
	}
	return out, facts
}

// add tries a setting, saves it as active and gives its key.
func (s tester) add(path, name string, content, sample object) string {
	s.t.Helper()
	id, form := newID(), object{"name": name, "status": "active", "content": content, "version": 0}
	if strings.HasPrefix(path, "/products/") {
		short := strings.ToUpper(strings.ReplaceAll(name, " ", ""))
		form["short_name"] = short[:min(4, len(short))]
	}
	if sample != nil {
		result, _ := s.try(path, content, sample, "")
		form["tested"] = object{"sample": sample, "result": result}
	}
	s.put(path+"/"+id, form, "")
	return id
}

func (s tester) loanTerms() object {
	return object{"currency": "ETB", "amount_least": "5000", "amount_usual": "40000", "amount_most": "100000", "count_least": 3, "count_usual": 12, "count_most": 24, "every": 1, "unit": "months",
		"rate_kind": "fixed", "rate_least": "12", "rate_usual": "18", "rate_most": "24", "rate_per": "year", "amortization": "installments", "method": "declining", "calculated": "period",
		"days_year": "365", "days_month": "30", "schedule": "cumulative", "order": "penalty_fee_interest_principal", "extra_money": "next",
		"bucket": s.item("/risk-rules/delinquency_bucket", "Standard 4 ranges"), "method_accounting": "accrual",
		"fund_source": s.account("10200"), "portfolio": s.account("12100"), "interest_receivable": s.account("13100"), "fees_receivable": s.account("13200"), "penalties_receivable": s.account("13300"),
		"suspense": s.account("10900"), "interest_income": s.account("41100"), "fee_income": s.account("41200"), "penalty_income": s.account("41400"), "recovery_income": s.account("41500"),
		"losses": s.account("53200"), "goodwill": s.account("53300"), "overpayment": s.account("21800")}
}

func TestLoanProducts(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-23")
	terms := s.loanTerms()
	sample := object{"date": "2026-12-23"}
	fee := s.add("/prices/charge", "Processing fee", object{"applies_to": "loan", "currency": "ETB", "loan_when": "disbursal", "type": "amount", "percent": "1", "paid_by": "regular"}, object{"amount": "10000"})
	terms["charges"] = []string{fee}

	// The installment of 40,000 at 18% over 12 months, worked out apart from
	// this program: 3,667.20, and the last one 3,667.18.
	result, facts := s.try("/products/loan", terms, sample, "")
	for name, expected := range map[string]string{"Installment": "3667.20", "Interest": "4006.38", "Charges": "400.00", "Total cost": "4406.38", "Paid at disbursal": "400.00"} {
		if facts[name] != expected {
			t.Errorf("%s: %s, expected %s", name, facts[name], expected)
		}
	}
	rows := result["rows"].([]any)
	if last := fmt.Sprint(rows[len(rows)-1]); len(rows) != 12 || !strings.HasPrefix(last, "[12 2027-12-23 ") || !strings.HasSuffix(last, " 0.00 3667.18 0.00]") {
		t.Errorf("last row: %s", last)
	}
	s.try("/products/loan", terms, object{"date": "2026-12-23", "amount": "200000"}, "sample_outside")
	s.try("/products/nothing", terms, sample, "not_found")
	s.try("/prices/loan", terms, sample, "not_found")

	path := "/products/loan/" + newID()
	form := object{"name": "Small business loan", "short_name": "sbl", "status": "active", "content": terms, "version": 0}
	s.put(path, form, "test_first")
	form["tested"] = object{"sample": sample, "result": result}
	for expected, change := range map[string]object{
		"test_first":      {"rate_usual": "20"}, // not what was tried
		"field_missing":   {"portfolio": nil},   // nothing works without its accounts
		"account_kind":    {"portfolio": s.account("21100")},
		"order_wrong":     {"amount_most": "30000"},
		"field_unknown":   {"password": "x"},
		"number_wrong":    {"amount_usual": "ten"},
		"out_of_range":    {"count_usual": 0},
		"field_wrong":     {"unit": "years"},
		"not_found":       {"bucket": newID()},
		"item_twice":      {"charges": []string{fee, fee}},
		"charge_not_here": {"charges": nil, "charge_incomes": []object{{"charge": fee, "account_id": s.account("41200")}}},
		"grace_long":      {"grace_principal": 12},
	} {
		s.put(path, with(form, object{"content": with(terms, change)}), expected)
	}
	s.put(path, with(form, object{"starts_on": "2026-12-22"}), "date_passed")
	s.put(path, with(form, object{"short_name": "a"}), "short_name_form")
	s.put(path, form, "")
	s.put(path, form, "changed_meanwhile")
	s.put("/products/loan/"+newID(), form, "name_used")
	s.put("/products/loan/"+newID(), with(form, object{"name": "Other"}), "short_name_used")

	// A draft may be incomplete, and it can never be used.
	s.put("/products/loan/"+newID(), object{"name": "Farm loan", "short_name": "FARM", "status": "draft", "content": object{"currency": "ETB"}, "version": 0}, "")
	list := s.items("/products/loan")
	if len(list) != 2 || fmt.Sprint(named(list, "Small business loan")["code"], named(list, "Farm loan")["code"]) != "1 2" {
		t.Errorf("products: %v", list)
	}

	// A later version waits for its day, and the first one stays as it was.
	terms = with(terms, object{"rate_usual": "20"})
	result, _ = s.try("/products/loan", terms, sample, "")
	s.put(path, with(form, object{"version": 1, "starts_on": "2026-12-25", "content": terms, "tested": object{"sample": sample, "result": result}}), "")
	full := s.read(path)
	versions := full["versions"].([]any)
	if len(versions) != 2 || fmt.Sprint(full["in_use"]) != "1" || versions[1].(object)["content"].(object)["rate_usual"] != "18" || versions[0].(object)["content"].(object)["rate_usual"] != "20" {
		t.Errorf("versions: %v", full)
	}
	if name := full["names"].(object)[fee]; name != "Processing fee" {
		t.Errorf("names: %v", name)
	}
	s.moveBusinessDate("2026-12-25")
	if got := fmt.Sprint(s.read(path)["in_use"]); got != "2" {
		t.Errorf("in use on the 25th: %s", got)
	}
	for _, sql := range []string{`UPDATE products.version SET content = '{}'`, `DELETE FROM products.version`, `DELETE FROM products.uses_item`, `DELETE FROM products.item`} {
		if _, err := s.copy.db.App.Exec(ctx, sql); err == nil {
			t.Errorf("the program may do: %s", sql)
		}
	}

	// What is in use stays usable.
	charge := s.read("/prices/charge/" + fee)["versions"].([]any)[0].(object)
	closed := object{"name": "Processing fee", "status": "closed", "content": charge["content"], "version": 1}
	s.put("/prices/charge/"+fee, closed, "breaks_other")
	for _, a := range s.items("/ledger/accounts") {
		if a := a.(object); a["code"] == "12100" {
			delete(a, "id")
			s.put("/ledger/accounts/"+s.account("12100"), with(a, object{"status": "disabled"}), "breaks_other")
		}
	}
	form = with(form, object{"version": 2, "status": "draft", "content": terms})
	s.put(path, form, "was_active")
	s.put(path, with(form, object{"status": "closed"}), "")
	s.put("/prices/charge/"+fee, closed, "")
}

func TestOtherProducts(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-23")
	component := s.add("/prices/tax_component", "Tax on interest", object{"percent": "5", "credit_account": s.account("22900")}, object{"amount": "1000"})
	group := s.add("/prices/tax_group", "Taxes on savings", object{"components": []string{component}}, object{"amount": "1000"})
	books := object{"method_accounting": "cash", "control": s.account("21100"), "reference": s.account("10200"), "interest_expense": s.account("51100"), "fee_income": s.account("41200")}

	savings := with(books, object{"currency": "ETB", "rate": "7", "compounding": "monthly", "posted": "monthly", "calculated_on": "daily", "days_year": "365", "withholding": true, "tax_group": group,
		"dormancy": true, "days_inactive": 90, "days_dormant": 365, "days_unclaimed": 3650, "unclaimed": s.account("21600")})
	// 10,000 at 7% for the 31 days of January: 59.45, and 5% tax of it 2.97.
	result, _ := s.try("/products/savings", savings, object{"balance": "10000", "date": "2027-01-01", "months": 1}, "")
	if got := fmt.Sprint(result["rows"]); got != "[[2027-02-01 59.45 2.97 10056.48]]" {
		t.Errorf("savings: %s", got)
	}
	s.try("/products/savings", with(savings, object{"days_dormant": 60}), object{"balance": "1", "date": "2027-01-01", "months": 1}, "order_wrong")
	s.add("/products/savings", "Voluntary savings", savings, object{"balance": "10000", "date": "2027-01-01", "months": 1})

	deposit := with(books, object{"currency": "ETB", "deposit_least": "1000", "deposit_usual": "10000", "compounding": "yearly", "posted": "end", "days_year": "365", "term_least": 3, "term_most": 24, "term_multiple": 3,
		"term_unit": "months", "early_penalty": true, "early_penalty_rate": "2", "early_penalty_on": "whole",
		"chart": []object{{"term_from": 3, "term_to": 11, "amount_from": "0", "rate": "8"}, {"term_from": 12, "amount_from": "0", "amount_to": "49999.99", "rate": "10"}, {"term_from": 12, "amount_from": "50000", "rate": "11"}}})
	// 10,000 at 10% for one year of 365 days.
	_, facts := s.try("/products/fixed_deposit", deposit, object{"term": 12, "date": "2027-01-01"}, "")
	if facts["Interest"] != "1000.00" || facts["Paid out"] != "11000.00" || facts["Interest % after early closing"] != "8" {
		t.Errorf("fixed deposit: %v", facts)
	}
	if _, facts = s.try("/products/fixed_deposit", deposit, object{"term": 12, "date": "2027-01-01", "amount": "50000"}, ""); facts["Interest"] != "5500.00" {
		t.Errorf("a large deposit: %v", facts)
	}
	s.try("/products/fixed_deposit", deposit, object{"term": 13, "date": "2027-01-01"}, "sample_outside")
	chart := deposit["chart"].([]object)
	s.try("/products/fixed_deposit", with(deposit, object{"chart": append(chart[:2:2], object{"term_from": 24, "amount_from": "10000", "rate": "11"})}), object{"term": 12, "date": "2027-01-01"}, "rows_overlap")
	s.try("/products/fixed_deposit", with(deposit, object{"chart": chart[:1]}), object{"term": 3, "date": "2027-01-01"}, "chart_gap")

	recurring := with(deposit, object{"deposit_usual": "1000", "every": 1, "unit": "months"})
	// Three deposits of 1,000 at 8% for 90, 59 and 31 days.
	result, facts = s.try("/products/recurring_deposit", recurring, object{"term": 3, "date": "2027-01-01"}, "")
	if len(result["rows"].([]any)) != 3 || facts["Interest"] != "39.45" || facts["Paid in"] != "3000.00" {
		t.Errorf("recurring deposit: %v %v", facts, result["rows"])
	}

	shares := object{"currency": "ETB", "total": 100000, "to_issue": 80000, "price": "100", "usual": 10, "most": 500, "difference": s.account("32100"), "market": []object{{"from": "2027-01-01", "price": "120"}},
		"reference": s.account("14100"), "suspense": s.account("21700"), "equity": s.account("31100"), "fee_income": s.account("41200")}
	for date, expected := range map[string]string{"2026-12-31": "1000.00", "2027-01-01": "1200.00"} {
		if _, facts := s.try("/products/share", shares, object{"shares": 10, "date": date}, ""); facts["To pay"] != expected {
			t.Errorf("shares on %s: %v", date, facts)
		}
	}
	s.add("/products/share", "Member shares", shares, object{"shares": 10, "date": "2027-01-01"})
}

func TestPricesAndRisks(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-23")
	fee := object{"receiver": "bank", "channel": "all", "currency": "ETB", "amount_from": "0", "amount_to": "10000", "fee": "10"}
	s.add("/prices/transfer_fee", "Small transfers", fee, object{"amount": "1000"})
	s.try("/prices/transfer_fee", with(fee, object{"channel": "mobile", "amount_from": "10000", "amount_to": nil}), object{"amount": "20000"}, "rows_overlap")
	s.add("/prices/transfer_fee", "Large transfers", with(fee, object{"channel": "mobile", "amount_from": "10000.01", "amount_to": nil}), object{"amount": "20000"})

	if got := names(s.items("/prices/transfer_fee")); !strings.Contains(got, "Small transfers") {
		t.Errorf("transfer fees: %s", got)
	}
	base := s.add("/prices/floating_rate", "Base rate", object{"base": true, "periods": []object{{"from": "2026-01-01", "rate": "12"}, {"from": "2027-01-01", "rate": "13"}}}, object{"balance": "100", "date": "2026-12-23"})
	s.try("/prices/floating_rate", object{"base": true, "periods": []object{{"from": "2026-01-01", "rate": "12"}}}, object{"balance": "100", "date": "2026-12-23"}, "one_base_rate")
	above := object{"periods": []object{{"from": "2026-01-01", "rate": "2.5", "on_base": true}}}
	for date, expected := range map[string]string{"2026-12-23": "14.5", "2027-01-01": "15.5"} {
		if _, facts := s.try("/prices/floating_rate", above, object{"balance": "100", "date": date}, ""); facts["Interest %"] != expected {
			t.Errorf("rate on %s: %v", date, facts)
		}
	}
	s.try("/prices/floating_rate", above, object{"balance": "100", "date": "2025-01-01"}, "no_rate")

	loan := with(s.loanTerms(), object{"rate_kind": "floating", "floating_rate": base, "margin": "6", "rate_usual": nil, "rate_least": nil, "rate_most": nil, "rate_per": nil})
	// 18% until the new year and then 19%, which is known already.
	if _, facts := s.try("/products/loan", loan, object{"date": "2026-12-23"}, ""); facts["Interest % a year"] != "18" || facts["Installment"] != "3685.46" {
		t.Errorf("a loan on a floating rate: %v", facts)
	}

	// Ranges follow each other without a gap, and a change of one may not
	// make a gap in a bucket.
	middle := s.item("/risk-rules/delinquency_range", "Middle")
	early := s.item("/risk-rules/delinquency_range", "Early")
	s.try("/risk-rules/delinquency_bucket", object{"ranges": []string{early, middle}}, object{"days": 1}, "ranges_end")
	result, _ := s.try("/risk-rules/delinquency_range", object{"from": 31, "to": 50}, object{"days": 45}, "")
	s.put("/risk-rules/delinquency_range/"+middle, object{"name": "Middle", "status": "active", "content": object{"from": 31, "to": 50}, "version": 1, "tested": object{"sample": object{"days": 45}, "result": result}}, "breaks_other")

	standard := s.read("/risk-rules/provisioning/" + s.item("/risk-rules/provisioning", "Standard criteria"))["versions"].([]any)[0].(object)["content"].(object)
	s.try("/risk-rules/provisioning", standard, object{"days": 100, "balance": "10000"}, "criteria_twice")
	loans := s.read("/products/loan")["items"].([]any)
	if len(loans) != 0 {
		t.Errorf("there are loan products already: %v", loans)
	}
	expected := s.read("/risk-rules/provisioning/" + s.item("/risk-rules/provisioning", "Expected loss"))["versions"].([]any)[0].(object)["content"].(object)
	s.try("/risk-rules/provisioning", with(expected, object{"stage_three": 31}), object{"days": 45, "balance": "10000"}, "order_wrong")
	s.try("/risk-rules/provisioning", with(expected, object{"chances": nil}), object{"days": 45, "balance": "10000"}, "field_missing")
	if _, facts := s.try("/risk-rules/collateral_type", object{"quality": "21 carat", "unit": "gram", "currency": "ETB", "price": "9200", "share": "80"}, object{"quantity": "2.5"}, ""); facts["Largest loan"] != "18400.00" {
		t.Errorf("collateral: %v", facts)
	}
	rule := s.add("/risk-rules/breach_rule", "Contract breach", object{"type": "breach", "currency": "ETB", "days": 60, "amount": "1000", "checked": "daily"}, object{"days": 60, "amount": "1000"})
	if _, facts := s.try("/risk-rules/breach_rule", object{"type": "warning", "currency": "ETB", "of": rule, "share": "80", "checked": "daily"}, object{"days": 48, "amount": "800"}, ""); facts["Early warning"] != "Yes" {
		t.Errorf("early warning: %v", facts)
	}
}

// Criterion A5.12: extra fields appear without a new version of the program.
func TestExtraFields(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-23")
	east := s.office("District East", "DE", "District", s.top())
	bole, piassa := s.office("Bole", "BL", "Branch", east), s.office("Piassa", "PI", "Branch", east)
	regions := s.add("/forms/code_list", "Region", object{"values": []object{{"value": "City", "active": true}, {"value": "Country", "active": true}, {"value": "Old", "active": false}}}, nil)
	columns := []object{{"name": "Rent", "type": "decimal", "required": true}, {"name": "Region", "type": "list", "list": regions, "in_list": true}, {"name": "Meter", "type": "text", "length": 10, "unique": true}}
	table := s.add("/forms/data_table", "Building", object{"belongs_to": "office", "columns": columns}, nil)

	shown := s.items("/offices/" + bole + "/extra-fields")
	if len(shown) != 1 || len(shown[0].(object)["fields"].([]any)) != 3 {
		t.Fatalf("extra fields: %v", shown)
	}
	path := func(office string) string { return "/offices/" + office + "/extra-fields/" + table + "/" + office }
	values := object{"c1": "15000.50", "c2": "City", "c3": "M-1"}
	form := object{"content": values, "version": 0}
	for expected, change := range map[string]object{"field_missing": {"c1": nil}, "field_wrong": {"c2": "Old"}, "text_long": {"c3": "12345678901"}, "field_unknown": {"c9": "x"}} {
		s.put(path(bole), with(form, object{"content": with(values, change)}), expected)
	}
	s.put(path(bole), form, "")
	s.put(path(piassa), form, "value_used")
	s.put(path(newID()), form, "not_found")
	list := s.read("/offices?limit=50")
	key := table + ".c2"
	if list["extra_columns"] == nil || named(list["items"].([]any), "Bole")["extra"].(object)[key] != "City" || named(list["items"].([]any), "Piassa")["extra"] != nil {
		t.Errorf("office list: %v", list)
	}

	// The name of a column may change, its type may not. The values stay.
	saved := s.read("/forms/data_table/" + table)["versions"].([]any)[0].(object)["content"].(object)
	again := object{"name": "Building", "status": "active", "version": 1, "content": saved}
	row := saved["columns"].([]any)[0].(object)
	row["type"] = "text"
	s.put("/forms/data_table/"+table, again, "stays")
	row["type"] = "decimal"
	s.put("/forms/data_table/"+table, with(again, object{"content": with(saved, object{"belongs_to": "employee"})}), "stays")
	row["type"], row["name"] = "decimal", "Monthly rent"
	saved["columns"] = append(saved["columns"].([]any)[:2:2], object{"name": "Floors", "type": "number"})
	s.put("/forms/data_table/"+table, again, "")
	now := s.items("/offices/" + bole + "/extra-fields")[0].(object)
	if f := now["fields"].([]any); f[0].(object)["label"] != "Monthly rent" || f[2].(object)["name"] != "c4" {
		t.Errorf("columns: %v", f)
	}
	s.put(path(bole), object{"content": object{"c1": "16000", "c4": 2}, "version": 1}, "")
	if kept := s.items("/offices/" + bole + "/extra-fields")[0].(object)["rows"].([]any)[0].(object)["content"].(object); kept["c3"] != "M-1" || kept["c1"] != "16000" {
		t.Errorf("the values of a column that was taken away: %v", kept)
	}
	staff := s.add("/forms/data_table", "Uniform", object{"belongs_to": "employee", "columns": []object{{"name": "Shoes", "type": "number"}}}, nil)
	selam := newID()
	s.put("/employees/"+selam, object{"version": 0, "first_name": "Selam", "last_name": "Bekele", "office_id": bole, "loan_officer": false, "joined_on": "2023-02-01", "status": "active"}, "")
	s.put("/employees/"+selam+"/extra-fields/"+staff+"/"+selam, object{"content": object{"c1": 41}, "version": 0}, "")
	if list := s.items("/employees/" + selam + "/extra-fields"); len(list) != 1 || len(list[0].(object)["rows"].([]any)) != 1 {
		t.Errorf("extra fields of staff: %v", list)
	}
	if n := len(s.items("/forms/data_table")); n != 2 {
		t.Errorf("%d data tables", n)
	}
	// The audit trail speaks of the names of the columns.
	trail := string(jsonOf(t, s.read("/audit-trail?record=products.extra")))
	if !strings.Contains(trail, "products.extra") {
		t.Errorf("trail: %s", trail)
	}
}
