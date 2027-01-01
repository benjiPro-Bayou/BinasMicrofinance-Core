package products

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/money"
)

// accountType says who can have an account and who may use it. Interest and
// fees stay with the product, so one type serves many products.
const accountType = "account_type"

func accountTypeKind() kind {
	people := when("person=true")
	return kind{ItemDescription: coreapi.ItemDescription{Kind: accountType, Group: GroupProduct, Name: "Account type", Plural: "Account types",
		Columns: []string{"family", "withdraw", "owners_most", "signing"},
		Note:    ptr("A savings or deposit product points to one type. A change counts for new accounts at once; accounts that are open keep their owners and signers."),
		Sections: []coreapi.ItemSection{
			section("Details",
				choice("family", "Family", []string{"everyday: Everyday", "business: Business and groups", "people: People", "deposits: Deposits", "foreign: Foreign currency", "interest_free: Interest free"}, must),
				with("description", "Description", coreapi.FieldLongText, []option{func(f *field) { n := 500; f.Longest = &n }})),
			section("Owners and signing",
				number("owners_least", "Fewest owners", 1, 20, must, start("1")), number("owners_most", "Most owners", 1, 20, must, start("1")),
				choice("signing", "Who signs", []string{"any: Any one", "two: Any two", "all: All"}, must),
				amount("all_above", "Above this amount all sign", hint("Empty: the same rule for every amount")),
				yesNo("signers", "People who are no owners can sign", hint("For companies and groups")),
				yesNo("guardian", "Needs a parent or guardian"), number("guardian_until", "The guardian acts until the age of", 1, 30, must, when("guardian=true"), start("18"))),
			section("Who can open",
				yesNo("person", "Person", start("true")), yesNo("company", "Company"), yesNo("group", "Group"),
				number("age_least", "Youngest age", 0, 120, people), number("age_most", "Oldest age", 0, 120, people),
				text("gender", "Only for this gender", 40, people, hint("As in the code list. Empty: for all")),
				text("classification", "Only for this classification", 60, hint("As in the code list, for example Student. Empty: for all")),
				number("level_least", "Lowest client level", 0, 9)),
			section("Money rules",
				choice("withdraw", "Money can be taken out", []string{"any: Any time", "notice: After a notice", "loan: When no loan needs it", "goal: When the goal is reached"}, must),
				number("notice_days", "Days of notice", 1, 366, must, when("withdraw=notice")),
				amount("balance_most", "Highest balance"), number("withdrawals_month", "Most withdrawals in a month", 1, 1000)),
			section("Services", yesNo("wallet", "Mobile wallet", hint("It belongs to the phone number of one person, who opens it in the app. One for each client and currency")), yesNo("cheques", "Cheques"), yesNo("standing", "Standing instructions", start("true")), yesNo("secures", "Can be security for a loan", start("true")))},
		Sample: []field{number("owners", "Owners", 1, 20, must, start("1"))}},
		check: checkAccountType, try: tryAccountType}
}

func checkAccountType(_ *reader, c content) error {
	for _, names := range [][]string{{"owners_least", "owners_most"}, {"age_least", "age_most"}} {
		if err := order(c, names...); err != nil {
			return err
		}
	}
	if !c.yes("person") && !c.yes("company") && !c.yes("group") {
		return wrong("content.person", "field_missing", "somebody must be able to open it")
	}
	if c.yes("guardian") && !c.yes("person") {
		return wrong("content.guardian", "field_wrong", "only a person has a guardian")
	}
	if c.yes("wallet") && (!c.yes("person") || c.yes("company") || c.yes("group") || c.number("owners_most") != 1 || c.yes("signers") || c.yes("guardian") || c.text("withdraw") != "any") {
		return wrong("content.wallet", "wallet_rules", "a mobile wallet belongs to one person alone, who can take the money out at any time")
	}
	if c.text("signing") != "any" && c.number("owners_most") < 2 && !c.yes("signers") {
		return wrong("content.signing", "field_wrong", "with one owner and no other signers, one signature must be enough")
	}
	return nil
}

func tryAccountType(_ *reader, c, s content) (out coreapi.ItemResult, err error) {
	owners := decimal.NewFromInt(int64(s.number("owners")))
	if err := within(c, "sample.owners", "owners_least", "owners_most", owners); err != nil {
		return out, err
	}
	need := map[string]string{"any": "1", "two": "2", "all": owners.String()}
	if c.text("signing") == "two" && s.number("owners") == 1 && !c.yes("signers") {
		need["two"] = "1"
	}
	out.Facts = []coreapi.ItemFact{fact("Signatures needed", need[c.text("signing")])}
	if c.has("all_above") {
		out.Facts = append(out.Facts, fact("Above "+c.decimal("all_above").String(), "all"))
	}
	return out, nil
}

