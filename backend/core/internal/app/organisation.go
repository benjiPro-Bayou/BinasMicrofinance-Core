package app

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/reach"
)

// changed runs one change through the runner: once for each request number,
// with its audit line, on the held business date.
func changed[T any](ctx context.Context, work func(ctx context.Context, tx pgx.Tx, c change.Record) (T, error)) (T, error) {
	var done T
	in := current(ctx)
	q, err := httpapi.Request(ctx)
	if err != nil {
		return done, err
	}
	keys, err := in.Keys(ctx)
	if err != nil {
		return done, err
	}
	// The second person comes with 1H, which removes this reason.
	q.Approval = change.Approval{NoReason: change.ApprovalsNotBuilt}
	runner := change.Runner{BusinessDate: organisation.HoldBusinessDate, Fingerprint: keys.Fingerprint, MoneyAllowed: in.Vault.MoneyAllowed}
	answer, _, err := runner.Do(ctx, in.Pool, q, func(ctx context.Context, tx pgx.Tx, c change.Record) (change.Answer, error) {
		v, err := work(ctx, tx, c)
		if err != nil {
			return change.Answer{}, err
		}
		return answerOf(v)
	})
	if err != nil {
		return done, err
	}
	return done, json.Unmarshal(answer.Body, &done)
}

// save is a change of one record that gives its new version.
func save(ctx context.Context, work func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error)) (coreapi.SavedJSONResponse, error) {
	s, err := changed(ctx, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.Saved, error) {
		version, err := work(ctx, tx, c)
		return coreapi.Saved{Version: version}, err
	})
	return coreapi.SavedJSONResponse(s), err
}

