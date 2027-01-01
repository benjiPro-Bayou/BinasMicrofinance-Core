package app

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/imports"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
)

// importKinds says what a row of each file means. A record goes through the
// same checks as one that somebody types. Loans follow with their piece.
func (a *App) importKinds() []imports.Kind {
	list := []imports.Kind{
		{Name: "offices", Text: "Offices", Right: "organisation.office.save", Key: []string{"Code"}, Together: true,
			Columns: officeColumns, Add: addOffice, Found: countRecords},
		{Name: "employees", Text: "Employees", Right: "organisation.employee.save", Key: []string{"Code"},
			Columns: fixed(
				imports.Column{Name: "Code", Type: coreapi.ImportText, Must: true, Hint: "The number of the member of staff, once in the institution"},
				imports.Column{Name: "First name", Type: coreapi.ImportText, Must: true},
				imports.Column{Name: "Last name", Type: coreapi.ImportText, Must: true},
				imports.Column{Name: "Office", Type: coreapi.ImportText, Must: true, Hint: "Code of the office"},
				imports.Column{Name: "Loan officer", Type: coreapi.ImportYesNo},
				imports.Column{Name: "Mobile", Type: coreapi.ImportText},
				imports.Column{Name: "First day", Type: coreapi.ImportDate, Must: true}),
			Add: addEmployee, Found: countRecords},
		{Name: "chart_of_accounts", Text: "Chart of accounts", Right: "ledger.account.save", Key: []string{"Code"}, Together: true,
			Columns: fixed(
				imports.Column{Name: "Code", Type: coreapi.ImportText, Must: true},
				imports.Column{Name: "Name", Type: coreapi.ImportText, Must: true},
				imports.Column{Name: "Kind", Type: coreapi.ImportChoice, Must: true, Choices: []string{"asset", "liability", "equity", "income", "expense"}},
				imports.Column{Name: "Header", Type: coreapi.ImportYesNo, Hint: "Yes when it only groups others"},
				imports.Column{Name: "Belongs to", Type: coreapi.ImportText, Hint: "Code of a header, which is there already or stands higher in the file"},
				imports.Column{Name: "Tag", Type: coreapi.ImportText},
				imports.Column{Name: "Entries by hand", Type: coreapi.ImportChoice, Choices: []string{"both", "debit", "credit", "none"}, Hint: "Empty means both"},
				imports.Column{Name: "Description", Type: coreapi.ImportText}),
			Add: addAccount, Found: countAccounts},
		{Name: "opening_balances", Text: "Opening balances", Right: "ledger.opening.book", Money: true, Key: []string{"Office", "Currency"}, Grouped: true,
			Columns: fixed(append([]imports.Column{
				{Name: "Office", Type: coreapi.ImportText, Must: true, Hint: "Code of the office"},
				{Name: "Date", Type: coreapi.ImportDate, Must: true, Hint: "The same day for all rows of an office"}}, moneyColumns...)...),
			Add: addOpening, Sums: sumsOfRow, Found: bookedSums},
		{Name: "journal_entries", Text: "Journal entries", Right: "ledger.entry.book", Money: true, Key: []string{"Entry"}, Grouped: true,
			Columns: fixed(append([]imports.Column{
				{Name: "Entry", Type: coreapi.ImportText, Must: true, Hint: "The same number for all lines of one entry"},
				{Name: "Office", Type: coreapi.ImportText, Must: true, Hint: "Code of the office"},
				{Name: "Date", Type: coreapi.ImportDate, Must: true, Hint: "The business date, or a day before it that is not closed for the office"},
				{Name: "Reference", Type: coreapi.ImportText}, {Name: "Comment", Type: coreapi.ImportText}}, moneyColumns...)...),
			Add: addEntry, Sums: sumsOfRow, Found: bookedSums},
	}
	for _, p := range []struct{ kind, text string }{{"charge", "Charges"}, {products.Loan, "Loan products"}, {products.Savings, "Savings products"},
		{products.FixedDeposit, "Fixed deposit products"}, {products.RecurringDeposit, "Recurring deposit products"}, {products.Share, "Share products"}} {
		list = append(list, productFile(p.kind, p.text))
	}
	return slices.Concat(list, a.clientFiles(), accountFiles(), []imports.Kind{loanFile(), statementFile(), partnerReport(), billFile()})
}

