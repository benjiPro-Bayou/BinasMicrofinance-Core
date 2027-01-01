package app

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/devices"
	"binascore.local/backend/core/internal/menus"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
)

// clientDoor is what the program for clients may ask. Everything that a client
// may do is decided here and not there.
func (a *App) clientDoor(keys *inside.Keys) *inside.Door {
	d := inside.NewDoor(a.institutions, keys, a.log)
	inside.Handle(d, "POST /phones/challenge", func(ctx context.Context, i *program.Institution, _ *http.Request, _ struct{}) (inside.PhoneChallenge, error) {
		return a.devices.Challenge(ctx, i)
	})
	opens(d, "POST /phones/start", a.devices.Start)
	opens(d, "POST /phones/language", a.devices.Speak)
	opens(d, "POST /phones/join", a.devices.Joins)
	opens(d, "POST /phones/new", a.devices.NewPhone)
	opens(d, "POST /phones/forgot", a.devices.Forgot)
	opens(d, "POST /phones/tries/look", a.devices.Look)
	opens(d, "POST /phones/tries/code", a.devices.Code)
	opens(d, "POST /phones/tries/code-again", a.devices.CodeAgain)
	opens(d, "POST /phones/tries/pin", a.devices.PIN)
	opens(d, "POST /phones/tries/password", a.devices.Password)
	opens(d, "POST /phones/tries/proof", a.devices.Proof)
	opens(d, "POST /phones/questions", a.devices.Questions)
	opens(d, "POST /phones/questions/answer", a.devices.Answer)
	opens(d, "POST /phones/sign-in", a.devices.SignIn)
	opens(d, "POST /phones/session", a.devices.Who)
	opens(d, "POST /phones/sign-out", a.devices.SignOut)
	opens(d, "POST /phones/mine", a.devices.Mine)
	opens(d, "POST /phones/mine/stop", a.devices.Stop)
	opens(d, "POST /phones/mine/secret", a.devices.Secret)
	opens(d, "POST /phones/menu", func(ctx context.Context, i *program.Institution, in inside.ClientMenu) (coreapi.MyMenu, error) {
		if in.Menu != string(coreapi.MenuClientApp) && in.Menu != string(coreapi.MenuOnlineBanking) {
			return coreapi.MyMenu{}, record.NotFound
		}
		client, app, err := a.devices.Client(ctx, i, in.Token)
		if err != nil {
			return coreapi.MyMenu{}, err
		}
		return menus.OfClient(ctx, i, client, in, app)
	})
	opens(d, "POST /phones/web/join", a.devices.WebJoins)
	opens(d, "POST /phones/web/sign-in", a.devices.WebSignIn)
	opens(d, "POST /phones/web/in", a.devices.WebIn)
	opens(d, "POST /phones/web/forgot", a.devices.WebForgot)
	opens(d, "POST /phones/web/code", a.devices.WebCode)
	opens(d, "POST /phones/web/app", a.devices.WebApp)
	opens(d, "POST /phones/web/app/start", a.devices.WebAppStart)
	opens(d, "POST /phones/web/app/link", a.devices.WebAppLink)
	opens(d, "POST /phones/web/app/unlink", a.devices.WebAppUnlink)
	opens(d, "POST /phones/web/recovery", a.devices.WebRecovery)
	a.webDoor(d)
	a.aliasDoor(d)
	a.pageDoor(d)
	a.payDoor(d)
	a.miniAppDoor(d)
	a.walletDoor(d)
	return d
}

func opens[In, Out any](d *inside.Door, address string, do func(context.Context, *program.Institution, In) (Out, error)) {
	inside.Handle(d, address, func(ctx context.Context, i *program.Institution, _ *http.Request, in In) (Out, error) {
		out, err := do(ctx, i, in)
		var p httpapi.Problem
		if errors.As(err, &p) && p.Status < 500 { // what is wrong, in words for the client
			err = inside.Refusal{Status: p.Status, Code: p.Code, Message: p.Message}
		}
		return out, err
	})
}

// phonesWait says which phones of a list wait for a second person.
func phonesWait(ctx context.Context, q database.Querier, list []coreapi.PhoneRegistration) error {
	ids := make([]uuid.UUID, len(list))
	for n, r := range list {
		ids[n] = r.Id
	}
	waits, err := approvals.Waiting(ctx, q, devices.Registration, ids)
	for n := range list {
		if w, there := waits[list[n].Id]; there {
			list[n].Waits = &w
		}
	}
	return err
}

func (a *App) ListClientPhones(ctx context.Context, r coreapi.ListClientPhonesRequestObject) (coreapi.ListClientPhonesResponseObject, error) {
	q := current(ctx).Pool
	out, err := devices.Of(ctx, q, r.Id)
	if err == nil {
		err = phonesWait(ctx, q, out.Items)
	}
	if err == nil {
		out.Waits, err = waitsFor(ctx, q, r.Id, "devices.access")
	}
	if err != nil {
		return nil, err
	}
	return coreapi.ListClientPhones200JSONResponse(out), nil
}

