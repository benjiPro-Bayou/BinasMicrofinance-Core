package door

import (
	"context"

	"github.com/google/uuid"

	"binascore.local/backend/client/internal/paper"
	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
)

// The pages of the app after the sign in. Each question goes to the core with
// the token beside it.

// page asks the core about the client of the token.
func page[Out any](ctx context.Context, d *Door, path string, in any) (Out, error) {
	return ask[Out](ctx, d, path, nil, from(ctx).proof(), with("in", in))
}

type about struct {
	ID uuid.UUID `json:"id"`
}

func (d *Door) ListAccounts(ctx context.Context, _ clientapi.ListAccountsRequestObject) (clientapi.ListAccountsResponseObject, error) {
	out, err := page[clientapi.Accounts](ctx, d, "/accounts", nil)
	return clientapi.ListAccounts200JSONResponse(out), err
}

func (d *Door) GetAccount(ctx context.Context, r clientapi.GetAccountRequestObject) (clientapi.GetAccountResponseObject, error) {
	out, err := page[clientapi.AccountPage](ctx, d, "/accounts/one", about{r.Id})
	return clientapi.GetAccount200JSONResponse(out), err
}

func (d *Door) GetLoan(ctx context.Context, r clientapi.GetLoanRequestObject) (clientapi.GetLoanResponseObject, error) {
	out, err := page[clientapi.LoanPage](ctx, d, "/loans/one", about{r.Id})
	return clientapi.GetLoan200JSONResponse(out), err
}

type period struct {
	Account uuid.UUID `json:"account"`
	From    day.Date  `json:"from"`
	Until   day.Date  `json:"until"`
}

func (d *Door) GetStatement(ctx context.Context, r clientapi.GetStatementRequestObject) (clientapi.GetStatementResponseObject, error) {
	out, err := page[clientapi.Statement](ctx, d, "/statement", period{r.Params.Account, r.Params.From, r.Params.Until})
	return clientapi.GetStatement200JSONResponse(out), err
}

// MakeStatementFile asks for the same lines as the screen and puts them into a
// file. The core never hears the password.
func (d *Door) MakeStatementFile(ctx context.Context, r clientapi.MakeStatementFileRequestObject) (clientapi.MakeStatementFileResponseObject, error) {
	for _, letter := range r.Body.Password {
		if letter < ' ' || letter > '~' {
			return nil, httpapi.Wrong("password", "password_letters", "use only letters of the Latin alphabet, digits and signs, so that every reader takes the password")
		}
	}
	s, err := page[clientapi.Statement](ctx, d, "/statement", period{r.Body.Account, r.Body.From, r.Body.Until})
	if err != nil {
		return nil, err
	}
	about, err := d.start(ctx)
	if err != nil {
		return nil, err
	}
	v := from(ctx)
	h := paper.Head{Institution: about.Name, Color: about.Color, Check: "https://" + v.host + "/app/check", Language: "en", Password: r.Body.Password}
	if r.Body.Language != nil {
		h.Language = *r.Body.Language
	}
	out, err := paper.Make(ctx, v.in.Pool, h, s)
	return clientapi.MakeStatementFile200JSONResponse(out), err
}

func (d *Door) ListProducts(ctx context.Context, _ clientapi.ListProductsRequestObject) (clientapi.ListProductsResponseObject, error) {
	out, err := page[clientapi.Products](ctx, d, "/products", nil)
	return clientapi.ListProducts200JSONResponse(out), err
}

func (d *Door) AskLoanCost(ctx context.Context, r clientapi.AskLoanCostRequestObject) (clientapi.AskLoanCostResponseObject, error) {
	out, err := page[clientapi.LoanCost](ctx, d, "/loan-cost", r.Body)
	return clientapi.AskLoanCost200JSONResponse(out), err
}

func (d *Door) ListRequests(ctx context.Context, _ clientapi.ListRequestsRequestObject) (clientapi.ListRequestsResponseObject, error) {
	out, err := page[clientapi.Requests](ctx, d, "/requests", nil)
	return clientapi.ListRequests200JSONResponse(out), err
}

