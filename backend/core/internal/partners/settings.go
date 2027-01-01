package partners

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"golang.org/x/crypto/ssh"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
)

// directions says which way money can go in each service, seen from the
// account of our client. A reversal always may bring money back, so nobody can
// set it otherwise.
var directions = map[coreapi.PartnerServiceName][]coreapi.PartnerDirection{
	coreapi.ServiceNameCheck:  {coreapi.DirectionNone},
	coreapi.ServiceSend:       {coreapi.DirectionDebit},
	coreapi.ServiceReceive:    {coreapi.DirectionCredit},
	coreapi.ServiceStatus:     {coreapi.DirectionNone},
	coreapi.ServiceReverse:    {coreapi.DirectionNone},
	coreapi.ServiceAskPayment: {coreapi.DirectionCredit},
	coreapi.ServiceBalance:    {coreapi.DirectionNone},
	coreapi.ServiceStatement:  {coreapi.DirectionNone},
	coreapi.ServiceBill:       {coreapi.DirectionDebit},
	coreapi.ServiceQr:         {coreapi.DirectionDebit, coreapi.DirectionCredit, coreapi.DirectionBoth},
	// What a list of aliases is asked and told.
	coreapi.ServiceAliasFind: {coreapi.DirectionNone}, coreapi.ServiceAliasAdd: {coreapi.DirectionNone}, coreapi.ServiceAliasChange: {coreapi.DirectionNone}, coreapi.ServiceAliasRemove: {coreapi.DirectionNone}, coreapi.ServiceAliasMove: {coreapi.DirectionNone},
}

// directionOf joins the directions of all services that are on.
func directionOf(services []coreapi.PartnerService) coreapi.PartnerDirection {
	out, in := false, false
	for _, s := range services {
		if s.IsOn {
			out = out || s.Direction == coreapi.DirectionDebit || s.Direction == coreapi.DirectionBoth
			in = in || s.Direction == coreapi.DirectionCredit || s.Direction == coreapi.DirectionBoth
		}
	}
	switch {
	case out && in:
		return coreapi.DirectionBoth
	case out:
		return coreapi.DirectionDebit
	case in:
		return coreapi.DirectionCredit
	}
	return coreapi.DirectionNone
}

// accountKinds says what kind of ledger account fits each use.
var accountKinds = map[coreapi.PartnerAccountName][]coreapi.LedgerKind{
	coreapi.AccountClearingOut:      {coreapi.Liability},
	coreapi.AccountClearingIn:       {coreapi.Asset},
	coreapi.AccountWithPartner:      {coreapi.Asset},
	coreapi.AccountPartnerDeposit:   {coreapi.Liability},
	coreapi.AccountBank:             {coreapi.Asset},
	coreapi.AccountFeeIncome:        {coreapi.Income},
	coreapi.AccountCommissionIncome: {coreapi.Income},
	coreapi.AccountCommissionCost:   {coreapi.Expense},
	coreapi.AccountPartnerToPay:     {coreapi.Liability},
	coreapi.AccountTaxToPay:         {coreapi.Liability},
	coreapi.AccountDifferences:      {coreapi.Asset, coreapi.Liability},
}

func positive(text string) bool {
	d, err := money.ParseDecimal(text)
	return err == nil && d.IsPositive()
}

