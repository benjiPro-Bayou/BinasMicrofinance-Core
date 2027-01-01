package products

import "binascore.local/backend/gen/coreapi"

func priceKinds() []kind {
	return []kind{
		{ItemDescription: coreapi.ItemDescription{Kind: charge, Group: GroupPrice, Name: "Charge", Plural: "Charges", Columns: []string{"applies_to", "type", "amount", "percent", "penalty"},
			Sections: []coreapi.ItemSection{section("Charge",
				choice("applies_to", "Applies to", []string{"loan: Loan", "savings: Savings", "client: Client", "shares: Shares"}, must),
				currency(),
				choice("loan_when", "When", []string{"disbursal: At disbursal", "date: On a date", "installment: With each installment", "overdue: Overdue installment", "tranche: When a part is paid out"}, must, when("applies_to=loan")),
				choice("savings_when", "When", []string{"opening: On opening", "monthly: Monthly", "yearly: Yearly", "withdrawal: Each withdrawal", "overdraft: Overdraft", "missed: Missed deposit", "closing: On closing"}, must, when("applies_to=savings")),
				choice("client_when", "When", []string{"activation: On activation", "date: On a date"}, must, when("applies_to=client")),
				choice("shares_when", "When", []string{"purchase: At purchase", "redeem: When shares are given back", "activation: On activation"}, must, when("applies_to=shares")),
				choice("type", "Type", []string{"flat: Flat", "amount: Percent of amount", "interest: Percent of interest", "installment: Percent of installment"}, must),
				amount("amount", "Amount", must, when("type=flat")), percent("percent", "Percent", must, when("type=amount,interest,installment"), between("0", "100")),
				amount("least", "Smallest amount", when("type=amount,interest,installment")), amount("most", "Largest amount", when("type=amount,interest,installment")),
				choice("paid_by", "Paid by", []string{"regular: Regular payment", "transfer: Account transfer"}, must),
				number("every_months", "Repeat every, months", 1, 60, when("savings_when=monthly")),
				item("tax_group", "Tax group", taxGroup),
				account("income_account", "Income account", income, hint("Empty takes the account of the product")),
				yesNo("penalty", "Is a penalty"),
				yesNo("optional", "The client can refuse it", when("applies_to=loan"), hint("Then it is not in the true cost of a loan")))},
			Sample: []field{amount("amount", "Amount of the loan, payment or shares", must, start("10000")), amount("interest", "Interest", start("150")), amount("installment", "Installment", start("916.80"))}},
			check: checkCharge, try: tryCharge},

		{ItemDescription: coreapi.ItemDescription{Kind: taxComponent, Group: GroupPrice, Name: "Tax component", Plural: "Tax components", Columns: []string{"percent", "credit_account"},
			Sections: []coreapi.ItemSection{section("Tax", percent("percent", "Percent", must, between("0", "100")),
				account("debit_account", "Debit account", []coreapi.LedgerKind{coreapi.Asset, coreapi.Liability, coreapi.Expense}, hint("Empty: taken from the client")), account("credit_account", "Credit account", liability, must))},
			Sample: []field{amount("amount", "Taxed amount", must, start("1000"))}},
			try: tryTax},

		{ItemDescription: coreapi.ItemDescription{Kind: taxGroup, Group: GroupPrice, Name: "Tax group", Plural: "Tax groups", Columns: []string{"components"},
			Sections: []coreapi.ItemSection{section("Tax", items("components", "Components", taxComponent, must))},
			Sample:   []field{amount("amount", "Taxed amount", must, start("1000"))}},
			try: tryTax},

		{ItemDescription: coreapi.ItemDescription{Kind: floatingRate, Group: GroupPrice, Name: "Floating rate", Plural: "Floating rates", Columns: []string{"base"},
			Sections: []coreapi.ItemSection{section("Rate", yesNo("base", "Is the base rate", hint("Only one rate is the base rate")),
				rows("periods", "Rate periods", 100, []field{dated("from", "From date", must), percent("rate", "Interest %", must), yesNo("on_base", "Add to the base rate")}, must))},
			Sample: []field{amount("balance", "Balance", must, start("10000")), dated("date", "On", must)}},
			check: checkFloating, try: tryFloating},

		{ItemDescription: coreapi.ItemDescription{Kind: transferFee, Group: GroupPrice, Name: "Transfer fee", Plural: "Transfer fees", Columns: []string{"receiver", "channel", "amount_from", "amount_to", "fee"},
			Sections: []coreapi.ItemSection{section("Fee",
				choice("receiver", "To", []string{"own: Own accounts", "client: Other client", "bank: Other bank"}, must),
				choice("channel", "Channel", []string{"all: All", "teller: Teller", "mobile: Mobile", "online: Online"}, must),
				currency(), amount("amount_from", "From amount", must, start("0")), amount("amount_to", "To amount", hint("Empty: no end")), amount("fee", "Fee", must))},
			Sample: []field{amount("amount", "Amount of the transfer", must, start("1000"))}},
			check: checkTransferFee, try: tryTransferFee},
	}
}