var moneyColumns = []imports.Column{
	{Name: "Currency", Type: coreapi.ImportText, Must: true},
	{Name: "Account", Type: coreapi.ImportText, Must: true, Hint: "Code of the ledger account"},
	{Name: "Debit", Type: coreapi.ImportNumber, Hint: "Either this or credit"},
	{Name: "Credit", Type: coreapi.ImportNumber},
}

func fixed(list ...imports.Column) func(context.Context, database.Querier) ([]imports.Column, error) {
	return func(context.Context, database.Querier) ([]imports.Column, error) { return list, nil }
}

func officeColumns(ctx context.Context, q database.Querier) ([]imports.Column, error) {
	levels, err := organisation.Levels(ctx, q)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, l := range levels {
		if l.Position > 1 {
			names = append(names, l.Name)
		}
	}
	return []imports.Column{
		{Name: "Code", Type: coreapi.ImportText, Must: true, Hint: "Letters, digits and dashes, at most 20"},
		{Name: "Name", Type: coreapi.ImportText, Must: true},
		{Name: "Level", Type: coreapi.ImportChoice, Must: true, Choices: names},
		{Name: "Belongs to", Type: coreapi.ImportText, Must: true, Hint: "Code of an office, which is there already or stands higher in the file"},
		{Name: "Opened on", Type: coreapi.ImportDate, Must: true},
		{Name: "Country", Type: coreapi.ImportText, Hint: "Two letters such as ET. Empty means the country of the office above"},
		{Name: "Street", Type: coreapi.ImportText}, {Name: "City", Type: coreapi.ImportText}, {Name: "Phone", Type: coreapi.ImportText},
		{Name: "Latitude", Type: coreapi.ImportText}, {Name: "Longitude", Type: coreapi.ImportText},
	}, nil
}

// inColumn turns the field of a form into the heading of the file.
func inColumn(err error, columns map[string]string) error {
	var p httpapi.Problem
	if errors.As(err, &p) && p.Field != "" {
		if name, known := columns[p.Field]; known {
			p.Field = name
			return p
		}
	}
	return err
}

func text(t *string) string {
	if t == nil {
		return ""
	}
	return *t
}

func dayOf(r imports.Row, column string) day.Date {
	d, _ := day.Parse(r.Values[column]) // checked when the file was read
	return d
}

func officeOf(ctx context.Context, q database.Querier, r imports.Row, column string) (uuid.UUID, error) {
	id, err := organisation.OfficeWithCode(ctx, q, r.Values[column])
	if err == nil && id == uuid.Nil {
		err = imports.Wrong(r.Number, column, "not_found", "there is no office with the code "+r.Values[column])
	}
	return id, err
}

func addOffice(ctx context.Context, tx pgx.Tx, _ *program.Institution, c change.Record, rows []imports.Row) (uuid.UUID, error) {
	r := rows[0]
	above, err := officeOf(ctx, tx, r, "Belongs to")
	if err != nil {
		return uuid.Nil, err
	}
	levels, err := organisation.Levels(ctx, tx)
	if err != nil {
		return uuid.Nil, err
	}
	in := coreapi.OfficeInput{Name: r.Values["Name"], ExternalId: r.Values["Code"], ParentId: &above, OpenedOn: dayOf(r, "Opened on"), CountryCode: strings.ToUpper(r.Values["Country"]),
		Details: coreapi.OfficeDetails{Street: r.Text("Street"), City: r.Text("City"), Phone: r.Text("Phone"), Latitude: r.Text("Latitude"), Longitude: r.Text("Longitude")}}
	for _, l := range levels {
		if l.Name == r.Values["Level"] {
			in.LevelId = l.Id
		}
	}
	if in.CountryCode == "" {
		o, err := organisation.Office(ctx, tx, above)
		if err != nil {
			return uuid.Nil, err
		}
		in.CountryCode = o.CountryCode
	}
	id, err := uuid.NewV7()
	if err != nil {
		return id, err
	}
	if _, err := organisation.SaveOffice(ctx, tx, c, id, in); err != nil {
		return id, inColumn(err, map[string]string{"external_id": "Code", "name": "Name", "level_id": "Level", "parent_id": "Belongs to", "opened_on": "Opened on", "country_code": "Country",
			"details.latitude": "Latitude", "details.longitude": "Longitude", "details.phone": "Phone", "details.city": "City", "details.street": "Street"})
	}
	_, err = numbers.NextCode(reach.Also(ctx, id), tx, c, id, nil)
	return id, err
}