// neededAccounts are those that the payments of these settings will book on.
func neededAccounts(s coreapi.PartnerSettings) []coreapi.PartnerAccountName {
	list := []coreapi.PartnerAccountName{coreapi.AccountDifferences}
	need := func(when bool, names ...coreapi.PartnerAccountName) {
		for _, n := range names {
			if when && !slices.Contains(list, n) {
				list = append(list, n)
			}
		}
	}
	way := directionOf(s.Services)
	if way == coreapi.DirectionDebit || way == coreapi.DirectionBoth {
		need(true, coreapi.AccountClearingOut, coreapi.AccountBank)
		need(s.Money.Out == coreapi.SettleWithPartner, coreapi.AccountWithPartner)
		need(s.Money.Out == coreapi.SettleWithUs, coreapi.AccountPartnerDeposit)
	}
	if way == coreapi.DirectionCredit || way == coreapi.DirectionBoth {
		need(true, coreapi.AccountClearingIn, coreapi.AccountBank)
		need(s.Money.In == coreapi.SettleWithPartner, coreapi.AccountWithPartner)
		need(s.Money.In == coreapi.SettleWithUs, coreapi.AccountPartnerDeposit)
	}
	for _, f := range s.Fees.Steps {
		need(positive(f.Client), coreapi.AccountFeeIncome)
		need(positive(f.Client) && positive(s.Fees.TaxPercent), coreapi.AccountTaxToPay)
		need(positive(f.Partner), coreapi.AccountCommissionCost, coreapi.AccountPartnerToPay)
	}
	need(positive(s.Fees.CommissionPercent), coreapi.AccountCommissionIncome)
	return list
}

// missing says what must be filled in before tests with the partner can begin.
func missing(p coreapi.Partner, s *coreapi.PartnerSettings) []coreapi.PartnerFullMissing {
	list := []coreapi.PartnerFullMissing{}
	if p.ContractFrom == nil {
		list = append(list, coreapi.MissContract)
	}
	if s == nil {
		return append(list, coreapi.MissSettings)
	}
	if s.Connection.Type != coreapi.ConnectSimulator && (s.Connection.TestAddress == "" || s.Connection.LiveAddress == "") {
		list = append(list, coreapi.MissAddress)
	}
	if directionOf(s.Services) == coreapi.DirectionNone {
		list = append(list, coreapi.MissServices)
	}
	if slices.ContainsFunc(neededAccounts(*s), func(n coreapi.PartnerAccountName) bool {
		for _, a := range s.Money.Accounts {
			if a.Name == n {
				return false
			}
		}
		return true
	}) {
		list = append(list, coreapi.MissAccounts)
	}
	// Without a code for "paid" every payment would stay open.
	if s.Connection.Type != coreapi.ConnectSimulator && slices.ContainsFunc(s.Services, func(v coreapi.PartnerService) bool {
		return v.IsOn && v.Direction != coreapi.DirectionNone && !slices.ContainsFunc(v.Answers, func(a coreapi.PartnerAnswer) bool { return a.Result == coreapi.AnswerPaid })
	}) {
		list = append(list, coreapi.MissCodes)
	}
	return list
}

func wrong(field, message string) error { return httpapi.Wrong(field, "value_wrong", message) }

// check refuses settings that can never work. What is only not filled in yet
// is allowed, and missing names it.
func check(ctx context.Context, q database.Querier, s *coreapi.PartnerSettings, live bool) error {
	if err := checkConnection(s.Connection, live); err != nil {
		return err
	}
	if err := checkServices(s.Services, s.Connection.Type); err != nil {
		return err
	}
	currency, err := organisation.ActiveCurrency(ctx, q, "settings.money.currency", s.Money.Currency)
	if err != nil {
		return err
	}
	if err := checkMoney(ctx, q, s.Money, currency); err != nil {
		return err
	}
	if err := checkLimits(s.Limits, currency); err != nil {
		return err
	}
	if err := checkFees(s.Fees, currency); err != nil {
		return err
	}
	return checkBills(s, currency)
}