func riskKinds() []kind {
	late := number("days", "Days late", 0, 3660, must, start("45"))
	return []kind{
		{ItemDescription: coreapi.ItemDescription{Kind: range_, Group: GroupRisk, Name: "Range of late days", Plural: "Ranges of late days", Columns: []string{"from", "to"},
			Sections: []coreapi.ItemSection{section("Range", number("from", "From day", 1, 3660, must), number("to", "To day", 1, 3660, hint("Empty: no end")))},
			Sample:   []field{late}},
			check: func(_ *reader, c content) error { return order(c, "from", "to") }, try: tryRange},

		{ItemDescription: coreapi.ItemDescription{Kind: bucket, Group: GroupRisk, Name: "Bucket", Plural: "Buckets", Columns: []string{"ranges"}, Note: ptr("A bucket puts ranges of late days together. A loan product takes one bucket."),
			Sections: []coreapi.ItemSection{section("Bucket", items("ranges", "Ranges", range_, must), percent("least_payment", "Smallest payment %", between("0", "100")))},
			Sample:   []field{late}},
			check: checkBucket, try: tryBucket},

		{ItemDescription: coreapi.ItemDescription{Kind: provisioning, Group: GroupRisk, Name: "Provisioning criteria", Plural: "Provisioning criteria", Columns: []string{"counts_for", "products"},
			Note: ptr("The rates that came with the system are samples. The compliance office compares them with the rule of the central bank before real loans are booked."),
			Sections: []coreapi.ItemSection{
				section("Criteria", choice("counts_for", "Counts for", []string{"regulator: The rule of the regulator", "own: The own estimate (IFRS 9)"}, must, hint("Both are worked out each month. Accounting chooses which one is booked")),
					items("products", "Loan products", Loan, hint("Empty: all loan products"))),
				section("Categories", rows("categories", "Categories", 20, []field{text("category", "Category", 40, must), number("from", "From day", 0, 3660, must), number("to", "To day", 0, 3660, hint("Empty: no end")),
					percent("rate", "Rate", must, between("0", "100")), account("provision_account", "Provision account", ofBalance, must), account("expense_account", "Expense account", expense, must)}, must, when("counts_for=regulator")),
					percent("security", "Part of a security that counts %", between("0", "100"), when("counts_for=regulator"), hint("It is taken off before the rate. Empty: securities do not count"))),
				section("Expected loss", number("stage_two", "Stage 2 from day", 1, 3660, must, start("31"), when("counts_for=own"), hint("The risk grew: the loss until the end of the loan counts")),
					number("stage_three", "Stage 3 from day", 1, 3660, must, start("91"), when("counts_for=own"), hint("The loan has failed")),
					number("new_terms", "Days in stage 2 after new terms", 0, 3660, start("365"), when("counts_for=own")),
					rows("chances", "Chance that a loan fails", 40, []field{percent("chance", "Chance %", must, between("0", "100"), hint("One row for each year of a loan. The last one goes on"))}, must, when("counts_for=own")),
					percent("given", "Lost when a loan fails %", must, between("0", "100"), when("counts_for=own")),
					account("own_account", "Provision account", ofBalance, must, when("counts_for=own")), account("own_expense", "Expense account", expense, must, when("counts_for=own")))},
			Sample: []field{late, amount("balance", "Balance of the loan", must, start("10000"))}},
			check: checkProvisioning, try: tryProvisioning},

		{ItemDescription: coreapi.ItemDescription{Kind: collateral, Group: GroupRisk, Name: "Collateral type", Plural: "Collateral types", Columns: []string{"quality", "unit", "price", "share"},
			Sections: []coreapi.ItemSection{section("Item", text("quality", "Quality", 60, must), choice("unit", "Unit", []string{"piece: Piece", "gram: Gram", "square_metre: Square metre", "kilogram: Kilogram"}, must),
				currency(), amount("price", "Unit price", must), percent("share", "Lending share %", must, between("0", "100")))},
			Sample: []field{with("quantity", "Quantity", coreapi.FieldDecimal, []option{must, start("10"), between("0.000001", "999999999")})}},
			try: tryCollateral},

		{ItemDescription: coreapi.ItemDescription{Kind: breach, Group: GroupRisk, Name: "Breach rule", Plural: "Breach rules", Columns: []string{"type", "days", "amount", "checked"},
			Sections: []coreapi.ItemSection{section("Rule", choice("type", "Kind", []string{"breach: Breach", "warning: Early warning"}, must), currency(),
				number("days", "Days late", 1, 3660, must, when("type=breach")), amount("amount", "Amount late", when("type=breach")), number("grace", "Grace days", 0, 366, when("type=breach")),
				item("of", "Breach rule", breach, must, when("type=warning"), only("type=breach")), percent("share", "Share of the breach %", must, when("type=warning"), between("1", "99")),
				choice("checked", "Checked", []string{"daily: Daily", "weekly: Weekly"}, must))},
			Sample: []field{late, amount("amount", "Amount late", must, start("1000"))}},
			try: tryBreach},

		{ItemDescription: coreapi.ItemDescription{Kind: mix, Group: GroupRisk, Name: "Product mix", Plural: "Product mix", Columns: []string{"product", "never_with"},
			Sections: []coreapi.ItemSection{section("Loans that cannot run together", item("product", "Loan product", Loan, must), items("never_with", "Cannot run with", Loan, must))},
			Sample:   []field{item("other", "A loan that runs already", Loan, must)}},
			check: checkMix, try: tryMix},

		{ItemDescription: coreapi.ItemDescription{Kind: originator, Group: GroupRisk, Name: "Loan originator", Plural: "Loan originators", Columns: []string{"type", "channel"},
			Sections: []coreapi.ItemSection{section("Originator", choice("type", "Type", []string{"agent: Agent", "merchant: Merchant"}, must), choice("channel", "Channel", []string{"field: Field", "shop: Shop", "online: Online"}, must),
				text("external_id", "External ID", 40))}}},

		{ItemDescription: coreapi.ItemDescription{Kind: bureau, Group: GroupRisk, Name: "Credit bureau", Plural: "Credit bureaus", Columns: []string{"required", "valid_days"},
			Note: ptr("The rules for a check are kept here. The connection itself and its password are made with the loans, in stage 2. A password belongs in the Vault and never on this page."),
			Sections: []coreapi.ItemSection{section("Bureau", items("products", "Loan products", Loan, hint("Empty: all loan products")), yesNo("required", "Check is required"), yesNo("stops", "Stop the loan if the check fails"),
				number("valid_days", "Report is valid for, days", 1, 366, must, start("30")))}}},
	}
}