func (a *App) ResetClientAccess(ctx context.Context, r coreapi.ResetClientAccessRequestObject) (coreapi.ResetClientAccessResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return a.devices.Reset(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ResetClientAccess200JSONResponse(d), nil
}

func (a *App) ListClientPhoneRegistrations(ctx context.Context, r coreapi.ListClientPhoneRegistrationsRequestObject) (coreapi.ListClientPhoneRegistrationsResponseObject, error) {
	q := current(ctx).Pool
	out, err := devices.List(ctx, q, r.Params)
	if err == nil {
		err = phonesWait(ctx, q, out.Items)
	}
	if err != nil {
		return nil, err
	}
	return coreapi.ListClientPhoneRegistrations200JSONResponse(out), nil
}

func (a *App) CountClientPhones(ctx context.Context, _ coreapi.CountClientPhonesRequestObject) (coreapi.CountClientPhonesResponseObject, error) {
	out, err := devices.Numbers(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.CountClientPhones200JSONResponse(out), nil
}

func (a *App) GetPhoneRule(ctx context.Context, _ coreapi.GetPhoneRuleRequestObject) (coreapi.GetPhoneRuleResponseObject, error) {
	out, err := devices.Rule(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetPhoneRule200JSONResponse(out), nil
}

func (a *App) SavePhoneRule(ctx context.Context, r coreapi.SavePhoneRuleRequestObject) (coreapi.SavePhoneRuleResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return devices.SaveRule(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SavePhoneRule200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListPhoneAlerts(ctx context.Context, r coreapi.ListPhoneAlertsRequestObject) (coreapi.ListPhoneAlertsResponseObject, error) {
	q := current(ctx).Pool
	out, err := devices.Alerts(ctx, q, r.Params)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(out.Items))
	for n, x := range out.Items {
		ids[n] = x.Id
	}
	waits, err := approvals.Waiting(ctx, q, devices.Alert, ids)
	if err != nil {
		return nil, err
	}
	for n := range out.Items {
		if w, there := waits[out.Items[n].Id]; there {
			out.Items[n].Waits = &w
		}
	}
	return coreapi.ListPhoneAlerts200JSONResponse(out), nil
}

func (a *App) LookAtPhoneAlert(ctx context.Context, r coreapi.LookAtPhoneAlertRequestObject) (coreapi.LookAtPhoneAlertResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return devices.LookAt(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.LookAtPhoneAlert200JSONResponse(d), nil
}

func (a *App) GetClientPhone(ctx context.Context, r coreapi.GetClientPhoneRequestObject) (coreapi.GetClientPhoneResponseObject, error) {
	q := current(ctx).Pool
	out, err := devices.PhoneOf(ctx, q, r.Id)
	if err == nil {
		err = phonesWait(ctx, q, out.Items)
	}
	if err == nil {
		out.Waits, err = waitsFor(ctx, q, r.Id, devices.Phone)
	}
	if err != nil {
		return nil, err
	}
	return coreapi.GetClientPhone200JSONResponse(out), nil
}

func (a *App) GetClientPhoneNumber(ctx context.Context, r coreapi.GetClientPhoneNumberRequestObject) (coreapi.GetClientPhoneNumberResponseObject, error) {
	i := current(ctx)
	number, l, err := devices.WholeNumber(ctx, i.Pool, r.Id)
	if err == nil {
		err = noted(ctx, i, action.Name("devices.phone.number"), l)
	}
	if err != nil {
		return nil, err
	}
	return coreapi.GetClientPhoneNumber200JSONResponse{Number: number}, nil
}

func (a *App) BlockClientPhone(ctx context.Context, r coreapi.BlockClientPhoneRequestObject) (coreapi.BlockClientPhoneResponseObject, error) {
	d, err := a.actWithKeys(ctx, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) error {
		return a.devices.BlockAll(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.BlockClientPhone200JSONResponse(d), nil
}

func (a *App) GetPhoneRegistration(ctx context.Context, r coreapi.GetPhoneRegistrationRequestObject) (coreapi.GetPhoneRegistrationResponseObject, error) {
	q := current(ctx).Pool
	out, err := devices.Get(ctx, q, r.Id)
	if err == nil {
		out.Registration.Waits, err = waitsFor(ctx, q, r.Id, devices.Registration)
	}
	if err != nil {
		return nil, err
	}
	return coreapi.GetPhoneRegistration200JSONResponse(out), nil
}

func (a *App) GetPhoneRegistrationFile(ctx context.Context, r coreapi.GetPhoneRegistrationFileRequestObject) (coreapi.GetPhoneRegistrationFileResponseObject, error) {
	i := current(ctx)
	l, err := devices.HasFile(ctx, i.Pool, r.Id, r.File)
	if err == nil {
		err = noted(ctx, i, action.Name("devices.registration.view"), l)
	}
	if err != nil {
		return nil, err
	}
	content, size, err := a.files.Read(ctx, i, r.File)
	if err != nil {
		return nil, err
	}
	return coreapi.GetPhoneRegistrationFile200ApplicationoctetStreamResponse{Body: content, ContentLength: size}, nil
}

// phoneSaved runs a change of one registration that may send a message.
func (a *App) phoneSaved(ctx context.Context, work func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error)) (coreapi.SavedJSONResponse, error) {
	k, err := current(ctx).Keys(ctx)
	if err != nil {
		return coreapi.SavedJSONResponse{}, err
	}
	return save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) { return work(ctx, tx, k, c) })
}

func (a *App) BlockPhoneRegistration(ctx context.Context, r coreapi.BlockPhoneRegistrationRequestObject) (coreapi.BlockPhoneRegistrationResponseObject, error) {
	s, err := a.phoneSaved(ctx, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.devices.Block(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.BlockPhoneRegistration200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) OpenPhoneRegistration(ctx context.Context, r coreapi.OpenPhoneRegistrationRequestObject) (coreapi.OpenPhoneRegistrationResponseObject, error) {
	s, err := a.phoneSaved(ctx, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.devices.Open(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.OpenPhoneRegistration200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) DecidePhoneRegistration(ctx context.Context, r coreapi.DecidePhoneRegistrationRequestObject) (coreapi.DecidePhoneRegistrationResponseObject, error) {
	s, err := a.phoneSaved(ctx, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.devices.Decide(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.DecidePhoneRegistration200JSONResponse{SavedJSONResponse: s}, nil
}
