package app

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/field"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
)

// Both cookies can only be read by the server, are sent only over an
// encrypted connection (or on the same computer), and never go along with a
// request that another site starts.
const (
	sessionCookie = "__Host-binas_session"
	knownCookie   = "__Host-binas_browser"
)

// visit is what a request says about where it comes from, and the way to give
// the browser a cookie.
type visit struct {
	access.Visitor
	w    http.ResponseWriter
	host string
}

type visitKey struct{}

func visitOf(ctx context.Context) visit { return ctx.Value(visitKey{}).(visit) }

func visitor(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := visit{w: w, host: r.Host}
		v.Origin, v.Device = origin(r), httpapi.Browser(r.UserAgent())
		if way, key, _ := strings.Cut(r.Header.Get("Authorization"), " "); strings.EqualFold(way, "Bearer") {
			v.Key = strings.TrimSpace(key)
		}
		if v.Field, _ = r.Context().Value(fieldKey{}).(bool); v.Field {
			v.Key, v.Token = "", ""
			if t := r.Header.Get(fieldToken); len(t) <= 100 {
				v.Token = t
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), visitKey{}, v)))
			return
		}
		for name, to := range map[string]*string{sessionCookie: &v.Token, knownCookie: &v.Known} {
			if c, err := r.Cookie(name); err == nil && len(c.Value) <= 100 {
				*to = c.Value
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), visitKey{}, v)))
	})
}

// origin is the network address. The entry sets the header itself and takes
// away what somebody else wrote there; only the entry reaches this program.
func origin(r *http.Request) string {
	list := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
	if a := net.ParseIP(strings.TrimSpace(list[len(list)-1])); a != nil {
		return a.String()
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}

func (v visit) cookie(name, value string, age time.Duration) {
	c := &http.Cookie{Name: name, Value: value, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode}
	switch {
	case value == "":
		c.MaxAge = -1
	case age > 0:
		c.MaxAge = int(age / time.Second)
	}
	http.SetCookie(v.w, c)
}

func (v visit) keep(o access.Opened) {
	if v.Field {
		// The app keeps it itself; a browser of somebody else has no use for it.
		v.w.Header().Set(fieldToken, o.Token)
		return
	}
	if o.Token != "" {
		v.cookie(sessionCookie, o.Token, 0) // until the browser closes
	}
	if o.Known != "" {
		v.cookie(knownCookie, o.Known, 400*24*time.Hour)
	}
}

func (a *App) authorise(ctx context.Context, d action.Definition) (context.Context, change.Actor, error) {
	if r, is := replayed(ctx); is {
		return a.access.MakerAgain(ctx, current(ctx), r.Maker, r.Origin, d, r.Amount)
	}
	v := visitOf(ctx)
	if v.Field && !inField(d) {
		return ctx, change.Actor{}, httpapi.Problem{Status: http.StatusForbidden, Code: "not_in_field", Message: "this is not done with the field app"}
	}
	with, actor, err := a.access.Authorise(ctx, current(ctx), v.Visitor, d)
	if err == nil && v.Field {
		err = field.Allowed(with, current(ctx).Pool, d)
	}
	return with, actor, err
}

// live connects a page to what is new for its user.
func (a *App) live(guard *httpapi.Guard) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		in := current(r.Context())
		user, valid, err := a.access.Live(r.Context(), in, visitOf(r.Context()).Visitor)
		if err != nil {
			guard.Refuse(w, r, err)
			return
		}
		a.hubs[in.Code].Serve(w, r, in.Config.Hosts, user, valid)
	})
}

func (a *App) StartSignIn(ctx context.Context, r coreapi.StartSignInRequestObject) (coreapi.StartSignInResponseObject, error) {
	v := visitOf(ctx)
	step, opened, err := a.access.Start(ctx, current(ctx), v.Visitor, *r.Body)
	if err != nil {
		return nil, err
	}
	v.keep(opened)
	return coreapi.StartSignIn200JSONResponse(step), nil
}

func (a *App) ProveSignIn(ctx context.Context, r coreapi.ProveSignInRequestObject) (coreapi.ProveSignInResponseObject, error) {
	v := visitOf(ctx)
	step, opened, err := a.access.Prove(ctx, current(ctx), v.Visitor, r.Body.Code)
	if err != nil {
		return nil, err
	}
	v.keep(opened)
	return coreapi.ProveSignIn200JSONResponse(step), nil
}