func checkConnection(c coreapi.PartnerConnection, live bool) error {
	if c.Type == coreapi.ConnectSimulator {
		if live {
			return httpapi.Wrong("settings.connection.type", "simulator_live", "a partner that we play ourselves cannot be used here, because real money moves")
		}
		return nil
	}
	if c.Joined == coreapi.JoinedSponsor && (c.Sponsor == nil || strings.TrimSpace(*c.Sponsor) == "") {
		return httpapi.Wrong("settings.connection.sponsor", "field_missing", "which bank do we take part through?")
	}
	for field, address := range map[string]string{"test_address": c.TestAddress, "live_address": c.LiveAddress} {
		if address != "" && !rightAddress(c.Type, address) {
			return httpapi.Wrong("settings.connection."+field, "address_form", "this address does not fit the kind of connection: "+addressForm[c.Type]+", without a user name or password")
		}
	}
	if c.TestAddress != "" && c.TestAddress == c.LiveAddress {
		return httpapi.Wrong("settings.connection.live_address", "address_twice", "the test address and the live address must be different, or a test could move real money")
	}
	if c.SignIn == coreapi.SignInOauth2 && (c.TokenPath == nil || !strings.HasPrefix(*c.TokenPath, "/")) {
		return httpapi.Wrong("settings.connection.token_path", "field_missing", "where does this partner give its tokens? It begins with /")
	}
	for _, a := range c.AllowedAddresses {
		if p, err := netip.ParsePrefix(a); err != nil || p != p.Masked() || p.Bits() < 8 {
			return wrong("settings.connection.allowed_addresses", a+" is no network, such as 196.188.0.0/24")
		}
	}
	if c.Type == coreapi.ConnectFiles {
		return checkFiles(c)
	}
	if c.DailyFiles != nil && len(*c.DailyFiles) > 0 {
		return wrong("settings.connection.daily_files", "only a connection for files has files")
	}
	return nil
}

// checkFiles: a server for files is known by its key, and lets us in with a
// password or with our key.
func checkFiles(c coreapi.PartnerConnection) error {
	if c.HostKey == nil || strings.TrimSpace(*c.HostKey) == "" {
		return httpapi.Wrong("settings.connection.host_key", "field_missing", "without the public key of the server we cannot know that it is the right one")
	}
	if _, _, _, _, err := ssh.ParseAuthorizedKey([]byte(*c.HostKey)); err != nil {
		return wrong("settings.connection.host_key", "a public key begins with ssh-ed25519 or ssh-rsa, as the partner sends it")
	}
	if c.SignIn != coreapi.SignInPassword && c.SignIn != coreapi.SignInKey {
		return wrong("settings.connection.sign_in", "a server for files takes a user with a password, or a key")
	}
	if c.Signed {
		return wrong("settings.connection.signed", "files are not signed")
	}
	seen := map[coreapi.PartnerFileKind]bool{}
	if c.DailyFiles == nil {
		return nil
	}
	for n, f := range *c.DailyFiles {
		at := fmt.Sprintf("settings.connection.daily_files.%d.path", n)
		if seen[f.Kind] {
			return httpapi.Wrong(at, "service_twice", "this file is here twice")
		}
		seen[f.Kind] = true
		if name := strings.NewReplacer("{date}", "x", "{date_compact}", "x").Replace(f.Path); !filePath(name) {
			return wrong(at, "a path begins with / and has no spaces; {date} or {date_compact} can stand in it")
		}
	}
	return nil
}

func filePath(text string) bool { return pathText.MatchString(text) && path.Clean(text) == text }

// checkFileService: a payment leaves a file, and the answer is a file too.
func checkFileService(s coreapi.PartnerService, at func(string) string) error {
	if !slices.Contains([]coreapi.PartnerServiceName{coreapi.ServiceSend, coreapi.ServiceBill, coreapi.ServiceReverse, coreapi.ServiceStatus, coreapi.ServiceReceive}, s.Service) {
		return wrong(at("service"), "this service needs an answer at once, which files cannot give")
	}
	if s.Service == coreapi.ServiceReceive {
		return nil
	}
	paths := map[string]string{"path": s.Path}
	if s.AnswerPath != nil && *s.AnswerPath != "" {
		paths["answer_path"] = *s.AnswerPath
	}
	for field, text := range paths {
		if !filePath(inPath.ReplaceAllString(text, "x")) {
			return wrong(at(field), "a path begins with / and has no spaces")
		}
		for _, name := range inPath.FindAllStringSubmatch(text, -1) {
			if !coreapi.PartnerOurField(name[1]).Valid() {
				return wrong(at(field), name[1]+" is none of our fields")
			}
		}
	}
	// Two payments in one file name would be one payment.
	name := "{reference}"
	if s.Service == coreapi.ServiceStatus {
		name = "{first_reference}"
	}
	if !strings.Contains(s.Path, name) {
		return wrong(at("path"), "each payment needs a file of its own, so "+name+" has to stand in the name")
	}
	return nil
}

