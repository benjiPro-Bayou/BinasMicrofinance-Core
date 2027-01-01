package app

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/imports"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/core/internal/setup"
	"binascore.local/backend/core/internal/watch"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
)

// setupSteps are the 19 steps of a new institution, in their order: what a
// step needs stands before it.
func (a *App) setupSteps() []setup.Step {
	const organization, accounting, users, product, people, system = "Organization", "Accounting", "Access", "Products", "Clients", "System"
	return []setup.Step{
		{Name: "offices", Text: "Create offices", Area: organization, Read: setupOffices},
		{Name: "country", Text: "Choose country and rules", Area: organization, Read: setupCountry,
			Question: "Languages, working week, ID types, and the tax and pension rates are right for this institution."},
		{Name: "currencies", Text: "Base and foreign currencies", Area: organization, Read: setupCurrencies,
			Question: "These are all currencies that the institution works with, and their decimals and rounding are right."},
		{Name: "exchange", Text: "Exchange rules", Area: organization, Read: setupExchange},
		{Name: "calendar", Text: "Set working days and holidays", Area: organization, Read: setupCalendar,
			Question: "The working days are right, and the holidays of the next months are complete."},
		{Name: "employees", Text: "Add employees", Area: organization, Read: setupEmployees},
		{Name: "funds", Text: "Create funds and payment types", Area: organization, Read: setupFunds},
		{Name: "chart", Text: "Chart of accounts", Area: accounting, Read: setupChart,
			Question: "This is the chart of accounts of the institution, not the sample that the system begins with."},
		{Name: "activities", Text: "Map financial activities", Area: accounting, Read: setupActivities,
			Question: "Each activity books on the right account."},
		{Name: "roles", Text: "Create roles", Area: users, Read: setupRoles,
			Question: "Each role may do what its people need for their work, and nothing more."},
		{Name: "users", Text: "Create users", Area: users, Read: setupUsers},
		{Name: "sign_in", Text: "Sign in rules, codes and PIN", Area: users, Read: a.setupSignIn,
			Question: "The rules for passwords, codes and sessions are right."},
		{Name: "charges", Text: "Create charges", Area: product, Read: setupItems("charge", "charge", "charges")},
		{Name: "loans", Text: "Loan products", Area: product, Read: setupItems(products.Loan, "loan product", "loan products")},
		{Name: "savings", Text: "Savings products", Area: product, Read: setupItems(products.Savings, "savings product", "savings products")},
		{Name: "clients", Text: "Client levels, risk and watch lists", Area: people, Read: setupClients,
			Question: "What a client needs, the limits of each level, the points of the risk and the watch lists are right for this institution."},
		{Name: "maker_checker", Text: "Maker checker", Area: users, Read: a.setupChecking,
			Question: "The right people check each kind of change, also when somebody is away."},
		{Name: "jobs", Text: "Nightly jobs", Area: system, Read: a.setupJobs,
			Question: "The day end and the other jobs run at the right time of the night."},
		{Name: "import", Text: "Import opening data", Area: organization, Read: setupImport,
			Question: "There is no old data to bring in now."},
	}
}