func (a *App) SendSignInCode(ctx context.Context, _ coreapi.SendSignInCodeRequestObject) (coreapi.SendSignInCodeResponseObject, error) {
	step, err := a.access.CodeAgain(ctx, current(ctx), visitOf(ctx).Visitor)
	if err != nil {
		return nil, err
	}
	return coreapi.SendSignInCode200JSONResponse(step), nil
}

func (a *App) ForgotPassword(ctx context.Context, r coreapi.ForgotPasswordRequestObject) (coreapi.ForgotPasswordResponseObject, error) {
	asked, err := a.access.Forgotten(ctx, current(ctx), visitOf(ctx).Visitor, r.Body.Username)
	if err != nil {
		return nil, err
	}
	return coreapi.ForgotPassword200JSONResponse(asked), nil
}

var isDone = coreapi.Done{Done: true}

func (a *App) ChoosePassword(ctx context.Context, r coreapi.ChoosePasswordRequestObject) (coreapi.ChoosePasswordResponseObject, error) {
	if err := a.access.Choose(ctx, current(ctx), visitOf(ctx).Visitor, *r.Body); err != nil {
		return nil, err
	}
	return coreapi.ChoosePassword200JSONResponse(isDone), nil
}

func (a *App) GetMe(ctx context.Context, _ coreapi.GetMeRequestObject) (coreapi.GetMeResponseObject, error) {
	me, err := a.access.Me(ctx, current(ctx))
	if err != nil {
		return nil, err
	}
	return coreapi.GetMe200JSONResponse(me), nil
}

func (a *App) SignOut(ctx context.Context, _ coreapi.SignOutRequestObject) (coreapi.SignOutResponseObject, error) {
	if err := a.access.SignOut(ctx, current(ctx)); err != nil {
		return nil, err
	}
	if v := visitOf(ctx); !v.Field {
		v.cookie(sessionCookie, "", 0)
	}
	return coreapi.SignOut200JSONResponse(isDone), nil
}

func (a *App) SendOwnCode(ctx context.Context, _ coreapi.SendOwnCodeRequestObject) (coreapi.SendOwnCodeResponseObject, error) {
	asked, err := a.access.OwnCode(ctx, current(ctx))
	if err != nil {
		return nil, err
	}
	return coreapi.SendOwnCode200JSONResponse(asked), nil
}

func (a *App) ChangeOwnPassword(ctx context.Context, r coreapi.ChangeOwnPasswordRequestObject) (coreapi.ChangeOwnPasswordResponseObject, error) {
	if err := a.access.ChangePassword(ctx, current(ctx), *r.Body); err != nil {
		return nil, err
	}
	return coreapi.ChangeOwnPassword200JSONResponse(isDone), nil
}

func (a *App) StartApp(ctx context.Context, _ coreapi.StartAppRequestObject) (coreapi.StartAppResponseObject, error) {
	key, err := a.access.StartApp(ctx, current(ctx))
	if err != nil {
		return nil, err
	}
	return coreapi.StartApp200JSONResponse(key), nil
}

func (a *App) LinkApp(ctx context.Context, r coreapi.LinkAppRequestObject) (coreapi.LinkAppResponseObject, error) {
	if err := a.access.LinkApp(ctx, current(ctx), *r.Body); err != nil {
		return nil, err
	}
	return coreapi.LinkApp200JSONResponse(isDone), nil
}

func (a *App) UnlinkApp(ctx context.Context, r coreapi.UnlinkAppRequestObject) (coreapi.UnlinkAppResponseObject, error) {
	if err := a.access.UnlinkApp(ctx, current(ctx), r.Params.ProofCode); err != nil {
		return nil, err
	}
	return coreapi.UnlinkApp200JSONResponse(isDone), nil
}

