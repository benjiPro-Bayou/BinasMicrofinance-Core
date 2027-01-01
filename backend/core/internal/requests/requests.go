// Package requests keeps what clients ask for in the app: a loan, an account,
// shares, or a correction of their data. Staff do the work where it belongs,
// with its own checker, and say here what became of it.
package requests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// Record is the name of a request in the audit trail.
const Record = "requests.request"

// Asks and Withdraws are what clients do themselves.
const (
	Asks      action.Name = "requests.own.ask"
	Withdraws action.Name = "requests.own.withdraw"
)

const answers action.Name = "requests.request.answer"

const (
	taken    = "requests.taken"
	answered = "requests.answered"
	comes    = "requests.comes"
)

func Actions() []action.Definition {
	see := []action.Name{"clients.client.view", "organisation.office.view"}
	return []action.Definition{
		{Name: "requests.request.view", Kind: action.View, Text: "See what clients ask for in the app", Needs: see},
		{Name: "requests.request.loan", Kind: action.Change, Text: "Make the loan application that a client asked for", Needs: append(see, "requests.request.view", "organisation.employee.view")},
		{Name: answers, Kind: action.Change, Text: "Answer what a client asked for in the app", Needs: append(see, "requests.request.view")},
		{Name: Asks, Kind: action.Guest, Text: "A client asks for a loan, an account, shares or a correction"},
		{Name: Withdraws, Kind: action.Guest, Text: "A client takes a request back"},
	}
}