func (a *App) GetInstitution(ctx context.Context, r coreapi.GetInstitutionRequestObject) (coreapi.GetInstitutionResponseObject, error) {
	found, err := organisation.Institution(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetInstitution200JSONResponse(found), nil
}

func (a *App) SaveInstitution(ctx context.Context, r coreapi.SaveInstitutionRequestObject) (coreapi.SaveInstitutionResponseObject, error) {
	s, err := save(ctx, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return organisation.SaveInstitution(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveInstitution200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListLevels(ctx context.Context, r coreapi.ListLevelsRequestObject) (coreapi.ListLevelsResponseObject, error) {
	list, err := organisation.Levels(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListLevels200JSONResponse{Items: list}, nil
}

func (a *App) SaveLevel(ctx context.Context, r coreapi.SaveLevelRequestObject) (coreapi.SaveLevelResponseObject, error) {
	s, err := save(ctx, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return organisation.SaveLevel(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveLevel200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListOffices(ctx context.Context, r coreapi.ListOfficesRequestObject) (coreapi.ListOfficesResponseObject, error) {
	list, err := organisation.Offices(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListOffices200JSONResponse(list), nil
}

func (a *App) GetOffice(ctx context.Context, r coreapi.GetOfficeRequestObject) (coreapi.GetOfficeResponseObject, error) {
	if err := reach.Check(ctx, r.Id); err != nil {
		return nil, err
	}
	found, err := organisation.Office(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetOffice200JSONResponse(found), nil
}

func (a *App) SaveOffice(ctx context.Context, r coreapi.SaveOfficeRequestObject) (coreapi.SaveOfficeResponseObject, error) {
	s, err := save(ctx, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return organisation.SaveOffice(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveOffice200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) MoveOffice(ctx context.Context, r coreapi.MoveOfficeRequestObject) (coreapi.MoveOfficeResponseObject, error) {
	s, err := save(ctx, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return organisation.MoveOffice(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.MoveOffice200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) CloseOffice(ctx context.Context, r coreapi.CloseOfficeRequestObject) (coreapi.CloseOfficeResponseObject, error) {
	s, err := save(ctx, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return organisation.CloseOffice(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.CloseOffice200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListEmployees(ctx context.Context, r coreapi.ListEmployeesRequestObject) (coreapi.ListEmployeesResponseObject, error) {
	keys, err := current(ctx).Keys(ctx)
	if err != nil {
		return nil, err
	}
	found, err := organisation.Employees(ctx, current(ctx).Pool, keys, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListEmployees200JSONResponse(found), nil
}

func (a *App) GetEmployee(ctx context.Context, r coreapi.GetEmployeeRequestObject) (coreapi.GetEmployeeResponseObject, error) {
	keys, err := current(ctx).Keys(ctx)
	if err != nil {
		return nil, err
	}
	found, err := organisation.Employee(ctx, current(ctx).Pool, keys, r.Id)
	if err != nil {
		return nil, err
	}
	if err := reach.Check(ctx, found.Office.Id); err != nil {
		return nil, err
	}
	return coreapi.GetEmployee200JSONResponse(found), nil
}

func (a *App) SaveEmployee(ctx context.Context, r coreapi.SaveEmployeeRequestObject) (coreapi.SaveEmployeeResponseObject, error) {
	keys, err := current(ctx).Keys(ctx)
	if err != nil {
		return nil, err
	}
	s, err := save(ctx, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		version, err := organisation.SaveEmployee(ctx, tx, keys, c, r.Id, *r.Body)
		if err == nil && r.Body.Status == coreapi.EmployeeInputStatusInactive {
			err = a.access.EmployeeLeft(reach.Without(ctx), tx, c, r.Id)
		}
		return version, err
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveEmployee200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListCountries(ctx context.Context, r coreapi.ListCountriesRequestObject) (coreapi.ListCountriesResponseObject, error) {
	list, err := organisation.Countries(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListCountries200JSONResponse{Items: list}, nil
}

func (a *App) SaveCountry(ctx context.Context, r coreapi.SaveCountryRequestObject) (coreapi.SaveCountryResponseObject, error) {
	s, err := save(ctx, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return organisation.SaveCountry(ctx, tx, c, r.Country, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveCountry200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListTaxes(ctx context.Context, r coreapi.ListTaxesRequestObject) (coreapi.ListTaxesResponseObject, error) {
	list, err := organisation.Taxes(ctx, current(ctx).Pool, r.Country)
	if err != nil {
		return nil, err
	}
	return coreapi.ListTaxes200JSONResponse{Items: list}, nil
}

func (a *App) SaveTax(ctx context.Context, r coreapi.SaveTaxRequestObject) (coreapi.SaveTaxResponseObject, error) {
	s, err := save(ctx, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return organisation.SaveTax(ctx, tx, c, r.Country, r.From, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveTax200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListCurrencies(ctx context.Context, r coreapi.ListCurrenciesRequestObject) (coreapi.ListCurrenciesResponseObject, error) {
	list, err := organisation.Currencies(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListCurrencies200JSONResponse{Items: list}, nil
}

func (a *App) SaveCurrency(ctx context.Context, r coreapi.SaveCurrencyRequestObject) (coreapi.SaveCurrencyResponseObject, error) {
	s, err := save(ctx, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return organisation.SaveCurrency(ctx, tx, c, r.Currency, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveCurrency200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListFunds(ctx context.Context, r coreapi.ListFundsRequestObject) (coreapi.ListFundsResponseObject, error) {
	list, err := organisation.Funds(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListFunds200JSONResponse{Items: list}, nil
}

func (a *App) SaveFund(ctx context.Context, r coreapi.SaveFundRequestObject) (coreapi.SaveFundResponseObject, error) {
	s, err := save(ctx, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return organisation.SaveFund(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveFund200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListPaymentTypes(ctx context.Context, r coreapi.ListPaymentTypesRequestObject) (coreapi.ListPaymentTypesResponseObject, error) {
	list, err := organisation.PaymentTypes(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListPaymentTypes200JSONResponse{Items: list}, nil
}

func (a *App) SavePaymentType(ctx context.Context, r coreapi.SavePaymentTypeRequestObject) (coreapi.SavePaymentTypeResponseObject, error) {
	s, err := save(ctx, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return organisation.SavePaymentType(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SavePaymentType200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListHolidays(ctx context.Context, r coreapi.ListHolidaysRequestObject) (coreapi.ListHolidaysResponseObject, error) {
	list, err := organisation.Holidays(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListHolidays200JSONResponse(list), nil
}

func (a *App) SaveHoliday(ctx context.Context, r coreapi.SaveHolidayRequestObject) (coreapi.SaveHolidayResponseObject, error) {
	s, err := save(ctx, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return organisation.SaveHoliday(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveHoliday200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListSettings(ctx context.Context, r coreapi.ListSettingsRequestObject) (coreapi.ListSettingsResponseObject, error) {
	list, err := organisation.Settings(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListSettings200JSONResponse{Items: list}, nil
}

func (a *App) SaveSetting(ctx context.Context, r coreapi.SaveSettingRequestObject) (coreapi.SaveSettingResponseObject, error) {
	s, err := save(ctx, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return organisation.SaveSetting(ctx, tx, c, r.Setting, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveSetting200JSONResponse{SavedJSONResponse: s}, nil
}