// AccountType is an account type for the module that keeps accounts.
type AccountType struct {
	Name                       string
	OwnersLeast, OwnersMost    int
	Signing                    string // any, two or all
	AllAbove                   decimal.Decimal
	Signers                    bool
	GuardianUntil              int // zero: no guardian
	Person, Company, Group     bool
	AgeLeast, AgeMost          int
	Gender, Classification     string
	LevelLeast                 int
	Withdraw                   string // any, notice, loan or goal
	NoticeDays                 int
	BalanceMost                decimal.Decimal
	WithdrawalsMonth           int
	Cheques, Standing, Secures bool
	Wallet                     bool // it belongs to the phone number of the client
}

// plainType counts for a product that names no type.
var plainType = AccountType{OwnersLeast: 1, OwnersMost: 1, Signing: "any", Person: true, Company: true, Group: true, Withdraw: "any", Standing: true, Secures: true}

// Tax is one tax. The client pays it, or, when From is set, the institution
// pays it out of that ledger account.
type Tax struct {
	Name     string
	Percent  decimal.Decimal
	From, To uuid.UUID
}

// Taxes are those of the client and those of the institution.
type Taxes struct{ Client, Own []Tax }

// Charge is a charge of an account.
type Charge struct {
	ID       uuid.UUID
	Name     string
	When     string // opening, monthly, yearly, withdrawal, overdraft, missed or closing; for shares purchase, redeem or activation
	Months   int    // for monthly
	Income   uuid.UUID
	Currency string
	Percent  bool // of an amount
	Taxes    Taxes
	cost     func(amount decimal.Decimal) decimal.Decimal
}

// Cost works out a charge and its taxes, each rounded by itself.
// It counts only the taxes of the client.
func (c Charge) Cost(rounding calculation.Rounding, on decimal.Decimal) (cost decimal.Decimal, taxes []decimal.Decimal, all decimal.Decimal) {
	cost = c.cost(on)
	taxes, tax := rounding.Taxes(cost, percents(c.Taxes.Client))
	return cost, taxes, cost.Add(tax)
}

func percents(list []Tax) []decimal.Decimal {
	out := make([]decimal.Decimal, len(list))
	for n, t := range list {
		out[n] = t.Percent
	}
	return out
}

// AccountBooks are the ledger accounts of a product.
type AccountBooks struct {
	Control, Reference, Expense, Payable, Fees uuid.UUID
	Overdraft, OverdraftIncome, Unclaimed      uuid.UUID
}

// AccountTerms is a savings or deposit product as it counts on one day.
type AccountTerms struct {
	Product       uuid.UUID
	Name, Kind    string
	Description   string
	Code, Version int
	Currency      money.Currency
	Rule          calculation.Rule // a deposit takes its rate from Rate
	Taxes         Taxes            // on interest
	Charges       []Charge
	Books         AccountBooks
	Type          AccountType

	// Savings.
	Open          bool // for new accounts
	OpeningLeast  decimal.Decimal
	BalanceLeast  decimal.Decimal // zero when it is not enforced
	OverdraftMost decimal.Decimal // zero: no overdraft
	TransferFee   bool            // a transfer costs as much as a withdrawal
	Lock          int
	LockUnit      calculation.Unit
	// Days without use, or zero.
	Inactive, Dormant, Unclaimed int

	Deposit *Deposits // nothing for savings
}

// idsOf gives the products of a kind by their names.
func idsOf(ctx context.Context, q database.Querier, kind string) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `SELECT id FROM products.item WHERE kind = $1 ORDER BY lower(name)`, kind)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// AccountProducts gives every savings or deposit product that counts on a
// day, also those that take no new accounts.
func AccountProducts(ctx context.Context, q database.Querier, kind string, on day.Date) ([]AccountTerms, error) {
	ids, err := idsOf(ctx, q, kind)
	if err != nil {
		return nil, err
	}
	out := []AccountTerms{}
	for _, id := range ids {
		t, _, err := TermsOf(ctx, q, id, on)
		if err != nil {
			return nil, err
		}
		if t.Version > 0 {
			out = append(out, t)
		}
	}
	return out, nil
}

var accountKinds = []string{Savings, FixedDeposit, RecurringDeposit}

