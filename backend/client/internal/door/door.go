// Package door is what the client app asks. It knows the form of each question
// and how often an address may ask. Everything else the core decides, also who
// is signed in: a phone that was blocked is out with its next question.
package door

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"binascore.local/backend/client/internal/guard"
	"binascore.local/backend/client/internal/settings"
	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/program"
)

// Base stands before every address of the app.
const Base = "/app/v1"

const startFor = time.Minute

var (
	errAway = httpapi.Problem{Status: http.StatusServiceUnavailable, Code: "later", Message: "the core does not answer; try again soon"}
	errHost = httpapi.Problem{Status: http.StatusMisdirectedRequest, Code: "unknown_institution", Message: "no institution uses this address"}
)

// Actions are the names in the agreement. What a client may do is decided in
// the core, so they stand in no role matrix.
func Actions() []action.Definition {
	guest := func(name action.Name, text string) action.Definition {
		return action.Definition{Name: name, Kind: action.Guest, Text: text}
	}
	own := func(name action.Name, text string) action.Definition {
		return action.Definition{Name: name, Kind: action.Own, Text: text}
	}
	return []action.Definition{
		guest("door.challenge.make", "Ask for something to sign"), guest("door.try.join", "Ask for access"), guest("door.try.new_phone", "Come with another phone"),
		guest("door.try.forgot", "Choose a new PIN or password"), guest("door.session.open", "Sign in"),
		guest("door.question.look", "See whether another phone wants to come in"), guest("door.question.answer", "Let another phone in or stop it"),
		own("door.try.view", "See where a try stands"), own("door.try.step", "Go one step on"),
		own("door.session.view", "See who is signed in"), own("door.session.close", "Sign out"), own("door.settings.save", "Change the language and the look"),
		own("door.secret.save", "Change the PIN or the password"), own("door.phone.view", "See the own phones"), own("door.phone.stop", "Block an own phone"),
		own("door.account.view", "See the own accounts and loans"), own("door.statement.make", "Save a statement as a file"),
		own("door.request.view", "See what can be asked for, what was asked, and guarantees"), own("door.request.make", "Ask for something, take it back, and answer a guarantee"),
		own("door.complaint.view", "See the own complaints"), own("door.complaint.make", "Complain"), own("door.inbox.view", "Read the own messages"),
		own("door.data.view", "See the own data"), own("door.data.save", "Give a permission or take it back"), own("door.branch.view", "See the branches"), own("door.menu.view", "See the pages of online banking"),
		own("door.pay.view", "See who can be paid, what it costs, and the own payments"), own("door.pay.make", "Pay"),
		own("door.wallet.open", "Open a wallet"), own("door.loan.take", "Take a loan on the phone, and give it back"),
		own("door.alias.view", "See the own aliases"), own("door.alias.save", "Change an own alias"), own("door.receiver.save", "Keep somebody who is paid again"),
		guest("door.web.join", "Ask for online banking"), guest("door.web.open", "Give the user name and the password in online banking"), own("door.web.prove", "Give the code in online banking"),
		own("door.web.code", "Ask for a new code in online banking"), own("door.web.app", "Link an authenticator app, and make recovery codes"),
		own("door.repeat.save", "Set up or stop a payment that repeats itself"), own("door.survey.answer", "Answer questions of the institution"),
		own("door.card.view", "See the own cards"), own("door.card.save", "Arrange the own cards"),
		own("door.budget.view", "See the own budgets"), own("door.budget.save", "Change a budget or for what a payment was"),
	}
}

type Door struct {
	institutions *program.Institutions
	core         *inside.Other
	log          *slog.Logger
	handler      http.Handler

	mu     sync.Mutex
	starts map[string]started
}

type started struct {
	inside.PhoneStart
	until time.Time
}