const webAddress = "https:// and a name"

var addressForm = map[coreapi.PartnerConnectionType]string{
	coreapi.ConnectJson: webAddress, coreapi.ConnectXml: webAddress, coreapi.ConnectIso20022: webAddress,
	coreapi.ConnectIso8583: "a name or number of a server, a colon and a port", coreapi.ConnectFiles: "sftp:// and a name",
}

func rightAddress(kind coreapi.PartnerConnectionType, address string) bool {
	if kind == coreapi.ConnectIso8583 {
		host, port, err := net.SplitHostPort(address)
		n, wrong := strconv.ParseUint(port, 10, 16)
		return err == nil && wrong == nil && n > 0 && host != "" && !strings.ContainsAny(host, "/@? ")
	}
	scheme := "https"
	if kind == coreapi.ConnectFiles {
		scheme = "sftp"
	}
	u, err := url.Parse(address)
	return err == nil && u.Scheme == scheme && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == ""
}

var (
	inPath   = regexp.MustCompile(`\{([^{}]*)\}`)
	pathText = regexp.MustCompile(`^/[A-Za-z0-9/._~?=&-]*$`)
	// secretName finds fields that must come from the Vault. The settings are
	// seen by many and copied between systems.
	secretName = regexp.MustCompile(`(?i)(password|passwd|secret|api[_-]?key|token|(^|[._/-])pin$)`)
)

func checkServices(services []coreapi.PartnerService, kind coreapi.PartnerConnectionType) error {
	seen := map[coreapi.PartnerServiceName]bool{}
	for n, s := range services {
		at := func(field string) string { return fmt.Sprintf("settings.services.%d.%s", n, field) }
		if seen[s.Service] {
			return httpapi.Wrong(at("service"), "service_twice", "this service is here twice")
		}
		seen[s.Service] = true
		if !slices.Contains(directions[s.Service], s.Direction) {
			return httpapi.Wrong(at("direction"), "direction_wrong", "money cannot go this way in this service")
		}
		if s.IsOn && (s.Direction == coreapi.DirectionDebit || s.Direction == coreapi.DirectionBoth) && len(s.Channels) == 0 {
			return httpapi.Wrong(at("channels"), "field_missing", "where can clients use this service?")
		}
		web := kind == coreapi.ConnectJson || kind == coreapi.ConnectXml || kind == coreapi.ConnectIso20022
		if web {
			if s.Method != "GET" && s.Method != "POST" && s.Method != "PUT" {
				return wrong(at("method"), "GET, POST or PUT")
			}
			if !pathText.MatchString(inPath.ReplaceAllString(s.Path, "x")) || strings.Contains(s.Path, "..") || strings.HasPrefix(s.Path, "//") {
				return wrong(at("path"), "a path begins with / and has no spaces")
			}
			for _, name := range inPath.FindAllStringSubmatch(s.Path, -1) {
				if !coreapi.PartnerOurField(name[1]).Valid() {
					return wrong(at("path"), name[1]+" is none of our fields")
				}
			}
		}
		if kind == coreapi.ConnectFiles && s.IsOn {
			if err := checkFileService(s, at); err != nil {
				return err
			}
		}
		theirs := map[string]bool{}
		for m, f := range s.Fields {
			field := at(fmt.Sprintf("fields.%d.theirs", m))
			if (f.Ours == nil) == (f.Fixed == nil) {
				return wrong(field, "a field gets either one of our fields or a fixed value")
			}
			if theirs[f.Theirs] {
				return httpapi.Wrong(field, "field_twice", f.Theirs+" is filled in twice")
			}
			theirs[f.Theirs] = true
			if f.Fixed != nil && secretName.MatchString(f.Theirs) {
				return httpapi.Wrong(field, "secret_in_settings", "passwords and keys do not belong here; they are kept in the secrets vault")
			}
		}
		codes := map[string]bool{}
		for m, a := range s.Answers {
			if codes[a.Theirs] {
				return httpapi.Wrong(at(fmt.Sprintf("answers.%d.theirs", m)), "answer_twice", "the code "+a.Theirs+" is here twice")
			}
			codes[a.Theirs] = true
		}
	}
	return nil
}