func (d *Door) MakeRequest(ctx context.Context, r clientapi.MakeRequestRequestObject) (clientapi.MakeRequestResponseObject, error) {
	out, err := page[clientapi.Done](ctx, d, "/requests/new", r.Body)
	return clientapi.MakeRequest200JSONResponse(out), err
}

func (d *Door) WithdrawRequest(ctx context.Context, r clientapi.WithdrawRequestRequestObject) (clientapi.WithdrawRequestResponseObject, error) {
	out, err := page[clientapi.Done](ctx, d, "/requests/withdraw", about{r.Id})
	return clientapi.WithdrawRequest200JSONResponse(out), err
}

func (d *Door) ListGuarantees(ctx context.Context, _ clientapi.ListGuaranteesRequestObject) (clientapi.ListGuaranteesResponseObject, error) {
	out, err := page[clientapi.Guarantees](ctx, d, "/guarantees", nil)
	return clientapi.ListGuarantees200JSONResponse(out), err
}

func (d *Door) AnswerGuarantee(ctx context.Context, r clientapi.AnswerGuaranteeRequestObject) (clientapi.AnswerGuaranteeResponseObject, error) {
	out, err := page[clientapi.Done](ctx, d, "/guarantees/answer", map[string]any{"id": r.Id, "yes": r.Body.Yes, "pin": r.Body.Pin})
	return clientapi.AnswerGuarantee200JSONResponse(out), err
}

func (d *Door) ListComplaints(ctx context.Context, _ clientapi.ListComplaintsRequestObject) (clientapi.ListComplaintsResponseObject, error) {
	out, err := page[clientapi.Complaints](ctx, d, "/complaints", nil)
	return clientapi.ListComplaints200JSONResponse(out), err
}

func (d *Door) MakeComplaint(ctx context.Context, r clientapi.MakeComplaintRequestObject) (clientapi.MakeComplaintResponseObject, error) {
	out, err := page[clientapi.Complaint](ctx, d, "/complaints/new", r.Body)
	return clientapi.MakeComplaint200JSONResponse(out), err
}

func (d *Door) ListMessages(ctx context.Context, r clientapi.ListMessagesRequestObject) (clientapi.ListMessagesResponseObject, error) {
	out, err := page[clientapi.Inbox](ctx, d, "/inbox", map[string]any{"cursor": r.Params.Cursor})
	return clientapi.ListMessages200JSONResponse(out), err
}

func (d *Door) ReadMessages(ctx context.Context, r clientapi.ReadMessagesRequestObject) (clientapi.ReadMessagesResponseObject, error) {
	out, err := page[clientapi.Done](ctx, d, "/inbox/read", r.Body)
	return clientapi.ReadMessages200JSONResponse(out), err
}

func (d *Door) GetWays(ctx context.Context, _ clientapi.GetWaysRequestObject) (clientapi.GetWaysResponseObject, error) {
	out, err := page[clientapi.Ways](ctx, d, "/ways", nil)
	return clientapi.GetWays200JSONResponse(out), err
}

func (d *Door) SaveWays(ctx context.Context, r clientapi.SaveWaysRequestObject) (clientapi.SaveWaysResponseObject, error) {
	out, err := page[clientapi.Done](ctx, d, "/ways/save", r.Body)
	return clientapi.SaveWays200JSONResponse(out), err
}

func (d *Door) GetMyData(ctx context.Context, _ clientapi.GetMyDataRequestObject) (clientapi.GetMyDataResponseObject, error) {
	out, err := page[clientapi.MyData](ctx, d, "/my-data", nil)
	return clientapi.GetMyData200JSONResponse(out), err
}

func (d *Door) SavePermission(ctx context.Context, r clientapi.SavePermissionRequestObject) (clientapi.SavePermissionResponseObject, error) {
	out, err := page[clientapi.Done](ctx, d, "/my-data/permission", r.Body)
	return clientapi.SavePermission200JSONResponse(out), err
}

func (d *Door) ListBranches(ctx context.Context, _ clientapi.ListBranchesRequestObject) (clientapi.ListBranchesResponseObject, error) {
	out, err := page[clientapi.Branches](ctx, d, "/branches", nil)
	return clientapi.ListBranches200JSONResponse(out), err
}
