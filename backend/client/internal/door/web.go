package door

import (
	"context"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"binascore.local/backend/client/internal/paper"
	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/platform/httpapi"
)

// Online banking: the same accounts in a browser, with the password and a code
// in place of the key of a phone.

// cookie holds the session of online banking. Only this program reads it, it
// goes only over an encrypted connection, and never along with what another
// site asks. It is gone when the browser closes.
const cookie = "__Host-binas_client"

func (v *visit) keep(token string) {
	c := &http.Cookie{Name: cookie, Value: token, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode}
	if token == "" {
		c.MaxAge = -1
	}
	http.SetCookie(v.w, c)
}

func (v *visit) browses() func(map[string]any) { return with("browser", v.browser) }

func (d *Door) JoinOnWeb(ctx context.Context, r clientapi.JoinOnWebRequestObject) (clientapi.JoinOnWebResponseObject, error) {
	out, err := ask[clientapi.Try](ctx, d, "/web/join", r.Body, from(ctx).came(), from(ctx).browses())
	return clientapi.JoinOnWeb200JSONResponse(out), err
}

func (d *Door) SignInOnWeb(ctx context.Context, r clientapi.SignInOnWebRequestObject) (clientapi.SignInOnWebResponseObject, error) {
	out, err := ask[clientapi.Try](ctx, d, "/web/sign-in", r.Body, from(ctx).came(), from(ctx).browses())
	return clientapi.SignInOnWeb200JSONResponse(out), err
}

func (d *Door) ForgotOnWeb(ctx context.Context, r clientapi.ForgotOnWebRequestObject) (clientapi.ForgotOnWebResponseObject, error) {
	out, err := ask[clientapi.Try](ctx, d, "/web/forgot", r.Body, from(ctx).came())
	return clientapi.ForgotOnWeb200JSONResponse(out), err
}

// ProveOnWeb opens the session. The page hears everything but the token.
func (d *Door) ProveOnWeb(ctx context.Context, r clientapi.ProveOnWebRequestObject) (clientapi.ProveOnWebResponseObject, error) {
	out, err := d.me(ctx, "/web/in", r.Body, from(ctx).proof())
	if err == nil && out.Token != nil {
		from(ctx).keep(*out.Token)
		out.Token = nil
	}
	return clientapi.ProveOnWeb200JSONResponse(out), err
}

func (d *Door) AskCode(ctx context.Context, _ clientapi.AskCodeRequestObject) (clientapi.AskCodeResponseObject, error) {
	out, err := ask[clientapi.WebCode](ctx, d, "/web/code", nil, from(ctx).proof())
	return clientapi.AskCode200JSONResponse(out), err
}

func (d *Door) GetCodeApp(ctx context.Context, _ clientapi.GetCodeAppRequestObject) (clientapi.GetCodeAppResponseObject, error) {
	out, err := ask[clientapi.CodeApp](ctx, d, "/web/app", nil, from(ctx).proof())
	return clientapi.GetCodeApp200JSONResponse(out), err
}

func (d *Door) StartCodeApp(ctx context.Context, _ clientapi.StartCodeAppRequestObject) (clientapi.StartCodeAppResponseObject, error) {
	out, err := ask[clientapi.CodeApp](ctx, d, "/web/app/start", nil, from(ctx).proof())
	return clientapi.StartCodeApp200JSONResponse(out), err
}

func (d *Door) LinkCodeApp(ctx context.Context, r clientapi.LinkCodeAppRequestObject) (clientapi.LinkCodeAppResponseObject, error) {
	out, err := ask[clientapi.RecoveryCodes](ctx, d, "/web/app/link", r.Body, from(ctx).proof())
	return clientapi.LinkCodeApp200JSONResponse(out), err
}

func (d *Door) UnlinkCodeApp(ctx context.Context, r clientapi.UnlinkCodeAppRequestObject) (clientapi.UnlinkCodeAppResponseObject, error) {
	out, err := ask[clientapi.Done](ctx, d, "/web/app/unlink", nil, from(ctx).proof(), with("code", r.Body.Pin))
	return clientapi.UnlinkCodeApp200JSONResponse(out), err
}

func (d *Door) MakeRecoveryCodes(ctx context.Context, r clientapi.MakeRecoveryCodesRequestObject) (clientapi.MakeRecoveryCodesResponseObject, error) {
	out, err := ask[clientapi.RecoveryCodes](ctx, d, "/web/recovery", nil, from(ctx).proof(), with("code", r.Body.Pin))
	return clientapi.MakeRecoveryCodes200JSONResponse(out), err
}