// counted says "1 loan product" or "3 loan products".
func counted(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func setupOffices(ctx context.Context, q database.Querier) (f setup.Facts, err error) {
	levels, err := organisation.Levels(ctx, q)
	if err != nil {
		return f, err
	}
	var texts, with []string
	forClients := 0
	for _, l := range levels {
		texts = append(texts, fmt.Sprintf("%s: %d", l.Name, l.Offices))
		if l.HoldsClients {
			with = append(with, l.Name)
			forClients += l.Offices
		}
	}
	f.Found = strings.Join(texts, ", ")
	switch {
	case len(with) == 0:
		f.Miss("No level of offices can have clients.")
	case forClients == 0:
		f.Miss("No office can have clients yet. Add the first one of the level %s.", strings.Join(with, " or "))
	}
	return f, nil
}

func setupCountry(ctx context.Context, q database.Querier) (f setup.Facts, err error) {
	f.Look = true
	list, err := organisation.Countries(ctx, q)
	if err != nil {
		return f, err
	}
	var names []string
	for _, c := range list {
		if c.Status != coreapi.CountryStatusActive {
			continue
		}
		names = append(names, c.Name)
		taxes, err := organisation.Taxes(ctx, q, c.Code)
		if err != nil {
			return f, err
		}
		if len(taxes) == 0 {
			f.Miss("%s has no tax and pension rates.", c.Name)
		}
		if len(c.Rules.IdTypes) == 0 {
			f.Miss("%s has no ID types.", c.Name)
		}
	}
	f.Found = strings.Join(names, ", ")
	if len(names) == 0 {
		f.Miss("No country is in use.")
	}
	return f, nil
}

func setupCurrencies(ctx context.Context, q database.Querier) (f setup.Facts, err error) {
	f.Look = true
	group, others, err := currenciesInUse(ctx, q)
	f.Found = "Base currency " + group
	if len(others) > 0 {
		f.Found += ", also " + strings.Join(others, ", ")
	}
	return f, err
}

// currenciesInUse gives the currency of joint reports and all others.
func currenciesInUse(ctx context.Context, q database.Querier) (group string, others []string, err error) {
	i, err := organisation.Institution(ctx, q)
	if err != nil {
		return "", nil, err
	}
	list, err := organisation.Currencies(ctx, q)
	for _, c := range list {
		if c.Status == coreapi.CurrencyStatusActive && c.Code != i.GroupCurrency {
			others = append(others, c.Code)
		}
	}
	return i.GroupCurrency, others, err
}

func setupExchange(ctx context.Context, q database.Querier) (f setup.Facts, err error) {
	_, others, err := currenciesInUse(ctx, q)
	if len(others) == 0 {
		f.Found = "Not needed with one currency"
		return f, err
	}
	f.Found = "No rates yet for " + strings.Join(others, ", ")
	f.Later = "currency exchange"
	return f, err
}

func setupCalendar(ctx context.Context, q database.Querier) (f setup.Facts, err error) {
	f.Look = true
	list, err := organisation.Countries(ctx, q)
	if err != nil {
		return f, err
	}
	for _, c := range list {
		if c.Status != coreapi.CountryStatusActive {
			continue
		}
		var days []string
		for n, works := range c.Rules.WorkingDays {
			if works {
				days = append(days, [...]string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}[n])
			}
		}
		f.Found += c.Name + ": " + strings.Join(days, ", ") + ". "
	}
	limit := 100
	holidays, err := organisation.Holidays(ctx, q, coreapi.ListHolidaysParams{Limit: &limit})
	if err != nil {
		return f, err
	}
	n := 0
	for _, h := range holidays.Items {
		if h.Status == coreapi.HolidayStatusActive {
			n++
		}
	}
	f.Found += counted(n, "holiday ahead", "holidays ahead")
	if n == 0 {
		f.Miss("No holiday from today on is in the calendar.")
	}
	return f, nil
}

func setupEmployees(ctx context.Context, q database.Querier) (f setup.Facts, err error) {
	n, err := organisation.CountEmployees(ctx, q)
	f.Found = counted(n, "employee", "employees")
	if n == 0 {
		f.Miss("Add the first employee, or bring them in from a file.")
	}
	return f, err
}

func setupFunds(ctx context.Context, q database.Querier) (f setup.Facts, err error) {
	funds, err := organisation.Funds(ctx, q)
	if err != nil {
		return f, err
	}
	kinds, err := organisation.PaymentTypes(ctx, q)
	if err != nil {
		return f, err
	}
	var money, ways int
	for _, x := range funds {
		if x.Status == coreapi.FundStatusActive {
			money++
		}
	}
	for _, x := range kinds {
		if x.Status == coreapi.PaymentTypeStatusActive {
			ways++
		}
	}
	f.Found = counted(money, "fund", "funds") + ", " + counted(ways, "payment type", "payment types")
	if money == 0 {
		f.Miss("Add a fund, so that it is clear where the money for loans comes from.")
	}
	if ways == 0 {
		f.Miss("Add a payment type, such as cash.")
	}
	return f, nil
}

func setupChart(ctx context.Context, q database.Querier) (f setup.Facts, err error) {
	f.Look = true
	list, err := ledger.Accounts(ctx, q)
	if err != nil {
		return f, err
	}
	n, of := 0, map[coreapi.LedgerKind]int{}
	for _, x := range list {
		if !x.Header && x.Status == coreapi.LedgerAccountStatusActive {
			n++
			of[x.Kind]++
		}
	}
	f.Found = counted(n, "account", "accounts") + " to book on"
	for _, k := range []struct {
		kind coreapi.LedgerKind
		name string
	}{{coreapi.Asset, "assets"}, {coreapi.Liability, "liabilities"}, {coreapi.Equity, "equity"}, {coreapi.Income, "income"}, {coreapi.Expense, "expenses"}} {
		if of[k.kind] == 0 {
			f.Miss("There is no account for %s.", k.name)
		}
	}
	return f, nil
}

func setupActivities(ctx context.Context, q database.Querier) (f setup.Facts, err error) {
	f.Look = true
	list, err := ledger.Activities(ctx, q)
	n := 0
	for _, x := range list {
		if x.Account != nil {
			n++
		} else {
			f.Miss("“%s” has no account.", x.Text)
		}
	}
	f.Found = fmt.Sprintf("%d of %d activities have an account", n, len(list))
	return f, err
}

func setupRoles(ctx context.Context, q database.Querier) (f setup.Facts, err error) {
	f.Look = true
	s, err := access.CountStaffing(ctx, q)
	f.Found = counted(s.Roles, "role", "roles") + " besides the administrator"
	if s.Roles == 0 {
		f.Miss("Everybody would be an administrator. Add roles for the other work.")
	}
	return f, err
}