// TermsOf gives the terms of a product on a day. A closed product still says
// how its accounts go on, but it is not open for new ones. Version zero in the
// answer: it does not count yet.
func TermsOf(ctx context.Context, q database.Querier, id uuid.UUID, on day.Date) (t AccountTerms, open bool, err error) {
	r := newReader(ctx, q, false, uuid.Nil)
	r.on = on
	found, err := r.counting(id)
	if err != nil || len(found) == 0 || !slices.Contains(accountKinds, found[0].kind) {
		return t, false, err
	}
	t, err = r.accountTerms(found[0])
	return t, t.Open, err
}

func (r *reader) accountTerms(s stored) (t AccountTerms, err error) {
	c := content(s.Content)
	currency, err := organisation.Currency(r.ctx, r.q, c.text("currency"))
	if err != nil {
		return t, err
	}
	r.takes(currency)
	t = AccountTerms{Product: s.Id, Name: s.Name, Kind: s.kind, Version: s.Version, Currency: currency, Type: plainType, Description: c.text("description")}
	if s.Code != nil {
		t.Code = *s.Code
	}
	if t.Taxes, err = r.taxList(c.id("tax_group")); err != nil {
		return t, err
	}
	t.Books = AccountBooks{Control: c.id("control"), Reference: c.id("reference"), Expense: c.id("interest_expense"), Payable: c.id("interest_payable"), Fees: c.id("fee_income"),
		Overdraft: c.id("overdraft_portfolio"), OverdraftIncome: c.id("overdraft_income"), Unclaimed: c.id("unclaimed")}
	t.Rule = calculation.Rule{Bands: []calculation.Band{{Rate: c.decimal("rate")}}, Basis: calculation.EachDay, Least: c.decimal("balance_for_interest"),
		Compounded: calculation.Period(c.text("compounding")), Posted: calculation.Period(c.text("posted")), Calendar: s.kind == Savings,
		YearDays: yearDaysOf(c), Taxes: percents(t.Taxes.Client), OverdraftRate: c.decimal("overdraft_rate"), Rounding: calculation.Rounding{Decimals: int32(r.places), HalfEven: r.halfEven}}
	if c.text("calculated_on") == "average" {
		t.Rule.Basis = calculation.Average
	}
	t.OpeningLeast, t.TransferFee = c.decimal("opening_least"), c.yes("transfer_fee")
	if c.yes("balance_enforced") {
		t.BalanceLeast = c.decimal("balance_least")
	}
	if c.yes("overdraft") {
		t.OverdraftMost = c.decimal("overdraft_limit")
	}
	if t.Lock, t.LockUnit = c.number("lock_in"), calculation.Unit(c.text("lock_in_unit")); s.kind != Savings {
		t.LockUnit = calculation.Unit(c.text("term_unit"))
	}
	if c.yes("dormancy") {
		t.Inactive, t.Dormant, t.Unclaimed = c.number("days_inactive"), c.number("days_dormant"), c.number("days_unclaimed")
	}
	for _, id := range c.ids("charges") {
		ch, err := r.chargeOf(id, t.Books.Fees, "savings", "client")
		if err != nil {
			return t, err
		}
		if ch != nil {
			t.Charges = append(t.Charges, *ch)
		}
	}
	if id := c.id("account_type"); id != uuid.Nil {
		found, err := r.anyVersion(id)
		if err != nil {
			return t, err
		}
		if found != nil {
			t.Type = typeOf(found.Name, content(found.Content))
		}
	}
	t.Deposit = depositsOf(s.kind, c)
	t.Open = s.Status == coreapi.ItemActive
	return t, nil
}

// chargeOf gives a charge on what is named: a client pays from an account. Its money goes to its own account in
// the ledger, or to the one of the product.
func (r *reader) chargeOf(id, fees uuid.UUID, on ...string) (*Charge, error) {
	found, err := r.anyVersion(id)
	if err != nil || found == nil {
		return nil, err
	}
	c := content(found.Content)
	out := Charge{ID: id, Name: found.Name, When: c.text("savings_when"), Months: max(c.number("every_months"), 1), Income: c.id("income_account"), Currency: c.text("currency"), Percent: c.text("type") != "flat",
		cost: func(on decimal.Decimal) decimal.Decimal { return r.cost(c, on, decimal.Zero, decimal.Zero) }}
	if out.Income == uuid.Nil {
		out.Income = fees
	}
	to := c.text("applies_to")
	if !slices.Contains(on, to) {
		return nil, nil
	}
	if to == "shares" {
		out.When = c.text("shares_when")
	}
	out.Taxes, err = r.taxList(c.id("tax_group"))
	return &out, err
}