func (d *Door) GetMenu(ctx context.Context, r clientapi.GetMenuRequestObject) (clientapi.GetMenuResponseObject, error) {
	out, err := ask[clientapi.Menu](ctx, d, "/menu", nil, from(ctx).proof(), with("menu", "online-banking"), with("language", r.Params.Language))
	return clientapi.GetMenu200JSONResponse(out), err
}

func (d *Door) ListRepeats(ctx context.Context, _ clientapi.ListRepeatsRequestObject) (clientapi.ListRepeatsResponseObject, error) {
	out, err := page[clientapi.Repeats](ctx, d, "/repeats", nil)
	return clientapi.ListRepeats200JSONResponse(out), err
}

func (d *Door) MakeRepeat(ctx context.Context, r clientapi.MakeRepeatRequestObject) (clientapi.MakeRepeatResponseObject, error) {
	out, err := page[clientapi.Done](ctx, d, "/repeats/new", r.Body)
	return clientapi.MakeRepeat200JSONResponse(out), err
}

func (d *Door) StopRepeat(ctx context.Context, r clientapi.StopRepeatRequestObject) (clientapi.StopRepeatResponseObject, error) {
	out, err := page[clientapi.Done](ctx, d, "/repeats/stop", about{r.Id})
	return clientapi.StopRepeat200JSONResponse(out), err
}

func (d *Door) ListSurveys(ctx context.Context, _ clientapi.ListSurveysRequestObject) (clientapi.ListSurveysResponseObject, error) {
	out, err := page[clientapi.Surveys](ctx, d, "/surveys", nil)
	return clientapi.ListSurveys200JSONResponse(out), err
}

func (d *Door) AnswerSurvey(ctx context.Context, r clientapi.AnswerSurveyRequestObject) (clientapi.AnswerSurveyResponseObject, error) {
	out, err := page[clientapi.Done](ctx, d, "/surveys/answer", map[string]any{"survey": uuid.UUID(r.Id), "input": r.Body})
	return clientapi.AnswerSurvey200JSONResponse(out), err
}

func (d *Door) ListStatements(ctx context.Context, _ clientapi.ListStatementsRequestObject) (clientapi.ListStatementsResponseObject, error) {
	out, err := page[clientapi.Statements](ctx, d, "/statements", nil)
	return clientapi.ListStatements200JSONResponse(out), err
}

func (d *Door) SetMonthlyStatement(ctx context.Context, r clientapi.SetMonthlyStatementRequestObject) (clientapi.SetMonthlyStatementResponseObject, error) {
	out, err := page[clientapi.Done](ctx, d, "/statements/monthly", r.Body)
	return clientapi.SetMonthlyStatement200JSONResponse(out), err
}

func (d *Door) GetYear(ctx context.Context, r clientapi.GetYearRequestObject) (clientapi.GetYearResponseObject, error) {
	out, err := page[clientapi.Year](ctx, d, "/year", map[string]int{"year": r.Params.Year})
	return clientapi.GetYear200JSONResponse(out), err
}

func (d *Door) MakeYearFile(ctx context.Context, r clientapi.MakeYearFileRequestObject) (clientapi.MakeYearFileResponseObject, error) {
	h, err := d.head(ctx, r.Body.Password, r.Body.Language)
	if err != nil {
		return nil, err
	}
	y, err := page[clientapi.Year](ctx, d, "/year", map[string]int{"year": r.Body.Year})
	if err != nil {
		return nil, err
	}
	out, err := paper.MakeYear(ctx, from(ctx).in.Pool, h, strconv.Itoa(y.Year), y)
	return clientapi.MakeYearFile200JSONResponse(out), err
}

// head is what stands above a file with a password. The core never hears it.
func (d *Door) head(ctx context.Context, password string, language *string) (h paper.Head, err error) {
	for _, letter := range password {
		if letter < ' ' || letter > '~' {
			return h, httpapi.Wrong("password", "password_letters", "use only letters of the Latin alphabet, digits and signs, so that every reader takes the password")
		}
	}
	about, err := d.start(ctx)
	if err != nil {
		return h, err
	}
	h = paper.Head{Institution: about.Name, Color: about.Color, Check: "https://" + from(ctx).host + "/app/check", Language: "en", Password: password}
	if language != nil {
		h.Language = *language
	}
	return h, nil
}