func addEmployee(ctx context.Context, tx pgx.Tx, i *program.Institution, c change.Record, rows []imports.Row) (uuid.UUID, error) {
	r := rows[0]
	office, err := officeOf(ctx, tx, r, "Office")
	if err != nil {
		return uuid.Nil, err
	}
	keys, err := i.Keys(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return id, err
	}
	_, err = organisation.SaveEmployee(ctx, tx, keys, c, id, coreapi.EmployeeInput{FirstName: r.Values["First name"], LastName: r.Values["Last name"], OfficeId: office,
		LoanOfficer: r.Yes("Loan officer"), Mobile: r.Text("Mobile"), JoinedOn: dayOf(r, "First day"), ExternalId: r.Text("Code"), Status: coreapi.EmployeeInputStatusActive})
	return id, inColumn(err, map[string]string{"external_id": "Code", "first_name": "First name", "last_name": "Last name", "office_id": "Office", "mobile": "Mobile", "joined_on": "First day"})
}

func accountsByCode(ctx context.Context, q database.Querier) (map[string]coreapi.LedgerAccount, error) {
	all, err := ledger.Accounts(ctx, q)
	out := map[string]coreapi.LedgerAccount{}
	for _, a := range all {
		out[strings.ToUpper(a.Code)] = a
	}
	return out, err
}

func addAccount(ctx context.Context, tx pgx.Tx, _ *program.Institution, c change.Record, rows []imports.Row) (uuid.UUID, error) {
	r := rows[0]
	in := coreapi.LedgerAccountInput{Code: r.Values["Code"], Name: r.Values["Name"], Kind: coreapi.LedgerKind(r.Values["Kind"]), Header: r.Yes("Header"), Tag: r.Text("Tag"),
		Manual: coreapi.LedgerManual(r.Values["Entries by hand"]), Description: text(r.Text("Description")), Status: coreapi.LedgerAccountInputStatusActive}
	switch {
	case in.Header:
		in.Manual = coreapi.LedgerManualNone
	case in.Manual == "":
		in.Manual = coreapi.LedgerManualBoth
	}
	if above := r.Text("Belongs to"); above != nil {
		all, err := accountsByCode(ctx, tx)
		if err != nil {
			return uuid.Nil, err
		}
		a, there := all[strings.ToUpper(*above)]
		if !there {
			return uuid.Nil, imports.Wrong(r.Number, "Belongs to", "not_found", "there is no account with the code "+*above)
		}
		in.ParentId = &a.Id
	}
	id, err := uuid.NewV7()
	if err != nil {
		return id, err
	}
	_, err = ledger.SaveAccount(ctx, tx, c, id, in)
	return id, inColumn(err, map[string]string{"code": "Code", "name": "Name", "kind": "Kind", "header": "Header", "parent_id": "Belongs to", "tag": "Tag", "manual": "Entries by hand", "description": "Description"})
}

// sides reads the lines of one entry. Every row of it says the same office,
// day and currency.
type sides struct {
	office        uuid.UUID
	date          day.Date
	currency      string
	debit, credit []coreapi.LedgerPart
	rowOf         map[string]int // for example "debit.2"
}