func New(all *program.Institutions, core *inside.Other, log *slog.Logger) (*Door, error) {
	d := &Door{institutions: all, core: core, log: log, starts: map[string]started{}}
	catalogue, err := action.NewCatalogue(Actions())
	if err != nil {
		return nil, err
	}
	g, err := httpapi.NewGuard(clientapi.Spec, Base, catalogue, signedIn, log)
	if err != nil {
		return nil, err
	}
	notReadable := func(w http.ResponseWriter, r *http.Request, _ error) {
		g.Refuse(w, r, httpapi.Problem{Status: http.StatusBadRequest, Code: "not_readable", Message: "the content does not fit the agreement"})
	}
	router := http.NewServeMux()
	clientapi.HandlerWithOptions(clientapi.NewStrictHandlerWithOptions(d, nil, clientapi.StrictHTTPServerOptions{RequestErrorHandlerFunc: notReadable, ResponseErrorHandlerFunc: g.Refuse}),
		clientapi.StdHTTPServerOptions{BaseURL: Base, BaseRouter: router, ErrorHandlerFunc: notReadable,
			// The last one is the outer one.
			Middlewares: []clientapi.MiddlewareFunc{g.Wrap, d.enter(g)}})
	router.Handle("GET /app/check", d.check(g))
	router.Handle("POST /app/check", d.check(g))
	router.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		g.Refuse(w, r, httpapi.Problem{Status: http.StatusNotFound, Code: "not_found", Message: "this address does not exist"})
	})
	d.handler = g.Log(router)
	return d, nil
}

func (d *Door) ServeHTTP(w http.ResponseWriter, r *http.Request) { d.handler.ServeHTTP(w, r) }

// visit is one question.
type visit struct {
	in     *program.Institution
	token  string
	origin string
	host   string

	browser string // in words
	w       http.ResponseWriter
}

type key struct{}

func from(ctx context.Context) *visit { return ctx.Value(key{}).(*visit) }

// enter finds the institution and counts for the address. Who comes with a
// token is not counted: it cannot be guessed, and one address must not shut out
// the clients who are signed in beside it.
func (d *Door) enter(g *httpapi.Guard) clientapi.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			in, ok := d.institutions.ByHost(r.Host)
			if !ok {
				g.Refuse(w, r, errHost)
				return
			}
			a := guard.Address(r)
			v := &visit{in: in, origin: a.String(), host: r.Host, browser: httpapi.Browser(r.UserAgent()), w: w}
			v.token, _ = strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			// A page of online banking never sees the token of its session. The
			// guard refuses what another site asks with this cookie.
			if c, err := r.Cookie(cookie); v.token == "" && err == nil {
				v.token = c.Value
			}
			r = r.WithContext(context.WithValue(r.Context(), key{}, v))
			// An address for guests looks at no token, so a made up one saves
			// nobody from being counted.
			if v.token != "" && !g.ForGuests(r.Pattern) || r.Pattern == "GET "+Base+"/start" {
				next.ServeHTTP(w, r)
				return
			}
			if err := guard.Enter(r.Context(), in.Pool, a); err != nil {
				g.Refuse(w, r, err)
				return
			}
			seen := &seen{ResponseWriter: w}
			next.ServeHTTP(seen, r)
			// A wrong form is a mistake of the app and no try.
			if s := seen.status; s == http.StatusUnauthorized || s == http.StatusForbidden || s == http.StatusNotFound || s == http.StatusConflict {
				if err := guard.Refused(context.WithoutCancel(r.Context()), in.Pool, a); err != nil {
					d.log.Error("a refusal was not counted", "institution", in.Code, "error", err.Error())
				}
			}
		})
	}
}

type seen struct {
	http.ResponseWriter
	status int
}

func (s *seen) WriteHeader(status int) {
	if s.status == 0 {
		s.status = status
	}
	s.ResponseWriter.WriteHeader(status)
}

func (s *seen) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// signedIn only looks whether there is a token. The core knows whose it is.
func signedIn(ctx context.Context, _ action.Definition) (context.Context, change.Actor, error) {
	if from(ctx).token == "" {
		return ctx, change.Actor{}, httpapi.ErrNobody
	}
	return ctx, change.Actor{Kind: change.Client}, nil
}

