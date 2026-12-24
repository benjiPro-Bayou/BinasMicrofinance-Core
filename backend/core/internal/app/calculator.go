package app

import (
	"context"

	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
)

func (a *App) ListCalculatorProducts(ctx context.Context, _ coreapi.ListCalculatorProductsRequestObject) (coreapi.ListCalculatorProductsResponseObject, error) {
	found, err := products.CalculatorProducts(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListCalculatorProducts200JSONResponse(found), nil
}

func (a *App) CalculateLoans(ctx context.Context, r coreapi.CalculateLoansRequestObject) (coreapi.CalculateLoansResponseObject, error) {
	found, err := products.Calculate(ctx, current(ctx).Pool, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.CalculateLoans200JSONResponse(found), nil
}

func (a *App) CalculateLoanCapacity(ctx context.Context, r coreapi.CalculateLoanCapacityRequestObject) (coreapi.CalculateLoanCapacityResponseObject, error) {
	found, err := products.Capacity(ctx, current(ctx).Pool, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.CalculateLoanCapacity200JSONResponse(found), nil
}

func (a *App) CalculateEarlyPayment(ctx context.Context, r coreapi.CalculateEarlyPaymentRequestObject) (coreapi.CalculateEarlyPaymentResponseObject, error) {
	found, err := products.EarlyPayment(ctx, current(ctx).Pool, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.CalculateEarlyPayment200JSONResponse(found), nil
}