func readSides(ctx context.Context, q database.Querier, rows []imports.Row) (s sides, err error) {
	s.rowOf = map[string]int{}
	accounts, err := accountsByCode(ctx, q)
	if err != nil {
		return s, err
	}
	for _, r := range rows {
		for _, same := range []string{"Office", "Date", "Currency"} {
			if !strings.EqualFold(r.Values[same], rows[0].Values[same]) {
				return s, imports.Wrong(r.Number, same, "field_wrong", "this is not the same as in row "+strconv.Itoa(rows[0].Number))
			}
		}
		a, there := accounts[strings.ToUpper(r.Values["Account"])]
		if !there {
			return s, imports.Wrong(r.Number, "Account", "not_found", "there is no account with the code "+r.Values["Account"])
		}
		debit, credit := amountOf(r, "Debit"), amountOf(r, "Credit")
		switch {
		case debit.IsNegative() || credit.IsNegative() || debit.IsZero() == credit.IsZero():
			return s, imports.Wrong(r.Number, "Debit", "amount_wrong", "write one amount above zero, as debit or as credit")
		case credit.IsZero():
			s.rowOf["debit."+strconv.Itoa(len(s.debit))] = r.Number
			s.debit = append(s.debit, coreapi.LedgerPart{AccountId: a.Id, Amount: debit.String()})
		default:
			s.rowOf["credit."+strconv.Itoa(len(s.credit))] = r.Number
			s.credit = append(s.credit, coreapi.LedgerPart{AccountId: a.Id, Amount: credit.String()})
		}
	}
	s.date, s.currency = dayOf(rows[0], "Date"), strings.ToUpper(rows[0].Values["Currency"])
	s.office, err = officeOf(ctx, q, rows[0], "Office")
	return s, err
}

func amountOf(r imports.Row, column string) decimal.Decimal {
	d, _ := decimal.NewFromString(r.Values[column]) // checked when the file was read
	return d
}

// inRow finds the row of a problem such as "debit.2.amount".
func (s sides) inRow(err error, rows []imports.Row) error {
	var p httpapi.Problem
	if !errors.As(err, &p) {
		return err
	}
	if p.Field == "" || p.Field == "lines" {
		p.Field = ""
		return p
	}
	part := strings.SplitN(p.Field, ".", 3)
	if len(part) == 3 {
		name := "Account"
		if part[2] == "amount" {
			name = map[string]string{"debit": "Debit", "credit": "Credit"}[part[0]]
		}
		return imports.At{Row: s.rowOf[part[0]+"."+part[1]], Problem: httpapi.Problem{Field: name, Code: p.Code, Message: p.Message}}
	}
	return inColumn(p, map[string]string{"office_id": "Office", "date": "Date", "currency": "Currency", "reference": "Reference", "comment": "Comment"})
}

const mostLines = 1000

func addOpening(ctx context.Context, tx pgx.Tx, _ *program.Institution, c change.Record, rows []imports.Row) (uuid.UUID, error) {
	if len(rows) > mostLines {
		return uuid.Nil, imports.Wrong(rows[mostLines].Number, "", "too_many", fmt.Sprintf("one office has at most %d rows for each currency", mostLines))
	}
	s, err := readSides(ctx, tx, rows)
	if err != nil {
		return uuid.Nil, err
	}
	b, err := ledger.Open(ctx, tx, c, coreapi.LedgerOpeningInput{OfficeId: s.office, Currency: s.currency, Date: s.date, Debit: s.debit, Credit: s.credit})
	return b.Id, s.inRow(err, rows)
}