// ask passes a question on to the core. Both sides have the same names for the
// same things, so the content is carried over as it is.
func ask[Out any](ctx context.Context, d *Door, path string, in any, more ...func(map[string]any)) (out Out, err error) {
	v := from(ctx)
	content := map[string]any{}
	if in != nil {
		if err := carry(in, &content); err != nil {
			return out, err
		}
	}
	for _, add := range more {
		add(content)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	got, err := inside.Ask[map[string]any](ctx, d.core, v.in, "POST", "/phones"+path, content)
	var no inside.Refusal
	switch {
	case errors.As(err, &no):
		return out, httpapi.Problem{Status: no.Status, Code: no.Code, Message: no.Message}
	case err != nil:
		d.log.Warn("the core does not answer", "institution", v.in.Code, "path", path, "error", err.Error())
		return out, errAway
	}
	return out, carry(got, &out)
}

func carry(in, out any) error {
	text, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.Unmarshal(text, out)
}

func with(name string, value any) func(map[string]any) {
	return func(m map[string]any) { m[name] = value }
}

func (v *visit) proof() func(map[string]any) { return with("token", v.token) }
func (v *visit) came() func(map[string]any)  { return with("origin", v.origin) }

// start is what the core says about the institution, asked once in a minute.
func (d *Door) start(ctx context.Context) (out inside.PhoneStart, err error) {
	in := from(ctx).in
	d.mu.Lock()
	s, there := d.starts[in.Code]
	d.mu.Unlock()
	if there && time.Now().Before(s.until) {
		return s.PhoneStart, nil
	}
	short, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	got, err := inside.Ask[inside.PhoneStart](short, d.core, in, "POST", "/phones/start", struct{}{})
	if err == nil {
		err = settings.Keep(ctx, in.Pool, got)
	} else if got, err = settings.Kept(ctx, in.Pool); err != nil {
		return out, errAway
	}
	if err != nil {
		return out, err
	}
	d.mu.Lock()
	d.starts[in.Code] = started{got, time.Now().Add(startFor)}
	d.mu.Unlock()
	return got, nil
}

func (d *Door) GetStart(ctx context.Context, _ clientapi.GetStartRequestObject) (clientapi.GetStartResponseObject, error) {
	s, err := d.start(ctx)
	if err != nil {
		return nil, err
	}
	var out clientapi.GetStart200JSONResponse
	err = carry(s, &out)
	out.Institution = from(ctx).in.Code
	return out, err
}

func (d *Door) NewChallenge(ctx context.Context, _ clientapi.NewChallengeRequestObject) (clientapi.NewChallengeResponseObject, error) {
	out, err := ask[clientapi.Challenge](ctx, d, "/challenge", nil)
	return clientapi.NewChallenge200JSONResponse(out), err
}

func (d *Door) Join(ctx context.Context, r clientapi.JoinRequestObject) (clientapi.JoinResponseObject, error) {
	out, err := ask[clientapi.Try](ctx, d, "/join", r.Body, from(ctx).came())
	return clientapi.Join200JSONResponse(out), err
}

func (d *Door) ComeWithNewPhone(ctx context.Context, r clientapi.ComeWithNewPhoneRequestObject) (clientapi.ComeWithNewPhoneResponseObject, error) {
	out, err := ask[clientapi.Try](ctx, d, "/new", r.Body, from(ctx).came())
	return clientapi.ComeWithNewPhone200JSONResponse(out), err
}

func (d *Door) Forgot(ctx context.Context, r clientapi.ForgotRequestObject) (clientapi.ForgotResponseObject, error) {
	out, err := ask[clientapi.Try](ctx, d, "/forgot", r.Body, from(ctx).came())
	return clientapi.Forgot200JSONResponse(out), err
}

func (d *Door) try(ctx context.Context, step string, in any) (clientapi.Try, error) {
	return ask[clientapi.Try](ctx, d, "/tries/"+step, in, from(ctx).proof())
}

func (d *Door) GetTry(ctx context.Context, _ clientapi.GetTryRequestObject) (clientapi.GetTryResponseObject, error) {
	out, err := d.try(ctx, "look", nil)
	return clientapi.GetTry200JSONResponse(out), err
}

func (d *Door) GiveCode(ctx context.Context, r clientapi.GiveCodeRequestObject) (clientapi.GiveCodeResponseObject, error) {
	out, err := d.try(ctx, "code", r.Body)
	return clientapi.GiveCode200JSONResponse(out), err
}

func (d *Door) SendCodeAgain(ctx context.Context, _ clientapi.SendCodeAgainRequestObject) (clientapi.SendCodeAgainResponseObject, error) {
	out, err := d.try(ctx, "code-again", nil)
	return clientapi.SendCodeAgain200JSONResponse(out), err
}

func (d *Door) GivePIN(ctx context.Context, r clientapi.GivePINRequestObject) (clientapi.GivePINResponseObject, error) {
	out, err := d.try(ctx, "pin", r.Body)
	return clientapi.GivePIN200JSONResponse(out), err
}

func (d *Door) GivePassword(ctx context.Context, r clientapi.GivePasswordRequestObject) (clientapi.GivePasswordResponseObject, error) {
	out, err := d.try(ctx, "password", r.Body)
	return clientapi.GivePassword200JSONResponse(out), err
}

func (d *Door) GiveProof(ctx context.Context, r clientapi.GiveProofRequestObject) (clientapi.GiveProofResponseObject, error) {
	out, err := d.try(ctx, "proof", r.Body)
	return clientapi.GiveProof200JSONResponse(out), err
}

// me adds what the client chose for the own app.
func (d *Door) me(ctx context.Context, path string, in any, add func(map[string]any)) (me clientapi.Me, err error) {
	if me, err = ask[clientapi.Me](ctx, d, path, in, add); err == nil {
		me.Settings, err = settings.Of(ctx, from(ctx).in.Pool, me.Client)
	}
	return me, err
}

func (d *Door) SignIn(ctx context.Context, r clientapi.SignInRequestObject) (clientapi.SignInResponseObject, error) {
	out, err := d.me(ctx, "/sign-in", r.Body, from(ctx).came())
	return clientapi.SignIn200JSONResponse(out), err
}

func (d *Door) GetMe(ctx context.Context, _ clientapi.GetMeRequestObject) (clientapi.GetMeResponseObject, error) {
	out, err := d.me(ctx, "/session", nil, from(ctx).proof())
	return clientapi.GetMe200JSONResponse(out), err
}

func (d *Door) SignOut(ctx context.Context, _ clientapi.SignOutRequestObject) (clientapi.SignOutResponseObject, error) {
	out, err := ask[clientapi.Done](ctx, d, "/sign-out", nil, from(ctx).proof())
	from(ctx).keep("")
	return clientapi.SignOut200JSONResponse(out), err
}

func (d *Door) SaveSettings(ctx context.Context, r clientapi.SaveSettingsRequestObject) (clientapi.SaveSettingsResponseObject, error) {
	v := from(ctx)
	// The core says who this is, and messages come in the same language.
	me, err := ask[clientapi.Me](ctx, d, "/session", nil, v.proof())
	if err != nil {
		return nil, err
	}
	if r.Body.Language != nil {
		if _, err := ask[clientapi.Done](ctx, d, "/language", nil, v.proof(), with("language", *r.Body.Language)); err != nil {
			return nil, err
		}
	}
	if err := settings.Save(ctx, v.in.Pool, me.Client, *r.Body); err != nil {
		return nil, err
	}
	return clientapi.SaveSettings200JSONResponse{Done: true}, nil
}

func (d *Door) ChangeSecret(ctx context.Context, r clientapi.ChangeSecretRequestObject) (clientapi.ChangeSecretResponseObject, error) {
	out, err := ask[clientapi.Done](ctx, d, "/mine/secret", r.Body, from(ctx).proof())
	return clientapi.ChangeSecret200JSONResponse(out), err
}

func (d *Door) ListPhones(ctx context.Context, _ clientapi.ListPhonesRequestObject) (clientapi.ListPhonesResponseObject, error) {
	out, err := ask[clientapi.Phones](ctx, d, "/mine", nil, from(ctx).proof())
	return clientapi.ListPhones200JSONResponse(out), err
}

func (d *Door) StopPhone(ctx context.Context, r clientapi.StopPhoneRequestObject) (clientapi.StopPhoneResponseObject, error) {
	out, err := ask[clientapi.Done](ctx, d, "/mine/stop", r.Body, from(ctx).proof(), with("registration", uuid.UUID(r.Id)))
	return clientapi.StopPhone200JSONResponse(out), err
}

func (d *Door) GetQuestions(ctx context.Context, r clientapi.GetQuestionsRequestObject) (clientapi.GetQuestionsResponseObject, error) {
	out, err := ask[clientapi.Questions](ctx, d, "/questions", r.Body)
	return clientapi.GetQuestions200JSONResponse(out), err
}

func (d *Door) AnswerQuestion(ctx context.Context, r clientapi.AnswerQuestionRequestObject) (clientapi.AnswerQuestionResponseObject, error) {
	out, err := ask[clientapi.Done](ctx, d, "/questions/answer", r.Body, with("question", uuid.UUID(r.Id)))
	return clientapi.AnswerQuestion200JSONResponse(out), err
}
