package products

import (
	"slices"

	"binascore.local/backend/gen/coreapi"
)

// Kinds of records, in groups. A group is one right in the role matrix.
const (
	GroupProduct = "product"
	GroupPrice   = "price"
	GroupRisk    = "risk"
	GroupForm    = "form"
)

const (
	Loan             = "loan"
	Savings          = "savings"
	FixedDeposit     = "fixed_deposit"
	RecurringDeposit = "recurring_deposit"
	Share            = "share"
	charge           = "charge"
	taxComponent     = "tax_component"
	taxGroup         = "tax_group"
	floatingRate     = "floating_rate"
	transferFee      = "transfer_fee"
	range_           = "delinquency_range"
	bucket           = "delinquency_bucket"
	provisioning     = "provisioning"
	collateral       = "collateral_type"
	breach           = "breach_rule"
	mix              = "product_mix"
	originator       = "loan_originator"
	bureau           = "credit_bureau"
	codeList         = "code_list"
	dataTable        = "data_table"
	survey           = "survey"
	loanFacts        = "loan_facts"
)

// kind describes one kind of record. check looks at rules between fields and
// at other records; try works out a sample account.
type kind struct {
	coreapi.ItemDescription
	check func(r *reader, c content) error
	try   func(r *reader, c, sample content) (coreapi.ItemResult, error)
}

func section(name string, fields ...field) coreapi.ItemSection {
	return coreapi.ItemSection{Name: name, Fields: fields}
}

func (k kind) fields() (all []field) {
	for _, s := range k.Sections {
		all = append(all, s.Fields...)
	}
	return all
}

func find(group, name string) *kind {
	n := slices.IndexFunc(kinds, func(k kind) bool { return k.Kind == name && (group == "" || k.Group == group) })
	if n < 0 {
		return nil
	}
	return &kinds[n]
}

var (
	asset     = []coreapi.LedgerKind{coreapi.Asset}
	liability = []coreapi.LedgerKind{coreapi.Liability}
	equity    = []coreapi.LedgerKind{coreapi.Equity}
	income    = []coreapi.LedgerKind{coreapi.Income}
	expense   = []coreapi.LedgerKind{coreapi.Expense}
	ofBalance = []coreapi.LedgerKind{coreapi.Asset, coreapi.Liability}

	yearDays     = []string{"365: 365", "360: 360", "actual: Actual"}
	units        = []string{"months: Months", "weeks: Weeks", "days: Days"}
	compoundings = []string{"monthly: Monthly", "daily: Daily", "quarterly: Quarterly", "yearly: Yearly"}
	postings     = []string{"monthly: Monthly", "quarterly: Quarterly", "yearly: Yearly"}
	parts        = []string{"past_penalty: Past due penalty", "past_fee: Past due fee", "past_interest: Past due interest", "past_principal: Past due principal", "due_penalty: Due penalty",
		"due_fee: Due fee", "due_interest: Due interest", "due_principal: Due principal", "future_interest: Future interest", "future_principal: Future principal"}
)

var kinds []kind