func setupUsers(ctx context.Context, q database.Querier) (f setup.Facts, err error) {
	s, err := access.CountStaffing(ctx, q)
	f.Found = counted(s.Users, "user", "users") + " can sign in, " + counted(s.Administrators, "administrator", "administrators") + " among them"
	if s.Administrators < 2 {
		f.Miss("Two administrators are needed, because one approves what the other one changes. Three are better.")
	}
	if s.Users <= s.Administrators {
		f.Miss("Only administrators can sign in so far.")
	}
	return f, err
}

func (a *App) setupSignIn(ctx context.Context, q database.Querier) (f setup.Facts, err error) {
	f.Look = true
	r, err := access.SignInRules(ctx, q)
	if err != nil {
		return f, err
	}
	f.Found = fmt.Sprintf("Passwords of %d signs, new after %d days, %d wrong tries, %d minutes without work", r.Password.Shortest, r.Password.EndsAfterDays, r.Tries, r.IdleMinutes)
	list, err := a.messages.Connections(ctx, q)
	if !slices.ContainsFunc(list, func(c coreapi.Connection) bool {
		return c.Name == coreapi.ConnectionNameSms && (c.TestSender || c.Sender != coreapi.ConnectionSenderNone)
	}) {
		f.Miss("No SMS company is connected, so nobody gets a code by SMS.")
	}
	return f, err
}

func setupItems(kind, one, many string) func(context.Context, database.Querier) (setup.Facts, error) {
	return func(ctx context.Context, q database.Querier) (f setup.Facts, err error) {
		n, err := products.CountActive(ctx, q, kind)
		f.Found = counted(n, one, many) + " in use"
		if n == 0 {
			f.Miss("No %s is in use yet. A draft does not count.", one)
		}
		return f, err
	}
}

func setupClients(ctx context.Context, q database.Querier) (f setup.Facts, err error) {
	f.Look = true
	rules, err := clients.Rules(ctx, q)
	if err != nil {
		return f, err
	}
	var levels []string
	for _, l := range rules.Levels {
		levels = append(levels, l.Name)
	}
	lists, err := watch.Lists(ctx, q)
	inUse, names := 0, 0
	for _, l := range lists.Items {
		if l.Status != coreapi.WatchListActive {
			continue
		}
		inUse, names = inUse+1, names+l.Names
		if l.Needed && l.Names == 0 {
			f.Miss("“%s” has no names yet, so no client can become active.", l.Name)
		}
	}
	f.Found = fmt.Sprintf("Levels: %s. %s with %s", strings.Join(levels, ", "), counted(inUse, "watch list", "watch lists"), counted(names, "name", "names"))
	return f, err
}

func (a *App) setupChecking(ctx context.Context, q database.Querier) (f setup.Facts, err error) {
	f.Look = true
	rules, err := approvals.CountRules(ctx, q)
	if err != nil {
		return f, err
	}
	checkers, err := a.access.CountCheckers(ctx, q)
	alone, all, compliance := 0, 0, false
	for _, d := range a.catalogue.Rows() {
		if d.Kind != action.View && d.Check == action.Before {
			all++
			switch {
			case checkers[d.Name] >= 2:
			case a.catalogue.IsSecret(d.Name):
				compliance = true
			default:
				alone++
			}
		}
	}
	f.Found = fmt.Sprintf("%d kinds of changes need a second person, %s", all, counted(rules, "own rule", "own rules"))
	if compliance {
		f.Miss("Give two people the role of the compliance office. Administrators do not see its work, so they cannot check it.")
	}
	if alone > 0 {
		f.Miss("%s fewer than two people who can check. Nobody checks the own request, so this work can stand still.", counted(alone, "kind of change has", "kinds of changes have"))
	}
	return f, err
}

func (a *App) setupJobs(ctx context.Context, q database.Querier) (f setup.Facts, err error) {
	f.Look = true
	list, err := a.jobs.List(ctx, q)
	var texts []string
	for _, j := range list.Items {
		if j.Active {
			texts = append(texts, j.Name+" at "+j.RunsAt)
		}
		if j.LastRun != nil && j.LastRun.State == coreapi.JobFailed {
			f.Miss("“%s” stopped and needs a person.", j.Name)
		}
	}
	f.Found = strings.Join(texts, ", ")
	return f, err
}

func setupImport(ctx context.Context, q database.Querier) (f setup.Facts, err error) {
	n, err := imports.Loaded(ctx, q)
	f.Found = counted(n, "file", "files") + " brought in"
	f.Look = n == 0
	return f, err
}

func (a *App) GetSetup(ctx context.Context, _ coreapi.GetSetupRequestObject) (coreapi.GetSetupResponseObject, error) {
	s, err := setup.State(ctx, current(ctx).Pool, a.setupSteps(), access.Names, approvals.WaitingNamed)
	if err != nil {
		return nil, err
	}
	return coreapi.GetSetup200JSONResponse(s), nil
}

func (a *App) SaveSetupStep(ctx context.Context, r coreapi.SaveSetupStepRequestObject) (coreapi.SaveSetupStepResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return setup.Confirm(ctx, tx, c, a.setupSteps(), r.Step, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveSetupStep200JSONResponse{SavedJSONResponse: s}, nil
}