func formKinds() []kind {
	return []kind{
		{ItemDescription: coreapi.ItemDescription{Kind: codeList, Group: GroupForm, Name: "Code list", Plural: "Codes", Columns: []string{"values"},
			Sections: []coreapi.ItemSection{section("Values", rows("values", "Values", 100, []field{text("value", "Value", 60, must), yesNo("active", "Active", start("true"))}, must))}},
			check: checkValues},

		{ItemDescription: coreapi.ItemDescription{Kind: dataTable, Group: GroupForm, Name: "Data table", Plural: "Data tables", Columns: []string{"belongs_to", "many", "columns"},
			Note: ptr("Offices, employees, clients, groups and centers show their extra fields now. Loans and savings show them as soon as their pages are built."),
			Sections: []coreapi.ItemSection{
				section("Table", choice("belongs_to", "Belongs to", []string{"office: Office", "employee: Employee", "client: Client", "group: Group", "center: Center", "loan: Loan", "savings: Savings"}, must),
					choice("client_kind", "Client kind", []string{"all: All", "person: Person", "company: Company"}, must, when("belongs_to=client")), yesNo("many", "Many rows for each record")),
				section("Columns", rows("columns", "Columns", 50, []field{with("key", "Key", coreapi.FieldHidden, nil), text("name", "Column name", 60, must),
					choice("type", "Type", []string{"text: Text", "number: Number", "decimal: Decimal", "date: Date", "yes_no: Yes or no", "list: List"}, must),
					number("length", "Length", 1, 500, when("type=text")), item("list", "List", codeList, must, when("type=list")),
					yesNo("required", "Required"), yesNo("unique", "Unique", when("type=text,number")), yesNo("in_list", "Show in the list")}, must))}},
			check: checkTable},

		{ItemDescription: coreapi.ItemDescription{Kind: survey, Group: GroupForm, Name: "Survey", Plural: "Surveys", Columns: []string{"key", "questions"},
			Sections: []coreapi.ItemSection{section("Survey", text("key", "Key", 20, must), text("country", "Country", 60), text("description", "Description", 300),
				yesNo("online", "Clients answer it themselves in online banking", hint("Each client once. They never see the scores"))),
				section("Questions", rows("questions", "Questions", 100, []field{text("question", "Question", 300, must),
					rows("answers", "Answers", 20, []field{text("answer", "Answer", 100, must), number("score", "Score", -1000, 1000, must)}, must)}, must)),
				section("Meaning of the score", rows("readings", "Meanings", 20, []field{number("from", "From score", -100000, 100000, must), text("reading", "Meaning", 60, must)},
					hint("For example from 0: Poor, from 40: Near poor. Empty: only the score counts")))}},
			check: checkSurvey},

		factsKind(),
	}
}

func ptr[T any](v T) *T { return &v }