// The records point at each other through their checks, so the list is made
// when the program starts.
func init() {
	own := when("by_rule=false") // otherwise the calculation rule says it
	kinds = []kind{
		{ItemDescription: coreapi.ItemDescription{Kind: Loan, Group: GroupProduct, Name: "Loan product", Plural: "Loan products", ShortName: true,
			Columns: []string{"amount_least", "amount_usual", "amount_most", "rate_usual", "close_date"},
			Sections: []coreapi.ItemSection{
				section("Details",
					choice("loan_type", "Kind of loan", []string{"other: Any", "micro: Microloan", "group: Group loan", "business: Business loan", "agriculture: Agriculture loan", "personal: Personal loan", "salary: Salary loan",
						"education: Education loan", "housing: Housing loan", "vehicle: Vehicle or machine", "secured: Loan with security", "staff: Staff or member loan"}, hint("A group loan goes only to groups, a staff loan only to people who work here")),
					with("fund_id", "Fund", coreapi.FieldFund, nil),
					dated("close_date", "No new loans after"),
					text("external_id", "External ID", 40),
					yesNo("counts_in_cycle", "Count in the loan cycle of the client", start("true")),
					with("description", "Description", coreapi.FieldLongText, []option{func(f *field) { n := 500; f.Longest = &n }})),
				section("Currency",
					currency(),
					amount("installment_multiple", "Installments in multiples of", hint("Empty for no rounding. The last installment takes the difference"))),
				section("Terms",
					amount("amount_least", "Smallest amount"), amount("amount_usual", "Usual amount", must), amount("amount_most", "Largest amount"),
					yesNo("above_asked", "Allow more than the client asked for"),
					number("count_least", "Fewest installments", 1, 600), number("count_usual", "Usual installments", 1, 600, must), number("count_most", "Most installments", 1, 600),
					number("every", "Repaid every", 1, 366, must, start("1")), choice("unit", "Unit", units, must),
					choice("rate_kind", "Interest rate", []string{"fixed: Fixed", "floating: Linked to a floating rate", "none: No interest"}, must),
					percent("rate_least", "Lowest %", when("rate_kind=fixed")), percent("rate_usual", "Usual %", must, when("rate_kind=fixed")), percent("rate_most", "Highest %", when("rate_kind=fixed")),
					choice("rate_per", "Per", []string{"year: Year", "month: Month"}, must, when("rate_kind=fixed")),
					item("floating_rate", "Floating rate", floatingRate, must, when("rate_kind=floating")), percent("margin", "Margin %", when("rate_kind=floating"), hint("Added to the floating rate")),
					rows("cycles", "Terms change with the loan cycle", 20, []field{
						number("from", "From loan", 1, 100, must), amount("amount_most", "Largest amount"), number("count_most", "Most installments", 1, 600), percent("rate", "Interest %")})),
				section("Settings",
					yesNo("by_rule", "Take the calculation from a calculation rule", hint("The rule is tested against known results. Otherwise it is set here")),
					item("calculation_rule", "Calculation rule", calculationRule, must, when("by_rule=true")),
					choice("amortization", "Repayment", []string{"installments: Equal installments", "principal: Equal principal"}, must, own),
					choice("method", "Interest method", []string{"declining: Declining balance", "flat: Flat"}, must, own),
					choice("calculated", "Interest calculated", []string{"period: Same as the repayment period", "daily: Daily"}, must, own),
					choice("days_year", "Days in a year", []string{"360: 360", "365: 365", "actual: Actual"}, must, start("365"), own),
					choice("days_month", "Days in a month", []string{"30: 30", "actual: Actual"}, must, hint("With 30, twelve months are always one year"), own),
					number("grace_principal", "Grace on principal, installments", 0, 100, own), number("grace_interest", "Grace on interest payment, installments", 0, 100, own), number("interest_free", "Free of interest, installments", 0, 100, own),
					number("days_before_arrears", "Late tolerance, days before arrears", 0, 366), number("days_before_default", "Days before default", 0, 3660),
					yesNo("tranches", "Pay out in parts"), number("tranches_most", "Most parts", 2, 100, must, when("tranches=true")),
					yesNo("down_payment", "Down payment", own), percent("down_payment_percent", "Down payment %", must, when("down_payment=true"), between("0.01", "99")),
					yesNo("recalculates", "Calculate interest again after an early payment", own),
					item("bucket", "Groups of late days", bucket), item("breach_rule", "Breach rule", breach),
					yesNo("guarantee", "Hold guarantee funds"), percent("guarantee_percent", "Smallest guarantee %", must, when("guarantee=true")),
					percent("savings_percent", "Savings held %", between("0", "100"), hint("So much of the loan stays in the savings of the client until the loan ends")),
					yesNo("changeable", "Allow other terms for one loan", start("true"))),
				section("Payment order",
					choice("schedule", "Schedule type", []string{"cumulative: Cumulative", "progressive: Progressive"}, must, own),
					choice("order", "Paid first", []string{"penalty_fee_interest_principal: Penalties, fees, interest, principal", "interest_principal_penalty_fee: Interest, principal, penalties, fees",
						"principal_interest_penalty_fee: Principal, interest, penalties, fees"}, must, when("schedule=cumulative")),
					rows("order_rows", "What is paid first", 10, []field{choice("part", "Part", parts, must)}, must, when("schedule=progressive")),
					choice("extra_money", "Extra money goes to", []string{"next: The next installment", "last: The last installment", "all: Smaller installments"}, must, own)),
				section("Charges", items("charges", "Charges", charge, only("applies_to=loan"))),
				section("Accounting",
					choice("method_accounting", "Method", []string{"accrual: Periodic accrual", "cash: Cash", "upfront: Upfront accrual"}, must),
					account("fund_source", "Fund source", asset, must), account("portfolio", "Loan portfolio", asset, must),
					account("interest_receivable", "Interest receivable", asset, must, when("method_accounting=accrual,upfront")),
					account("fees_receivable", "Fees receivable", asset, must, when("method_accounting=accrual,upfront")),
					account("penalties_receivable", "Penalties receivable", asset, must, when("method_accounting=accrual,upfront")),
					account("suspense", "Transfers in suspense", asset, must),
					account("interest_income", "Interest income", income, must), account("fee_income", "Fee income", income, must), account("penalty_income", "Penalty income", income, must),
					account("recovery_income", "Recovery income", income, must), account("losses", "Losses written off", expense, must), account("goodwill", "Goodwill", expense, must),
					account("overpayment", "Overpayment", liability, must),
					rows("payment_funds", "Other fund source for a payment type", 50, []field{with("payment_type_id", "Payment type", coreapi.FieldPaymentType, []option{must}), account("account_id", "Account", asset, must)}),
					rows("charge_incomes", "Other income account for a charge", 50, []field{item("charge", "Charge", charge, must, only("applies_to=loan")), account("account_id", "Account", income, must)})),
				section("Who can get it",
					yesNo("women_only", "Only women"), number("age_least", "Lowest age", 14, 120), number("age_now_most", "Highest age today", 14, 120, hint("For youth loans")),
					yesNo("from_pay", "Paid back from the pay", hint("The application names the employer or cooperative")),
					percent("security_percent", "Smallest security, % of the loan", between("0", "1000"), hint("Its lending value, not its price"))),
				section("Credit policy",
					number("score_least", "Lowest score to approve", 0, 1000), amount("committee_above", "Committee needed above"), number("active_most", "Most active loans for one client", 1, 100),
					number("age_most", "Highest age at the last payment", 18, 120), yesNo("bureau_check", "Credit bureau check needed")),
			},
			Sample: []field{amount("amount", "Amount", hint("Empty takes the usual one")), number("count", "Installments", 1, 600), percent("rate", "Interest %"), dated("date", "Paid out on", must)}},
			check: checkLoan, try: tryLoan},

		{ItemDescription: coreapi.ItemDescription{Kind: Savings, Group: GroupProduct, Name: "Savings product", Plural: "Savings products", ShortName: true,
			Columns: []string{"rate", "opening_least", "overdraft"},
			Sections: []coreapi.ItemSection{
				section("Details", currency(), item("account_type", "Account type", accountType, hint("Who can have it and who signs. Empty: any one client, alone")), with("description", "Description", coreapi.FieldLongText, []option{func(f *field) { n := 500; f.Longest = &n }})),
				section("Interest",
					percent("rate", "Interest % a year", must), choice("compounding", "Compounding", compoundings, must), choice("posted", "Posted", postings, must),
					choice("calculated_on", "Calculated on", []string{"daily: Daily balance", "average: Average daily balance"}, must), choice("days_year", "Days in a year", yearDays, must)),
				section("Rules",
					amount("opening_least", "Smallest opening balance"), number("lock_in", "Lock in period", 0, 3660), choice("lock_in_unit", "Unit of the lock in", units),
					yesNo("transfer_fee", "Fee on transfers"), yesNo("balance_enforced", "Refuse to go below a smallest balance"), amount("balance_least", "Smallest balance", must, when("balance_enforced=true")),
					amount("balance_for_interest", "Balance needed for interest"),
					yesNo("withholding", "Tax on interest"), item("tax_group", "Tax group", taxGroup, must, when("withholding=true"))),
				section("Overdraft", yesNo("overdraft", "Allow overdraft"), amount("overdraft_limit", "Overdraft limit", must, when("overdraft=true")), percent("overdraft_rate", "Overdraft interest %", must, when("overdraft=true"))),
				section("Dormant accounts", yesNo("dormancy", "Watch for dormant accounts"), number("days_inactive", "Days to inactive", 1, 3660, must, when("dormancy=true")),
					number("days_dormant", "Days to dormant", 1, 7320, must, when("dormancy=true")), number("days_unclaimed", "Days to unclaimed", 1, 14640, must, when("dormancy=true"))),
				section("Charges", items("charges", "Charges", charge, only("applies_to=savings"))),
				section("Accounting", append(depositAccounts(),
					account("overdraft_portfolio", "Overdrafts", asset, must, when("overdraft=true")), account("overdraft_income", "Interest income from overdrafts", income, must, when("overdraft=true")),
					account("unclaimed", "Unclaimed money", liability, must, when("dormancy=true")))...),
			},
			Sample: []field{amount("balance", "Balance", must, start("10000")), dated("date", "From", must), number("months", "Months", 1, 60, must, start("12"))}},
			check: checkSavings, try: trySavings},

		{ItemDescription: coreapi.ItemDescription{Kind: FixedDeposit, Group: GroupProduct, Name: "Fixed deposit", Plural: "Fixed deposits", ShortName: true,
			Columns: []string{"deposit_least", "deposit_most", "term_least", "term_most", "term_unit"},
			Sections: []coreapi.ItemSection{
				section("Details", currency(), item("account_type", "Account type", accountType, hint("Who can have it and who signs. Empty: any one client, alone")), with("description", "Description", coreapi.FieldLongText, []option{func(f *field) { n := 500; f.Longest = &n }})),
				section("Terms", amount("deposit_least", "Smallest deposit"), amount("deposit_usual", "Usual deposit", must), amount("deposit_most", "Largest deposit"),
					choice("compounding", "Compounding", compoundings, must), choice("posted", "Posted", append([]string{"end: At the end"}, postings...), must), choice("days_year", "Days in a year", yearDays, must)),
				section("Rules", append(depositRules(), choice("renewal", "At the end", []string{"pay_out: Pay out", "renew_amount: Renew the deposit, pay out the interest", "renew_all: Renew with the interest"}, hint("The client can choose another one")))...),
				section("Interest chart", chart()...),
				section("Charges", items("charges", "Charges", charge, only("applies_to=savings"))),
				section("Accounting", depositAccounts()...),
			},
			Sample: []field{amount("amount", "Deposit", hint("Empty takes the usual one")), number("term", "Term", 1, 3660, must), dated("date", "From", must)}},
			check: checkDeposit, try: tryDeposit},

		{ItemDescription: coreapi.ItemDescription{Kind: RecurringDeposit, Group: GroupProduct, Name: "Recurring deposit", Plural: "Recurring deposits", ShortName: true,
			Columns: []string{"deposit_least", "deposit_most", "every", "unit", "term_least", "term_most", "term_unit"},
			Sections: []coreapi.ItemSection{
				section("Details", currency(), item("account_type", "Account type", accountType, hint("Who can have it and who signs. Empty: any one client, alone")), with("description", "Description", coreapi.FieldLongText, []option{func(f *field) { n := 500; f.Longest = &n }})),
				section("Terms", amount("deposit_least", "Smallest deposit"), amount("deposit_usual", "Usual deposit", must), amount("deposit_most", "Largest deposit"),
					number("every", "Paid in every", 1, 366, must, start("1")), choice("unit", "Unit", units, must),
					choice("compounding", "Compounding", compoundings, must), choice("posted", "Posted", append([]string{"end: At the end"}, postings...), must), choice("days_year", "Days in a year", yearDays, must)),
				section("Rules", append(depositRules(), yesNo("mandatory", "Deposit is mandatory", hint("A missed one has consequences. A fee for it is a charge of the product")),
					number("missed_days", "Days until a deposit counts as missed", 1, 90, when("mandatory=true")), yesNo("missed_longer", "Each missed deposit makes the term longer", when("mandatory=true")),
					percent("missed_less", "Taken off the interest rate after too many", when("mandatory=true")), number("missed_from", "From so many missed deposits on", 1, 1000, when("mandatory=true")), yesNo("extra_forward", "Move extra payments forward"), yesNo("withdrawals", "Allow withdrawals"))...),
				section("Interest chart", chart()...),
				section("Charges", items("charges", "Charges", charge, only("applies_to=savings"))),
				section("Accounting", depositAccounts()...),
			},
			Sample: []field{amount("amount", "Each deposit", hint("Empty takes the usual one")), number("term", "Term", 1, 3660, must), dated("date", "First deposit", must)}},
			check: checkDeposit, try: tryRecurring},

		{ItemDescription: coreapi.ItemDescription{Kind: Share, Group: GroupProduct, Name: "Share product", Plural: "Share products", ShortName: true,
			Columns: []string{"total", "to_issue", "price"},
			Sections: []coreapi.ItemSection{
				section("Details", currency(), with("description", "Description", coreapi.FieldLongText, []option{func(f *field) { n := 500; f.Longest = &n }})),
				section("Terms", number("total", "Total number of shares", 1, 999999999, must), number("to_issue", "Shares to issue", 1, 999999999, must), amount("price", "Price", must, between("0.000001", "999999999999"))),
				section("Limits for each client", number("least", "Fewest", 1, 999999999), number("usual", "Usual", 1, 999999999, must), number("most", "Most", 1, 999999999),
					number("active_days", "Smallest active period, days", 0, 3660), number("lock_in_days", "Lock in period, days", 0, 3660), yesNo("dividends_inactive", "Dividends for inactive clients"), item("tax_group", "Tax on dividends", taxGroup)),
				section("Market price", rows("market", "Price from a date", 100, []field{dated("from", "From date", must), amount("price", "New price", must)})),
				section("Charges", items("charges", "Charges", charge, only("applies_to=shares"))),
				section("Accounting", account("reference", "Share reference", asset, must), account("suspense", "Shares waiting", liability, hint("Only when shares are paid before somebody checks them")), account("equity", "Equity", equity, must), account("difference", "Price differences", equity, hint("What shares are worth more or less when they come back. Needed with a market price")), account("fee_income", "Fee income", income, must)),
			},
			Sample: []field{number("shares", "Shares", 1, 999999999, must, start("10")), dated("date", "On", must)}},
			check: checkShare, try: tryShare},
	}
	kinds = append(kinds, accountTypeKind())
	kinds = append(kinds, priceKinds()...)
	kinds = append(kinds, ruleKind())
	kinds = append(kinds, riskKinds()...)
	kinds = append(kinds, formKinds()...)
	for n := range kinds {
		groupsOfFields(kinds[n].Sections)
		if kinds[n].Sample == nil {
			kinds[n].Sample = []field{}
		}
	}
}