// AccountCharge gives one charge as it counts on a day for an account with
// these terms, or nothing when it is no charge for this account.
func AccountCharge(ctx context.Context, q database.Querier, id uuid.UUID, on day.Date, t AccountTerms) (*Charge, error) {
	r := newReader(ctx, q, false, uuid.Nil)
	r.on = on
	r.takes(t.Currency)
	c, err := r.chargeOf(id, t.Books.Fees, "savings", "client")
	if err != nil || c == nil || c.Currency != t.Currency.Code() {
		return nil, err
	}
	return c, nil
}

func typeOf(name string, c content) AccountType {
	t := AccountType{Name: name, OwnersLeast: c.number("owners_least"), OwnersMost: c.number("owners_most"), Signing: c.text("signing"), AllAbove: c.decimal("all_above"), Signers: c.yes("signers"),
		Person: c.yes("person"), Company: c.yes("company"), Group: c.yes("group"), AgeLeast: c.number("age_least"), AgeMost: c.number("age_most"), Gender: c.text("gender"),
		Classification: c.text("classification"), LevelLeast: c.number("level_least"), Withdraw: c.text("withdraw"), NoticeDays: c.number("notice_days"), BalanceMost: c.decimal("balance_most"),
		WithdrawalsMonth: c.number("withdrawals_month"), Cheques: c.yes("cheques"), Standing: c.yes("standing"), Secures: c.yes("secures"), Wallet: c.yes("wallet")}
	if c.yes("guardian") {
		t.GuardianUntil = c.number("guardian_until")
	}
	return t
}

// anyVersion gives the version that counts on the day of the reader, also of
// a closed record: accounts that are open go on with it.
func (r *reader) anyVersion(id uuid.UUID) (*coreapi.Item, error) {
	found, err := r.counting(id)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0].Item, nil
}

func (r *reader) taxList(group uuid.UUID) (out Taxes, err error) {
	if group == uuid.Nil {
		return out, nil
	}
	g, err := r.anyVersion(group)
	if err != nil || g == nil {
		return out, err
	}
	for _, id := range content(g.Content).ids("components") {
		t, err := r.anyVersion(id)
		if err != nil {
			return out, err
		}
		if t == nil {
			continue
		}
		c := content(t.Content)
		if x := (Tax{Name: t.Name, Percent: c.decimal("percent"), From: c.id("debit_account"), To: c.id("credit_account")}); x.From == uuid.Nil {
			out.Client = append(out.Client, x)
		} else {
			out.Own = append(out.Own, x)
		}
	}
	return out, nil
}

// RuleChanges gives the days after one and until another on which the terms
// of a product can be different: its own versions and those of its taxes.
func RuleChanges(ctx context.Context, q database.Querier, product uuid.UUID, after, until day.Date) (days []day.Date, err error) {
	rows, err := q.Query(ctx, `
		WITH RECURSIVE all_used (id) AS (
			SELECT $1::uuid UNION SELECT u.used_id FROM all_used a JOIN products.uses_item u ON u.item_id = a.id
		) SELECT DISTINCT v.starts_on FROM products.version v WHERE v.item_id IN (SELECT id FROM all_used) AND v.status <> 'draft' AND v.starts_on > $2 AND v.starts_on < $3 ORDER BY 1`, product, after, until)
	if err != nil {
		return nil, err
	}
	var d day.Date
	for rows.Next() {
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		days = append(days, d)
	}
	return days, rows.Err()
}

// Named gives the products of some kinds by their names and short names, in
// small letters.
func Named(ctx context.Context, q database.Querier, kinds ...string) (map[string]uuid.UUID, error) {
	rows, err := q.Query(ctx, `SELECT id, lower(name), lower(coalesce(short_name, name)) FROM products.item WHERE kind = ANY($1)`, kinds)
	if err != nil {
		return nil, err
	}
	out, shorts := map[string]uuid.UUID{}, map[string]uuid.UUID{}
	var id uuid.UUID
	var name, short string
	if _, err := pgx.ForEachRow(rows, []any{&id, &name, &short}, func() error { out[name], shorts[short] = id, id; return nil }); err != nil {
		return nil, err
	}
	for short, id := range shorts {
		if _, there := out[short]; !there {
			out[short] = id
		}
	}
	return out, nil
}

// ControlAccounts gives the accounts in the ledger that hold the savings and
// deposits of clients, also those that a product had earlier.
func ControlAccounts(ctx context.Context, q database.Querier) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT (content->>'control')::uuid FROM products.version WHERE content->>'control' IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}