// amounts reads several amounts that may not be below zero.
type amounts struct {
	currency money.Currency
	err      error
}

func (a *amounts) read(field, text string) decimal.Decimal {
	got, err := money.Parse(text, a.currency)
	if a.err == nil && (err != nil || got.IsNegative()) {
		a.err = wrong(field, "this is no amount in "+a.currency.Code())
	}
	return got.Decimal()
}

func (a *amounts) maybe(field string, text *string) *decimal.Decimal {
	if text == nil {
		return nil
	}
	d := a.read(field, *text)
	return &d
}

func checkMoney(ctx context.Context, q database.Querier, m coreapi.PartnerMoney, currency money.Currency) error {
	a := amounts{currency: currency}
	a.read("settings.money.largest_open", m.LargestOpen)
	warn, load, stop := a.maybe("settings.money.warn_at", m.WarnAt), a.maybe("settings.money.load_at", m.LoadAt), a.maybe("settings.money.stop_at", m.StopAt)
	if a.err != nil {
		return a.err
	}
	if m.Out == coreapi.SettleWithPartner {
		if warn == nil || load == nil || stop == nil {
			return httpapi.Wrong("settings.money.warn_at", "field_missing", "money that lies with the partner needs three levels: warn, load and stop")
		}
		if warn.LessThan(*load) || load.LessThan(*stop) {
			return httpapi.Wrong("settings.money.warn_at", "levels_order", "the warning comes first, then the loading, and the stop last")
		}
	}
	if (m.Out == coreapi.SettleNet || m.In == coreapi.SettleNet) && len(m.SettleAt) == 0 {
		return httpapi.Wrong("settings.money.settle_at", "field_missing", "at what time is one sum settled?")
	}
	seen := map[coreapi.PartnerAccountName]bool{}
	byAccount := map[uuid.UUID]bool{}
	for n, x := range m.Accounts {
		field := fmt.Sprintf("settings.money.accounts.%d.account_id", n)
		if seen[x.Name] {
			return httpapi.Wrong(field, "use_twice", "this use has two accounts")
		}
		seen[x.Name] = true
		if byAccount[x.AccountId] {
			return httpapi.Wrong(field, "use_twice", "each use needs an account of its own, or the sums cannot be told apart")
		}
		byAccount[x.AccountId] = true
		ok, err := ledger.Usable(ctx, q, x.AccountId, accountKinds[x.Name])
		if err != nil {
			return err
		}
		if !ok {
			return httpapi.Wrong(field, "use_kind", "this account does not fit: it must be open, no header, and of the right kind")
		}
	}
	return nil
}

func checkLimits(l coreapi.PartnerLimits, currency money.Currency) error {
	a := amounts{currency: currency}
	least, most := a.read("settings.limits.least", l.Least), a.read("settings.limits.most", l.Most)
	client, all := a.read("settings.limits.client_day", l.ClientDay), a.read("settings.limits.partner_day", l.PartnerDay)
	switch {
	case a.err != nil:
		return a.err
	case !least.IsPositive():
		return wrong("settings.limits.least", "the smallest payment is above zero")
	case most.LessThan(least):
		return httpapi.Wrong("settings.limits.most", "limits_order", "the largest payment is below the smallest")
	case client.LessThan(most):
		return httpapi.Wrong("settings.limits.client_day", "limits_order", "a client could not make the largest payment in one day")
	case all.LessThan(client):
		return httpapi.Wrong("settings.limits.partner_day", "limits_order", "one client could not use the limit of a day")
	// Both have the form 08:00, so their order as texts is right.
	case l.Until <= l.From:
		return httpapi.Wrong("settings.limits.until", "hours_order", "the last hour comes before the first")
	case l.LastTime != nil && (*l.LastTime < l.From || *l.LastTime > l.Until):
		return httpapi.Wrong("settings.limits.last_time", "hours_order", "the last time for the same day lies outside the hours")
	}
	return nil
}