// groupsOfFields writes the group beside each kind, so the screen knows where
// to ask for the choices.
func groupsOfFields(sections []coreapi.ItemSection) {
	var put func(list []field)
	put = func(list []field) {
		for n := range list {
			if f := &list[n]; f.Type == coreapi.FieldItem || f.Type == coreapi.FieldItems {
				if k := find("", *f.Of); k != nil {
					f.Group = &k.Group
				}
			}
			if list[n].Fields != nil {
				put(*list[n].Fields)
			}
		}
	}
	for _, s := range sections {
		put(s.Fields)
	}
}

func depositAccounts() []field {
	return []field{choice("method_accounting", "Method", []string{"cash: Cash", "accrual: Periodic accrual"}, must),
		account("control", "Savings control", liability, must), account("reference", "Savings reference", asset, must), account("interest_expense", "Interest on savings", expense, must),
		account("interest_payable", "Interest payable", liability, must, when("method_accounting=accrual")), account("fee_income", "Fee income", income, must)}
}

func depositRules() []field {
	return []field{number("term_least", "Shortest term", 1, 3660, must), number("term_multiple", "Then in multiples of", 1, 3660), number("term_most", "Longest term", 1, 3660, must),
		choice("term_unit", "Unit of the term", units, must), number("lock_in", "Lock in period", 0, 3660, hint("In the unit of the term")),
		yesNo("early_penalty", "Penalty on early closing"), percent("early_penalty_rate", "Penalty %", must, when("early_penalty=true"), hint("Taken off the interest rate")),
		choice("early_penalty_on", "Penalty period", []string{"whole: Whole term", "till_closing: Till closing"}, must, when("early_penalty=true"), hint("Till closing: the rate of the time the money was there")),
		number("early_days", "No interest before so many days", 1, 366), choice("day_off", "When the last day is a day off", []string{"keep: Pay on that day", "next: Pay on the next working day", "next_earning: Pay on the next working day, with interest"}),
		yesNo("withholding", "Tax on interest"), item("tax_group", "Tax group", taxGroup, must, when("withholding=true"))}
}

func chart() []field {
	return []field{
		rows("chart", "Interest chart", 100, []field{number("term_from", "Term from", 0, 3660, must), number("term_to", "Term to", 1, 3660, hint("Empty: no end")),
			amount("amount_from", "Amount from", must, start("0")), amount("amount_to", "Amount to", hint("Empty: no end")), percent("rate", "Interest % a year", must)}, must),
		rows("extra_rates", "Extra rate for some clients", 50, []field{choice("field", "Field", []string{"gender: Gender", "age: Age", "classification: Classification"}, must),
			choice("is", "Is", []string{"equal: Equal to", "less: Less than", "more: More than"}, must), text("value", "Value", 60, must), percent("adds", "Adds %", must)}),
	}
}