func (a *App) MakeRecoveryCodes(ctx context.Context, r coreapi.MakeRecoveryCodesRequestObject) (coreapi.MakeRecoveryCodesResponseObject, error) {
	codes, err := a.access.MakeRecoveryCodes(ctx, current(ctx), *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.MakeRecoveryCodes200JSONResponse(codes), nil
}

func (a *App) ListNotices(ctx context.Context, r coreapi.ListNoticesRequestObject) (coreapi.ListNoticesResponseObject, error) {
	list, err := access.Notices(ctx, current(ctx), r.Params.Cursor)
	if err != nil {
		return nil, err
	}
	return coreapi.ListNotices200JSONResponse(list), nil
}

func (a *App) ReadNotices(ctx context.Context, _ coreapi.ReadNoticesRequestObject) (coreapi.ReadNoticesResponseObject, error) {
	if err := access.ReadNotices(ctx, current(ctx)); err != nil {
		return nil, err
	}
	return coreapi.ReadNotices200JSONResponse(isDone), nil
}

func (a *App) ListUsers(ctx context.Context, r coreapi.ListUsersRequestObject) (coreapi.ListUsersResponseObject, error) {
	list, err := access.Users(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListUsers200JSONResponse(list), nil
}

func (a *App) GetUser(ctx context.Context, r coreapi.GetUserRequestObject) (coreapi.GetUserResponseObject, error) {
	u, err := access.User(ctx, current(ctx), r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetUser200JSONResponse(u), nil
}

func (a *App) SaveUser(ctx context.Context, r coreapi.SaveUserRequestObject) (coreapi.SaveUserResponseObject, error) {
	in := current(ctx)
	keys, err := in.Keys(ctx)
	if err != nil {
		return nil, err
	}
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.access.Save(ctx, tx, keys, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	if r.Body.Version > 0 {
		return coreapi.SaveUser200JSONResponse{Version: s.Version}, nil
	}
	sent, err := a.access.SendFirst(ctx, in, r.Id, s.Version)
	if err != nil {
		return nil, err
	}
	return coreapi.SaveUser200JSONResponse(sent), nil
}

func (a *App) ChangeUserPhone(ctx context.Context, r coreapi.ChangeUserPhoneRequestObject) (coreapi.ChangeUserPhoneResponseObject, error) {
	keys, err := current(ctx).Keys(ctx)
	if err != nil {
		return nil, err
	}
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.access.ChangePhone(ctx, tx, keys, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ChangeUserPhone200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ResetUser(ctx context.Context, r coreapi.ResetUserRequestObject) (coreapi.ResetUserResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.access.Reset(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	sent, err := a.access.SendFirst(ctx, current(ctx), r.Id, s.Version)
	if err != nil {
		return nil, err
	}
	return coreapi.ResetUser200JSONResponse(sent), nil
}

// act is a change that gives nothing back.
func act(ctx context.Context, a *App, work func(ctx context.Context, tx pgx.Tx, c change.Record) error) (coreapi.Done, error) {
	return changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.Done, error) {
		return isDone, work(ctx, tx, c)
	})
}

func (a *App) UnlockUser(ctx context.Context, r coreapi.UnlockUserRequestObject) (coreapi.UnlockUserResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error { return access.Unlock(ctx, tx, c, r.Id) })
	if err != nil {
		return nil, err
	}
	return coreapi.UnlockUser200JSONResponse(d), nil
}

func (a *App) UnlinkUserApp(ctx context.Context, r coreapi.UnlinkUserAppRequestObject) (coreapi.UnlinkUserAppResponseObject, error) {
	keys, err := current(ctx).Keys(ctx)
	if err != nil {
		return nil, err
	}
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return a.access.UnlinkUserApp(ctx, tx, keys, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.UnlinkUserApp200JSONResponse(d), nil
}

func (a *App) SignOutUser(ctx context.Context, r coreapi.SignOutUserRequestObject) (coreapi.SignOutUserResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return access.SignOutUser(ctx, tx, c, r.Id)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SignOutUser200JSONResponse(d), nil
}

func (a *App) ListSessions(ctx context.Context, r coreapi.ListSessionsRequestObject) (coreapi.ListSessionsResponseObject, error) {
	list, err := a.access.Sessions(ctx, current(ctx), r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListSessions200JSONResponse(list), nil
}

func (a *App) EndSession(ctx context.Context, r coreapi.EndSessionRequestObject) (coreapi.EndSessionResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return access.EndSession(ctx, tx, c, r.Id)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.EndSession200JSONResponse(d), nil
}

func (a *App) GetSecuritySettings(ctx context.Context, _ coreapi.GetSecuritySettingsRequestObject) (coreapi.GetSecuritySettingsResponseObject, error) {
	s, err := a.access.Settings(ctx, current(ctx), visitOf(ctx).Visitor)
	if err != nil {
		return nil, err
	}
	return coreapi.GetSecuritySettings200JSONResponse(s), nil
}

func (a *App) SaveSecuritySettings(ctx context.Context, r coreapi.SaveSecuritySettingsRequestObject) (coreapi.SaveSecuritySettingsResponseObject, error) {
	v := visitOf(ctx).Visitor
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return access.SaveSettings(ctx, tx, c, v, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	a.access.Forget(current(ctx).Code)
	return coreapi.SaveSecuritySettings200JSONResponse{SavedJSONResponse: s}, nil
}

// AddFirstAdministrator helps a new system to start, see access.AddFirst.
func (a *App) AddFirstAdministrator(ctx context.Context, institution string, f access.First) (access.FirstAccess, error) {
	in, known := a.institutions.ByCode(institution)
	if !known {
		return access.FirstAccess{}, errUnknown(institution)
	}
	return a.access.AddFirst(ctx, in, f)
}

// rightsSaved is a change of roles or rights: its answer says what does not
// fit together.
func (a *App) rightsSaved(ctx context.Context, work func(context.Context, pgx.Tx, *personal.Keys, change.Record) (coreapi.RightsSaved, error)) (coreapi.RightsSaved, error) {
	keys, err := current(ctx).Keys(ctx)
	if err != nil {
		return coreapi.RightsSaved{}, err
	}
	return changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.RightsSaved, error) {
		return work(ctx, tx, keys, c)
	})
}

// actWithKeys is a change that also tells somebody.
func (a *App) actWithKeys(ctx context.Context, work func(context.Context, pgx.Tx, *personal.Keys, change.Record) error) (coreapi.Done, error) {
	keys, err := current(ctx).Keys(ctx)
	if err != nil {
		return coreapi.Done{}, err
	}
	return act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error { return work(ctx, tx, keys, c) })
}

func (a *App) GiveRoles(ctx context.Context, r coreapi.GiveRolesRequestObject) (coreapi.GiveRolesResponseObject, error) {
	out, err := a.rightsSaved(ctx, func(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record) (coreapi.RightsSaved, error) {
		return a.access.GiveRoles(ctx, tx, keys, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.GiveRoles200JSONResponse(out), nil
}

func (a *App) GetRoleMatrix(ctx context.Context, r coreapi.GetRoleMatrixRequestObject) (coreapi.GetRoleMatrixResponseObject, error) {
	out, err := a.access.Matrix(ctx, current(ctx))
	if err != nil {
		return nil, err
	}
	return coreapi.GetRoleMatrix200JSONResponse(out), nil
}

func (a *App) SaveRoleMatrix(ctx context.Context, r coreapi.SaveRoleMatrixRequestObject) (coreapi.SaveRoleMatrixResponseObject, error) {
	out, err := a.rightsSaved(ctx, func(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record) (coreapi.RightsSaved, error) {
		return a.access.SaveMatrix(ctx, tx, keys, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveRoleMatrix200JSONResponse(out), nil
}

func (a *App) ListMatrixVersions(ctx context.Context, r coreapi.ListMatrixVersionsRequestObject) (coreapi.ListMatrixVersionsResponseObject, error) {
	out, err := access.Versions(ctx, current(ctx), r.Params.Cursor)
	if err != nil {
		return nil, err
	}
	return coreapi.ListMatrixVersions200JSONResponse(out), nil
}

func (a *App) UseMatrixVersion(ctx context.Context, r coreapi.UseMatrixVersionRequestObject) (coreapi.UseMatrixVersionResponseObject, error) {
	out, err := a.rightsSaved(ctx, func(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record) (coreapi.RightsSaved, error) {
		return a.access.UseVersion(ctx, tx, keys, c, r.Number, r.Body.Version)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.UseMatrixVersion200JSONResponse(out), nil
}

func (a *App) SaveRole(ctx context.Context, r coreapi.SaveRoleRequestObject) (coreapi.SaveRoleResponseObject, error) {
	out, err := a.rightsSaved(ctx, func(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record) (coreapi.RightsSaved, error) {
		return a.access.SaveRole(ctx, tx, keys, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveRole200JSONResponse(out), nil
}

func (a *App) ListConflicts(ctx context.Context, r coreapi.ListConflictsRequestObject) (coreapi.ListConflictsResponseObject, error) {
	out, err := access.Conflicts(ctx, current(ctx))
	if err != nil {
		return nil, err
	}
	return coreapi.ListConflicts200JSONResponse(out), nil
}

func (a *App) SaveConflict(ctx context.Context, r coreapi.SaveConflictRequestObject) (coreapi.SaveConflictResponseObject, error) {
	out, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.access.SaveConflict(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveConflict200JSONResponse{SavedJSONResponse: out}, nil
}

func (a *App) GetAccessReview(ctx context.Context, r coreapi.GetAccessReviewRequestObject) (coreapi.GetAccessReviewResponseObject, error) {
	out, err := a.access.Review(ctx, current(ctx))
	if err != nil {
		return nil, err
	}
	return coreapi.GetAccessReview200JSONResponse(out), nil
}

func (a *App) StartAccessReview(ctx context.Context, r coreapi.StartAccessReviewRequestObject) (coreapi.StartAccessReviewResponseObject, error) {
	out, err := a.actWithKeys(ctx, func(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record) error {
		return a.access.StartReview(ctx, tx, keys, c)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.StartAccessReview200JSONResponse(out), nil
}

func (a *App) ListReviewUsers(ctx context.Context, r coreapi.ListReviewUsersRequestObject) (coreapi.ListReviewUsersResponseObject, error) {
	out, err := a.access.ReviewUsers(ctx, current(ctx), r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListReviewUsers200JSONResponse(out), nil
}

func (a *App) AnswerReview(ctx context.Context, r coreapi.AnswerReviewRequestObject) (coreapi.AnswerReviewResponseObject, error) {
	out, err := a.actWithKeys(ctx, func(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record) error {
		return a.access.AnswerReview(ctx, tx, keys, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AnswerReview200JSONResponse(out), nil
}

func (a *App) ListEmergencies(ctx context.Context, r coreapi.ListEmergenciesRequestObject) (coreapi.ListEmergenciesResponseObject, error) {
	out, err := a.access.Emergencies(ctx, current(ctx), r.Params.Cursor)
	if err != nil {
		return nil, err
	}
	return coreapi.ListEmergencies200JSONResponse(out), nil
}

func (a *App) AskEmergency(ctx context.Context, r coreapi.AskEmergencyRequestObject) (coreapi.AskEmergencyResponseObject, error) {
	out, err := a.actWithKeys(ctx, func(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record) error {
		return a.access.AskEmergency(ctx, tx, keys, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AskEmergency200JSONResponse(out), nil
}

func (a *App) AnswerEmergency(ctx context.Context, r coreapi.AnswerEmergencyRequestObject) (coreapi.AnswerEmergencyResponseObject, error) {
	out, err := a.actWithKeys(ctx, func(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record) error {
		return a.access.AnswerEmergency(ctx, tx, keys, c, r.Id, r.Body.Agree)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AnswerEmergency200JSONResponse(out), nil
}

func (a *App) EndEmergency(ctx context.Context, r coreapi.EndEmergencyRequestObject) (coreapi.EndEmergencyResponseObject, error) {
	out, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return a.access.EndEmergency(ctx, tx, c, r.Id)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.EndEmergency200JSONResponse(out), nil
}

func (a *App) ListAuditLines(ctx context.Context, r coreapi.ListAuditLinesRequestObject) (coreapi.ListAuditLinesResponseObject, error) {
	out, err := a.access.Trail(ctx, current(ctx), r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListAuditLines200JSONResponse(out), nil
}

func (a *App) GetAuditLine(ctx context.Context, r coreapi.GetAuditLineRequestObject) (coreapi.GetAuditLineResponseObject, error) {
	out, err := a.access.TrailLine(ctx, current(ctx), r.Id)
	if err != nil {
		return nil, err
	}
	if out.RequestId, out.ApprovedBy, err = approvals.Behind(ctx, current(ctx).Pool, r.Id); err != nil {
		return nil, err
	}
	if err := nameKeys(ctx, current(ctx).Pool, out.Values); err != nil {
		return nil, err
	}
	return coreapi.GetAuditLine200JSONResponse(out), nil
}

func (a *App) ExportAuditLines(ctx context.Context, r coreapi.ExportAuditLinesRequestObject) (coreapi.ExportAuditLinesResponseObject, error) {
	p := r.Params
	out, err := a.access.ExportTrail(ctx, current(ctx), coreapi.ListAuditLinesParams{Search: p.Search, From: p.From, Until: p.Until, Action: p.Action,
		Record: p.Record, RecordId: p.RecordId, Actor: p.Actor, Below: p.Below, Kind: p.Kind})
	if err != nil {
		return nil, err
	}
	return coreapi.ExportAuditLines200TextcsvResponse{Body: bytes.NewReader(out), ContentLength: int64(len(out))}, nil
}