func addEntry(ctx context.Context, tx pgx.Tx, _ *program.Institution, c change.Record, rows []imports.Row) (uuid.UUID, error) {
	if len(rows) > 200 {
		return uuid.Nil, imports.Wrong(rows[200].Number, "", "too_many", "one entry has at most 200 rows")
	}
	s, err := readSides(ctx, tx, rows)
	if err != nil {
		return uuid.Nil, err
	}
	b, err := ledger.Book(ctx, tx, c, coreapi.LedgerEntryInput{OfficeId: s.office, Currency: s.currency, Date: &s.date, Debit: s.debit, Credit: s.credit,
		Reference: rows[0].Text("Reference"), Comment: rows[0].Text("Comment")})
	return b.Id, s.inRow(err, rows)
}

func sumsOfRow(r imports.Row) map[string]decimal.Decimal {
	c := strings.ToUpper(r.Values["Currency"])
	if len(c) != 3 {
		return nil
	}
	return map[string]decimal.Decimal{"Debit " + c: amountOf(r, "Debit"), "Credit " + c: amountOf(r, "Credit")}
}

func bookedSums(ctx context.Context, q database.Querier, a imports.Added) (int, map[string]decimal.Decimal, error) {
	n, debit, credit, err := ledger.SumsOf(ctx, q, a.Records)
	sums := map[string]decimal.Decimal{}
	for c, d := range debit {
		sums["Debit "+c], sums["Credit "+c] = d, credit[c]
	}
	return n, sums, err
}

func countRecords(ctx context.Context, q database.Querier, a imports.Added) (int, map[string]decimal.Decimal, error) {
	n, err := organisation.CountRecords(ctx, q, a.Records)
	return n, nil, err
}

func countAccounts(ctx context.Context, q database.Querier, added imports.Added) (n int, _ map[string]decimal.Decimal, _ error) {
	all, err := ledger.Accounts(ctx, q)
	there := map[uuid.UUID]bool{}
	for _, a := range all {
		there[a.Id] = true
	}
	for _, id := range added.Records {
		if there[id] {
			n++
		}
	}
	return n, nil, err
}

// productFile reads one kind of product. Every one becomes a draft, because a
// person must see it work on a sample account before it is active.
func productFile(kind, name string) imports.Kind {
	k := imports.Kind{Name: kind, Text: name, Right: "products.product.save", Key: []string{"Name"}}
	short := kind != "charge"
	if !short {
		k.Right = "products.price.save"
	}
	columns := []imports.Column{{Name: "Name", Type: coreapi.ImportText, Must: true}}
	if short {
		columns = append(columns, imports.Column{Name: "Short name", Type: coreapi.ImportText, Must: true, Hint: "2 to 10 letters and digits"})
	}
	k.Columns = func(context.Context, database.Querier) ([]imports.Column, error) {
		list := append([]imports.Column{}, columns...)
		for _, f := range products.FileFields(kind) {
			c := imports.Column{Name: f.Heading, Type: coreapi.ImportText, Hint: text(f.Hint)}
			switch f.Type {
			case coreapi.FieldYesNo:
				c.Type = coreapi.ImportYesNo
			case coreapi.FieldDate:
				c.Type = coreapi.ImportDate
			case coreapi.FieldNumber, coreapi.FieldDecimal, coreapi.FieldPercent, coreapi.FieldAmount:
				c.Type = coreapi.ImportNumber
			case coreapi.FieldChoice:
				c.Type = coreapi.ImportChoice
				for _, x := range *f.Choices {
					c.Choices = append(c.Choices, x.Name)
				}
			case coreapi.FieldAccount:
				c.Hint = "Code of a ledger account"
			case coreapi.FieldItem:
				c.Hint = "Name, as it is written in the system"
			case coreapi.FieldItems:
				c.Hint = "Names, with a semicolon between them"
			}
			list = append(list, c)
		}
		return list, nil
	}
	k.Add = func(ctx context.Context, tx pgx.Tx, _ *program.Institution, c change.Record, rows []imports.Row) (uuid.UUID, error) {
		r := rows[0]
		id, err := products.AddDraft(ctx, tx, c, kind, r.Values["Name"], r.Text("Short name"), r.Values)
		var p httpapi.Problem
		if errors.As(err, &p) {
			if strings.HasPrefix(p.Field, "content.") {
				p.Field = products.FileHeading(kind, p.Field)
				return id, p
			}
			err = inColumn(p, map[string]string{"name": "Name", "short_name": "Short name"})
		}
		return id, err
	}
	k.Found = func(ctx context.Context, q database.Querier, a imports.Added) (int, map[string]decimal.Decimal, error) {
		names, err := products.Names(ctx, q, a.Records)
		return len(names), nil, err
	}
	return k
}

