package door

import (
	"context"

	"binascore.local/backend/gen/clientapi"
)

// The wallet and the loans that a client takes on the phone.

func (d *Door) ListWallets(ctx context.Context, _ clientapi.ListWalletsRequestObject) (clientapi.ListWalletsResponseObject, error) {
	out, err := page[clientapi.WalletChoices](ctx, d, "/wallets", nil)
	return clientapi.ListWallets200JSONResponse(out), err
}

func (d *Door) OpenWallet(ctx context.Context, r clientapi.OpenWalletRequestObject) (clientapi.OpenWalletResponseObject, error) {
	out, err := page[clientapi.Done](ctx, d, "/wallets/open", r.Body)
	return clientapi.OpenWallet200JSONResponse(out), err
}

func (d *Door) ListPhoneLoans(ctx context.Context, r clientapi.ListPhoneLoansRequestObject) (clientapi.ListPhoneLoansResponseObject, error) {
	out, err := page[clientapi.PhoneLoans](ctx, d, "/phone-loans", map[string]any{"language": r.Params.Language})
	return clientapi.ListPhoneLoans200JSONResponse(out), err
}

func (d *Door) CostPhoneLoan(ctx context.Context, r clientapi.CostPhoneLoanRequestObject) (clientapi.CostPhoneLoanResponseObject, error) {
	out, err := page[clientapi.PhoneLoanFacts](ctx, d, "/phone-loans/cost", map[string]any{"offer": r.Id, "ask": r.Body})
	return clientapi.CostPhoneLoan200JSONResponse(out), err
}

func (d *Door) TakePhoneLoan(ctx context.Context, r clientapi.TakePhoneLoanRequestObject) (clientapi.TakePhoneLoanResponseObject, error) {
	out, err := page[clientapi.Done](ctx, d, "/phone-loans/take", map[string]any{"offer": r.Id, "yes": r.Body})
	return clientapi.TakePhoneLoan200JSONResponse(out), err
}

func (d *Door) GiveLoanBack(ctx context.Context, r clientapi.GiveLoanBackRequestObject) (clientapi.GiveLoanBackResponseObject, error) {
	out, err := page[clientapi.Done](ctx, d, "/loans/give-back", map[string]any{"id": r.Id, "pin": r.Body.Pin})
	return clientapi.GiveLoanBack200JSONResponse(out), err
}