func checkFees(f coreapi.PartnerFees, currency money.Currency) error {
	a := amounts{currency: currency}
	before := decimal.Zero
	for n, s := range f.Steps {
		at := fmt.Sprintf("settings.fees.steps.%d.", n)
		until := a.read(at+"until", s.Until)
		a.read(at+"client", s.Client)
		a.read(at+"partner", s.Partner)
		if a.err != nil {
			return a.err
		}
		if !until.GreaterThan(before) {
			return httpapi.Wrong(at+"until", "fee_steps_order", "each step ends above the one before")
		}
		before = until
	}
	return nil
}

func readsAmount(s *coreapi.PartnerSettings) bool {
	v := Service(*s, coreapi.ServiceNameCheck)
	return v != nil && (s.Connection.Type == coreapi.ConnectSimulator || slices.ContainsFunc(v.Reads, func(r coreapi.PartnerRead) bool { return r.What == coreapi.ReadAmount }))
}

func checkBills(s *coreapi.PartnerSettings, currency money.Currency) error {
	on := slices.ContainsFunc(s.Services, func(v coreapi.PartnerService) bool { return v.IsOn && v.Service == coreapi.ServiceBill })
	b := s.Bills
	if b == nil {
		if on {
			return httpapi.Wrong("settings.bills", "field_missing", "the bill service needs to know how the bills of this partner look")
		}
		return nil
	}
	a := amounts{currency: currency}
	least, most := a.maybe("settings.bills.least", b.Least), a.maybe("settings.bills.most", b.Most)
	charge := a.maybe("settings.bills.late_charge", b.LateCharge)
	switch {
	case a.err != nil:
		return a.err
	case b.NumberMost < b.NumberLeast:
		return wrong("settings.bills.number_most", "the longest number is shorter than the shortest")
	case least != nil && most != nil && most.LessThan(*least):
		return httpapi.Wrong("settings.bills.most", "limits_order", "the largest payment is below the smallest")
	case b.Late == coreapi.LateCharge && (charge == nil || !charge.IsPositive()):
		return httpapi.Wrong("settings.bills.late_charge", "field_missing", "how much is charged for a late bill?")
	case on && b.Arrives == coreapi.BillsLive && !readsAmount(s):
		return wrong("settings.bills.arrives", "a bill is read live with the name check, so that service has to be on and read the amount")
	// What lies ready is paid bill by bill, so there is no settlement to keep it at.
	case on && s.Fees.CommissionKept && positive(s.Fees.CommissionPercent) && s.Money.Out != coreapi.SettleNet && s.Money.Out != coreapi.SettleEach:
		return wrong("settings.fees.commission_kept", "the commission is kept at the settlement, and with this kind of money there is none")
	case b.Arrives == coreapi.BillsOrder && (b.Amount != coreapi.BillExact || b.Late != coreapi.LateAccept):
		return wrong("settings.bills.amount", "an order of a mini app is paid whole, and has no date on which it is late")
	case on && b.Arrives == coreapi.BillsOrder && !slices.Contains(s.Access.May, coreapi.MayOrder):
		return wrong("settings.access.may", "the company sends its orders to us, so it has to be allowed here")
	// Without the bill nobody knows its exact amount.
	case b.Arrives == coreapi.BillsNone && b.Amount != coreapi.BillAny:
		return wrong("settings.bills.amount", "without bills the client chooses the amount")
	}
	return nil
}