func Messages() []messages.Kind {
	number := messages.Field{Name: "number", Text: "Number of the request", Sample: "R-12"}
	kind := func(name, text, title, body string, class inside.Class, way string, more ...messages.Field) messages.Kind {
		return messages.Kind{Kind: name, Name: text, Group: "Requests of clients", Class: class, Fields: append([]messages.Field{number}, more...), First: []string{way}, Title: title, Body: body, Optional: true}
	}
	return []messages.Kind{
		kind(taken, "Request received", "We have your request", "We have your request [number]. You see in the app how far it is.", inside.PaymentClass, inside.SMS),
		kind(answered, "Request answered", "Answer to your request", "Your request [number]: [answer]", inside.PaymentClass, inside.SMS, messages.Field{Name: "answer", Text: "The answer", Sample: "Your new account is open."}),
		kind(comes, "A client asks for something", "Request [number] waits", "A client of your branch asked for something in the app: [number]. It is under Requests from the app.", inside.ReminderClass, inside.Email),
	}
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var (
	errOver  = problem("request_over", "this request was answered already")
	errTaken = problem("request_taken", "a loan application came of this request already; decide it there")
	errMany  = problem("too_many_requests", "ten requests are waiting already")
	errLoan  = problem("request_no_loan", "this request is not for a loan")
)

type Module struct {
	// Tell sends a message to a client, Those to staff who may do an action.
	Tell  func(ctx context.Context, tx pgx.Tx, k *personal.Keys, client uuid.UUID, kind string, values func(string) map[string]string) (bool, error)
	Those func(ctx context.Context, tx pgx.Tx, k *personal.Keys, name action.Name, offices []uuid.UUID, kind string, values map[string]string) error
}

// most requests that one client can have waiting.
const most = 10

// place is what the sealed words of a request belong to.
const place = "requests.request"

// Request is one with everything that the database keeps.
type Request struct {
	coreapi.ClientRequest
	number      int64
	Who, office uuid.UUID
	ProductID   *uuid.UUID
	sealed      []byte
	askedOn     day.Date
}

func name(number int64) string { return fmt.Sprintf("R-%d", number) }

func (r Request) waits() bool { return r.State == coreapi.RequestOpen }

func read(ctx context.Context, q database.Querier, rest string, args ...any) ([]Request, error) {
	rows, err := q.Query(ctx, `SELECT r.id, r.version, r.number, r.client_id, r.office_id, r.what, r.product_id, r.sealed, r.asked_on, r.asked_at, r.state, r.result_id, r.answer, r.answered_on FROM requests.request r `+rest, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(w pgx.CollectableRow) (r Request, err error) {
		return r, w.Scan(&r.Id, &r.Version, &r.number, &r.Who, &r.office, &r.What, &r.ProductID, &r.sealed, &r.askedOn, &r.AskedAt, &r.State, &r.ResultId, &r.Answer, &r.AnsweredOn)
	})
	if err != nil {
		return nil, err
	}
	var who, offices, things, results []uuid.UUID
	for _, r := range list {
		who, offices = append(who, r.Who), append(offices, r.office)
		if r.ProductID != nil {
			things = append(things, *r.ProductID)
		}
		if r.ResultId != nil {
			results = append(results, *r.ResultId)
		}
	}
	names, err := clients.Names(ctx, q, who)
	if err != nil {
		return nil, err
	}
	places, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	goods, err := products.Names(ctx, q, things)
	if err != nil {
		return nil, err
	}
	stages, err := loans.Stages(ctx, q, results)
	if err != nil {
		return nil, err
	}
	for n := range list {
		r := &list[n]
		r.Number = name(r.number)
		r.Client = coreapi.Named{Id: r.Who, Name: names[r.Who]}
		r.Office = coreapi.Named{Id: r.office, Name: places[r.office]}
		if r.ProductID != nil {
			r.Product = &coreapi.Named{Id: *r.ProductID, Name: goods[*r.ProductID]}
		}
		if r.ResultId != nil {
			if s, there := stages[*r.ResultId]; there {
				r.Stage = &s
			}
		}
	}
	return list, nil
}

func one(ctx context.Context, q database.Querier, id uuid.UUID, lock string) (*Request, error) {
	list, err := read(ctx, q, `WHERE r.id = $1 `+lock, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

func line(ctx context.Context, q database.Querier, id uuid.UUID) (*map[string]any, error) {
	r, err := one(ctx, q, id, "")
	if err != nil || r == nil {
		return nil, err
	}
	values := map[string]any{"name": r.Number + ", " + r.Client.Name, "client": r.Who, "what": r.What, "state": r.State}
	if r.Product != nil {
		values["product"] = r.Product.Name
	}
	if r.Answer != nil {
		values["answer"] = *r.Answer
	}
	return &values, nil
}

// fits checks what a client wrote, and that the product can be had today.
func fits(ctx context.Context, q database.Querier, what coreapi.ClientRequestWhat, product *uuid.UUID, d *coreapi.ClientRequestDetails) error {
	texts := map[string]*string{}
	for field, t := range map[string]**string{"purpose": &d.Purpose, "note": &d.Note} {
		if *t != nil && strings.TrimSpace(**t) == "" {
			*t = nil
		} else if *t != nil {
			words := strings.ReplaceAll(**t, "\n", " ")
			*t, texts[field] = &words, &words
		}
	}
	if err := record.Texts(texts); err != nil {
		return err
	}
	missing := func(field string) error { return httpapi.Wrong(field, "field_missing", "this field is empty") }
	if what == coreapi.RequestData {
		switch {
		case product != nil:
			return httpapi.Wrong("product_id", "field_wrong", "a correction has no product")
		case d.Field == nil || !d.Field.Valid():
			return missing("field")
		case d.Note == nil:
			return missing("note")
		}
		*d = coreapi.ClientRequestDetails{Field: d.Field, Note: d.Note}
		return nil
	}
	if product == nil {
		return missing("product_id")
	}
	d.Field = nil
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return err
	}
	unknown := httpapi.Wrong("product_id", "product_closed", "this cannot be had now")
	switch what {
	case coreapi.RequestLoan:
		if d.Amount == nil {
			return missing("amount")
		}
		_, err := products.Calculate(ctx, q, coreapi.LoanQuestionList{Loans: []coreapi.LoanQuestion{{ProductId: product, Amount: d.Amount, Count: d.Count, Date: today}}})
		return err
	case coreapi.RequestShare:
		if d.Shares == nil {
			return missing("shares")
		}
		list, err := products.ShareProducts(ctx, q, today)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(list, func(t products.ShareTerms) bool { return t.Product == *product }) {
			return unknown
		}
	case coreapi.RequestSavings, coreapi.RequestFixed, coreapi.RequestRecurring:
		if what != coreapi.RequestSavings && d.Amount == nil {
			return missing("amount")
		}
		list, err := products.AccountProducts(ctx, q, string(what), today)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(list, func(t products.AccountTerms) bool { return t.Product == *product && (t.Open || t.Deposit != nil) }) {
			return unknown
		}
	default:
		return httpapi.Wrong("what", "not_in_list", "this is not one of the choices")
	}
	return nil
}

// Ask takes what a client asks for, and tells the staff of the branch.
func (m *Module) Ask(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, what coreapi.ClientRequestWhat, product *uuid.UUID, d coreapi.ClientRequestDetails) error {
	if err := record.NewID(id, 0); err != nil {
		return err
	}
	client := c.Actor.ID
	if before, err := one(ctx, tx, id, ""); err != nil {
		return err
	} else if before != nil && before.Who == client {
		return record.Same // the app asked again because it heard no answer
	}
	who, err := clients.Open(ctx, tx, client)
	if err != nil {
		return err
	}
	if err := fits(ctx, tx, what, product, &d); err != nil {
		return err
	}
	var number int64 // also keeps two requests at once apart
	if err := tx.QueryRow(ctx, `UPDATE requests.last SET number = number + 1 RETURNING number`).Scan(&number); err != nil {
		return err
	}
	var waiting int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM requests.request WHERE client_id = $1 AND state = 'open'`, client).Scan(&waiting); err != nil {
		return err
	}
	if waiting >= most {
		return errMany
	}
	words, err := json.Marshal(d)
	if err != nil {
		return err
	}
	sealed, err := k.Seal(place, id.String(), personal.New(string(words)))
	if err != nil {
		return err
	}
	if _, err := record.Save(ctx, tx, c, audit.Line{Record: Record, ID: id, Office: who.Office}, 0, map[string]error{"request_pkey": record.Changed}, func() (*map[string]any, error) { return line(ctx, tx, id) }, func() error {
		_, err := tx.Exec(ctx, `INSERT INTO requests.request (id, number, client_id, office_id, what, product_id, sealed, asked_on, version, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 1, $9)`,
			id, number, client, who.Office, what, product, sealed, c.BusinessDate, c.ID)
		return err
	}); err != nil {
		return err
	}
	values := map[string]string{"number": name(number)}
	if _, err := m.Tell(ctx, tx, k, client, taken, func(string) map[string]string { return values }); err != nil {
		return err
	}
	return m.Those(ctx, tx, k, answers, []uuid.UUID{who.Office}, comes, values)
}

// Withdraw takes a request of a client back. An application that came of it
// goes too, as long as nothing was paid out.
func (m *Module) Withdraw(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID) error {
	r, err := one(ctx, tx, id, `FOR UPDATE OF r`)
	if err != nil {
		return err
	}
	if r == nil || r.Who != c.Actor.ID {
		return record.NotFound
	}
	switch r.State {
	case coreapi.RequestOpen:
	case coreapi.RequestWorking:
		if err := loans.TakeBack(ctx, tx, c, *r.ResultId, r.Who); err != nil {
			return err
		}
	default:
		return errOver
	}
	_, err = m.ends(ctx, tx, c, r, coreapi.RequestWithdrawn, nil, r.ResultId)
	return err
}

// ends writes what became of a request.
func (m *Module) ends(ctx context.Context, tx pgx.Tx, c change.Record, r *Request, state coreapi.ClientRequestState, answer *string, result *uuid.UUID) (int, error) {
	var on *day.Date
	if state == coreapi.RequestDone || state == coreapi.RequestRefused {
		on = &c.BusinessDate
	}
	return record.Save(ctx, tx, c, audit.Line{Record: Record, ID: r.Id, Office: r.office}, r.Version, nil, func() (*map[string]any, error) { return line(ctx, tx, r.Id) }, func() error {
		return record.Write(ctx, tx, r.Version, "", `UPDATE requests.request SET state = $2, answer = $3, answered_on = $4, result_id = $5, change_id = $6, version = version + 1 WHERE id = $1 AND version = $7`, r.Id, state, answer, on, result, c.ID)
	})
}

// held reads a request that a member of staff works on.
func held(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int) (*Request, error) {
	r, err := one(ctx, tx, id, `FOR UPDATE OF r`)
	switch {
	case err != nil:
		return nil, err
	case r == nil:
		return nil, record.NotFound
	case r.State == coreapi.RequestWorking:
		return nil, errTaken
	case !r.waits():
		return nil, errOver
	case r.Version != version:
		return nil, record.Changed
	}
	return r, reach.Check(ctx, r.office)
}

func (r *Request) details(ctx context.Context, k *personal.Keys) (d coreapi.ClientRequestDetails, err error) {
	t, err := k.Open(ctx, place, r.Id.String(), r.sealed)
	if err != nil {
		return d, err
	}
	return d, json.Unmarshal([]byte(t.Reveal()), &d)
}

// Loan makes the application that the client asked for. From then on its
// stage says how far it is.
func (m *Module) Loan(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.ClientRequestLoan) (int, error) {
	r, err := held(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	if r.What != coreapi.RequestLoan {
		return 0, errLoan
	}
	d, err := r.details(ctx, k)
	if err != nil {
		return 0, err
	}
	application, err := uuid.NewV7()
	if err != nil {
		return 0, err
	}
	note := "Asked for in the app, " + r.Number
	if d.Note != nil {
		note += ": " + *d.Note
	}
	if _, err := loans.Save(ctx, tx, k, c, application, coreapi.LoanApplicationInput{ClientId: r.Who, ProductId: *r.ProductID, OfficerId: in.OfficerId, Count: d.Count, PayoutOn: in.PayoutOn, Note: &note,
		Members: []coreapi.LoanMemberInput{{ClientId: r.Who, Amount: *d.Amount, Purpose: d.Purpose, Income: d.Income, Expenses: d.Expenses}}, Guarantors: []coreapi.LoanGuarantorInput{}, Security: []coreapi.LoanSecurityInput{}, Files: []uuid.UUID{}}); err != nil {
		return 0, err
	}
	return m.ends(ctx, tx, c, r, coreapi.RequestWorking, nil, &application)
}

// Reply says that a request is done, or why not. The client reads it.
func (m *Module) Reply(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.ClientRequestAnswer) (int, error) {
	if err := record.Texts(map[string]*string{"answer": in.Answer}); err != nil {
		return 0, err
	}
	r, err := held(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	state, words := coreapi.RequestDone, "done"
	if !in.Done {
		if state = coreapi.RequestRefused; in.Answer == nil {
			return 0, httpapi.Wrong("answer", "field_missing", "say why not; the client reads it")
		}
	}
	if in.Answer != nil {
		words = *in.Answer
	}
	version, err := m.ends(ctx, tx, c, r, state, in.Answer, nil)
	if err != nil {
		return version, err
	}
	_, err = m.Tell(ctx, tx, k, r.Who, answered, func(string) map[string]string { return map[string]string{"number": r.Number, "answer": words} })
	return version, err
}

// List gives the requests: those that wait with the oldest first, the others
// with the newest first.
func List(ctx context.Context, q database.Querier, p coreapi.ListClientRequestsParams) (out coreapi.ClientRequestList, err error) {
	out.Items = []coreapi.ClientRequest{}
	where, args := `WHERE ($1::uuid[] IS NULL OR r.office_id = ANY($1))`, []any{reach.List(ctx)}
	and := func(sql string, value any) {
		args = append(args, value)
		where += " AND " + strings.ReplaceAll(sql, "?", "$"+strconv.Itoa(len(args)))
	}
	order, newer := `r.id DESC`, `r.id < ?`
	switch {
	case p.List != nil && *p.List == coreapi.RequestsWorking:
		where += ` AND r.state = 'working'`
	case p.List != nil && *p.List == coreapi.RequestsOver:
		where += ` AND r.state IN ('done', 'refused', 'withdrawn')`
	default:
		where += ` AND r.state = 'open'`
		order, newer = `r.id`, `r.id > ?`
	}
	if p.What != nil {
		and(`r.what = ?`, *p.What)
	}
	if p.Client != nil {
		and(`r.client_id = ?`, *p.Client)
	}
	if p.Search != nil && strings.TrimSpace(*p.Search) != "" {
		if number, err := strconv.ParseInt(strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(*p.Search)), "R-"), 10, 64); err == nil {
			and(`r.number = ?`, number)
		} else if found, err := clients.Named(ctx, q, *p.Search, 100); err != nil {
			return out, err
		} else {
			and(`r.client_id = ANY(?)`, found)
		}
	}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	if after != nil {
		and(newer, *after)
	}
	limit := listing.Limit(p.Limit)
	list, err := read(ctx, q, where+` ORDER BY `+order+fmt.Sprintf(` LIMIT %d`, limit+1), args...)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].Id}.Text()
	}
	for _, r := range list {
		out.Items = append(out.Items, r.ClientRequest)
	}
	return out, nil
}

// Get gives a request with what the client wrote.
func Get(ctx context.Context, q database.Querier, k *personal.Keys, id uuid.UUID) (out coreapi.ClientRequestFull, err error) {
	r, err := one(ctx, q, id, "")
	if err != nil {
		return out, err
	}
	if r == nil {
		return out, record.NotFound
	}
	if err := reach.Check(ctx, r.office); err != nil {
		return out, err
	}
	out.Request = r.ClientRequest
	if out.Details, err = r.details(ctx, k); err != nil {
		return out, err
	}
	if out.Currency, err = organisation.OfficeCurrency(ctx, q, r.office); err != nil {
		return out, err
	}
	who, err := clients.Holders(ctx, q, []uuid.UUID{r.Who})
	if err != nil {
		return out, err
	}
	if staff := who[r.Who].Staff; staff != nil {
		name, err := organisation.EmployeeName(ctx, q, *staff)
		if err != nil {
			return out, err
		}
		out.Officer = &coreapi.Named{Id: *staff, Name: name}
	}
	return out, nil
}

// Own is a request as the client sees it.
type Own struct {
	coreapi.ClientRequest
	Details coreapi.ClientRequestDetails
}

// OfClient gives the last requests of a client, the newest first.
func OfClient(ctx context.Context, q database.Querier, k *personal.Keys, client uuid.UUID) ([]Own, error) {
	list, err := read(ctx, q, `WHERE r.client_id = $1 ORDER BY r.id DESC LIMIT 50`, client)
	out := make([]Own, len(list))
	for n := range list {
		if out[n].Details, err = list[n].details(ctx, k); err != nil {
			return nil, err
		}
		out[n].ClientRequest = list[n].ClientRequest
	}
	return out, err
}

// Join takes the requests of clients along who move or are joined.
func (m *Module) Join(c *clients.Module) {
	c.Moved = append(c.Moved, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, _ change.Record, client uuid.UUID, w clients.Way) error {
		_, err := tx.Exec(ctx, `UPDATE requests.request SET office_id = $2 WHERE client_id = $1 AND state IN ('open', 'working')`, client, w.To)
		return err
	})
	c.Joined = append(c.Joined, func(ctx context.Context, tx pgx.Tx, _ change.Record, from, to uuid.UUID) error {
		_, err := tx.Exec(ctx, `UPDATE requests.request SET client_id = $2 WHERE client_id = $1`, from, to)
		return err
	})
}