// filesAtOnce: so many files go on side by side on one server. The clients of
// a large institution come in one file for each district.
const filesAtOnce = 3

// runImports tries new files and adds the approved ones. It is apart, because
// a large file takes long.
func (a *App) runImports(ctx context.Context, i *program.Institution) {
	every := time.NewTicker(time.Second)
	defer every.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-every.C:
		}
		if err := a.imports.Work(ctx, i); err != nil && ctx.Err() == nil {
			a.log.Error("a file did not go on", "alert", "work_failed", "institution", i.Code, "error", err.Error())
			select {
			case <-ctx.Done():
			case <-time.After(20 * time.Second):
			}
		}
	}
}

func (a *App) ListImportKinds(ctx context.Context, _ coreapi.ListImportKindsRequestObject) (coreapi.ListImportKindsResponseObject, error) {
	list, err := a.imports.List(ctx, current(ctx))
	if err != nil {
		return nil, err
	}
	return coreapi.ListImportKinds200JSONResponse(list), nil
}

func (a *App) GetImportTemplate(ctx context.Context, r coreapi.GetImportTemplateRequestObject) (coreapi.GetImportTemplateResponseObject, error) {
	f, err := a.imports.Template(ctx, current(ctx), r.Kind, r.Params.Form)
	if err != nil {
		return nil, err
	}
	return coreapi.GetImportTemplate200JSONResponse(f), nil
}

func (a *App) UploadImport(ctx context.Context, r coreapi.UploadImportRequestObject) (coreapi.UploadImportResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	f, err := a.imports.Upload(ctx, current(ctx), me.Actor(), r.Kind, r.Params.Name, r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.UploadImport200JSONResponse(f), nil
}

func (a *App) ListImports(ctx context.Context, r coreapi.ListImportsRequestObject) (coreapi.ListImportsResponseObject, error) {
	list, err := a.imports.Files(ctx, current(ctx), r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListImports200JSONResponse(list), nil
}

func (a *App) GetImport(ctx context.Context, r coreapi.GetImportRequestObject) (coreapi.GetImportResponseObject, error) {
	f, err := a.imports.Read(ctx, current(ctx), r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetImport200JSONResponse(f), nil
}

func (a *App) GetImportResult(ctx context.Context, r coreapi.GetImportResultRequestObject) (coreapi.GetImportResultResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	out, name, err := a.imports.Result(ctx, current(ctx), me.Actor(), r.Id, r.Params.OnlyWrong != nil && *r.Params.OnlyWrong)
	if err != nil {
		return nil, err
	}
	name = "attachment; filename*=UTF-8''" + url.PathEscape(name)
	return coreapi.GetImportResult200TextcsvResponse{Body: out, Headers: coreapi.GetImportResult200ResponseHeaders{ContentDisposition: &name}}, nil
}

func (a *App) loadFile(ctx context.Context, id uuid.UUID, in coreapi.ImportLoad) (coreapi.Done, error) {
	return act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return a.imports.Load(ctx, tx, current(ctx), c, id, in)
	})
}

func (a *App) LoadImport(ctx context.Context, r coreapi.LoadImportRequestObject) (coreapi.LoadImportResponseObject, error) {
	d, err := a.loadFile(ctx, r.Id, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.LoadImport200JSONResponse(d), nil
}

func (a *App) BookImport(ctx context.Context, r coreapi.BookImportRequestObject) (coreapi.BookImportResponseObject, error) {
	d, err := a.loadFile(ctx, r.Id, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.BookImport200JSONResponse(d), nil
}
