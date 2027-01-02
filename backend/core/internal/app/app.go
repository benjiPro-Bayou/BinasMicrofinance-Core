// Package app puts the modules of the core program together.
package app

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/aliases"
	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/authority"
	"binascore.local/backend/core/internal/bulk"
	"binascore.local/backend/core/internal/cash"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/collateral"
	"binascore.local/backend/core/internal/collections"
	"binascore.local/backend/core/internal/committee"
	"binascore.local/backend/core/internal/complaints"
	"binascore.local/backend/core/internal/counter"
	"binascore.local/backend/core/internal/deaths"
	"binascore.local/backend/core/internal/devices"
	"binascore.local/backend/core/internal/field"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/forms"
	"binascore.local/backend/core/internal/groups"
	"binascore.local/backend/core/internal/imports"
	"binascore.local/backend/core/internal/jobs"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/limits"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/matching"
	"binascore.local/backend/core/internal/menus"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/miniapps"
	"binascore.local/backend/core/internal/monitoring"
	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/core/internal/paying"
	"binascore.local/backend/core/internal/payments"
	"binascore.local/backend/core/internal/phoneloans"
	"binascore.local/backend/core/internal/possible"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/core/internal/provisions"
	"binascore.local/backend/core/internal/recovery"
	"binascore.local/backend/core/internal/remittances"
	"binascore.local/backend/core/internal/reports"
	"binascore.local/backend/core/internal/requests"
	"binascore.local/backend/core/internal/secrets"
	"binascore.local/backend/core/internal/setup"
	"binascore.local/backend/core/internal/shares"
	"binascore.local/backend/core/internal/surveys"
	"binascore.local/backend/core/internal/wallets"
	"binascore.local/backend/core/internal/watch"
	"binascore.local/backend/core/migrations"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/live"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
)

var Program = program.Program{Name: "core", Sets: migrations.Sets(), BusinessDate: organisation.HoldBusinessDate}

type App struct {
	cfg          config.Config
	log          *slog.Logger
	institutions *program.Institutions
	message      *inside.Other // the message program
	messages     *messages.Module
	access       *access.Module
	approvals    *approvals.Module
	jobs         jobs.Engine
	reports      reports.Module
	imports      imports.Module
	files        files.Module
	filesAt      sync.Map // by the code of the institution
	clients      clients.Module
	groups       groups.Module
	accounts     accounts.Module
	shares       shares.Module
	limits       limits.Module
	loans        loans.Module
	phoneLoans   phoneloans.Module
	bulk         bulk.Module
	counter      counter.Module
	aliases      aliases.Module
	payments     payments.Module
	committee    *committee.Module
	complaints   complaints.Module
	recovery     recovery.Module
	collections  collections.Module
	field        field.Module
	deaths       deaths.Module
	devices      devices.Module
	requests     requests.Module
	paying       paying.Module
	monitoring   monitoring.Module
	authority    authority.Module
	catalogue    *action.Catalogue
	hubs         map[string]*live.Hub
	handler      http.Handler
	inside       http.Handler
	stopping     atomic.Bool
}

// Catalogue holds every action of the core program.
func Catalogue() (*action.Catalogue, error) {
	return action.NewCatalogue(organisation.Actions(), ledger.Actions(), provisions.Actions(), numbers.Actions(), products.Actions(), files.Actions(), clients.Actions(), groups.Actions(), collateral.Actions(), accounts.Actions(), shares.Actions(), limits.Actions(), surveys.Actions(), cash.Actions(), counter.Actions(), remittances.Actions(), watch.Actions(), reports.Actions(), imports.Actions(), secrets.Actions(), setup.Actions(), jobs.Actions(), messages.Actions(), access.Actions(), approvals.Actions(), audit.Actions(), loans.Actions(), matching.Actions(), committee.Actions(), complaints.Actions(), recovery.Actions(), collections.Actions(), deaths.Actions(), monitoring.Actions(), authority.Actions(), possible.Actions(), partners.Actions(), payments.Actions(), devices.Actions(), forms.Actions(), menus.Actions(), aliases.Actions(), requests.Actions(), paying.Actions(), miniapps.Actions(), wallets.Actions(), phoneloans.Actions(), bulk.Actions(), field.Actions())
}

func auditKey(institution string) string { return Program.Name + "-" + institution + "-audit" }

func open(ctx context.Context, cfg config.Config, log *slog.Logger, statement time.Duration) (*App, error) {
	all, err := Program.Open(ctx, cfg, log, statement)
	if err != nil {
		return nil, err
	}
	a := &App{cfg: cfg, log: log, institutions: all, hubs: map[string]*live.Hub{}, message: inside.NewOther(cfg.Message, inside.CoreMessage())}
	a.messages, err = messages.New(cfg, a.message, eventTypes(), access.Messages(), approvals.Messages(), watch.Messages(), committee.Messages(), complaints.Messages(), recovery.Messages(), remittances.Messages(), accountMessages(), loanMessages(), limits.Messages(), reports.Messages(), monitoring.Messages(), authority.Messages(), payments.Messages(), devices.Messages(), requests.Messages(), paying.Messages(), bulk.Kinds())
	if err != nil {
		return nil, err
	}
	catalogue, err := Catalogue()
	if err != nil {
		return nil, err
	}
	a.catalogue, a.access = catalogue, access.New(a.messages, catalogue)
	a.approvals = approvals.New(a.access, catalogue)
	a.committee = committee.New(a.access)
	a.approvals.Answered = a.limits.Answered
	a.approvals.Hidden = func(ctx context.Context, q database.Querier, record string, id uuid.UUID) (uuid.UUID, error) {
		if record != complaints.Record {
			return uuid.Nil, nil
		}
		return complaints.Hidden(ctx, q, id)
	}
	a.complaints = complaints.Module{Accounts: &a.accounts, Tell: a.tellClient, Staff: a.access.TellUsers, Those: a.access.TellAt}
	a.complaints.Join(&a.clients)
	a.recovery = recovery.Module{Loans: &a.loans, Messages: a.messages, Tell: a.tellClient}
	recovery.Join(&a.clients)
	a.collections = collections.Module{Counter: &a.counter, Groups: &a.groups, Went: field.Went}
	a.field = field.Module{Access: a.access, Accounts: &a.accounts}
	field.Join(&a.clients)
	collections.Join(&a.clients)
	a.deaths = deaths.Module{Clients: &a.clients, Accounts: &a.accounts, Loans: &a.loans}
	deaths.Join(&a.clients)
	a.monitoring = monitoring.Module{Staff: a.access.TellUsers, Made: approvals.Made}
	a.authority = authority.Module{Reports: &a.reports, Staff: a.access.TellUsers, Made: approvals.Made, Clock: access.Clock}
	a.approvals.Officer = func(ctx context.Context, q database.Querier, record string, id uuid.UUID) (uuid.UUID, error) {
		if record != loans.Record {
			return uuid.Nil, nil
		}
		return loans.OfficerOf(ctx, q, id)
	}
	a.jobs = jobs.Engine{Jobs: regularJobs(&a.accounts, &a.shares, &a.loans, &a.phoneLoans), Log: log, AnyDay: cfg.Environment != "live", ByHand: cfg.NightsByHand}
	a.imports = imports.Module{Kinds: a.importKinds(), Names: access.Names, Waiting: approvals.Waiting, Exported: a.access.Exported,
		Reach: func(ctx context.Context, i *program.Institution, name action.Name) (reach.Reach, error) {
			return a.access.ReachWith(ctx, i, name, nil)
		}}
	a.files = files.Module{Storage: a.filePlaces}
	a.reports = reports.Module{Access: a.access, Other: inside.NewOther(cfg.Report, inside.CoreReport()), Files: a.files}
	a.groups.Join(&a.clients)
	a.accounts.Join(&a.clients)
	a.accounts.Needs = loans.Needing
	a.shares.Accounts = &a.accounts
	a.shares.Join(&a.clients)
	a.joinLimits()
	a.monitoring.Join(&a.clients, &a.accounts) // after the limits, which refuse for good
	a.loans = loans.Module{Accounts: &a.accounts, Limits: &a.limits}
	a.counter.Join(&a.accounts, &a.loans)
	a.aliases.Messages = a.messages
	a.aliases.Join(&a.clients, &a.accounts)
	a.payments = payments.Module{Accounts: &a.accounts, Counter: &a.counter, Partner: inside.NewOther(cfg.Partner, inside.CorePartner()), Place: secrets.Places, TellClient: a.tellClient, TellPhone: a.tellPhone, TellStaff: a.access.TellAt}
	a.payments.Join()
	a.devices = devices.Module{Access: a.access, Messages: a.messages, Files: a.files, Tell: a.tellClient, Those: a.access.TellAt}
	a.devices.Join(&a.clients, &a.accounts)
	a.requests = requests.Module{Tell: a.tellClient, Those: a.access.TellAt}
	a.requests.Join(&a.clients)
	a.bulk = bulk.Module{Messages: a.messages, Message: a.message}
	a.phoneLoans = phoneloans.Module{Loans: &a.loans}
	phoneloans.Join(&a.clients)
	a.paying = paying.Module{Accounts: &a.accounts, Loans: &a.loans, Payments: &a.payments, Later: &a.phoneLoans}
	a.payments.CameBack = a.paying.CameBack
	a.paying.Join(&a.clients)
	miniapps.Join(&a.clients)
	collateral.Join(&a.clients)
	possible.Join(&a.clients)
	surveys.Join(&a.clients)
	loans.Join(&a.clients, &a.groups)
	return a, nil
}

func New(ctx context.Context, cfg config.Config, log *slog.Logger) (*App, error) {
	a, err := open(ctx, cfg, log, 15*time.Second)
	if err != nil {
		return nil, err
	}
	guard, err := httpapi.NewGuard(coreapi.Spec, "/v1", a.catalogue, a.authorise, log)
	if err != nil {
		return nil, err
	}
	partner := a.partnerDoor(inside.CorePartner())
	doors := http.NewServeMux()
	doors.Handle("/inside/", a.door(inside.CoreMessage()))
	doors.Handle("/inside/{institution}/asking/", partner)
	doors.Handle("/inside/{institution}/phones/", a.clientDoor(inside.CoreClient()))
	a.inside = doors
	notReadable := func(w http.ResponseWriter, r *http.Request, err error) {
		var header *coreapi.RequiredHeaderError
		if errors.As(err, &header) {
			err = change.ErrNumberMissing
		} else {
			err = httpapi.Problem{Status: http.StatusBadRequest, Code: "not_readable", Message: err.Error()}
		}
		guard.Refuse(w, r, err)
	}
	server := coreapi.NewStrictHandlerWithOptions(a, nil, coreapi.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  notReadable,
		ResponseErrorHandlerFunc: waitsOr(guard.Refuse),
	})
	router := http.NewServeMux()
	coreapi.HandlerWithOptions(server, coreapi.StdHTTPServerOptions{
		BaseURL: "/v1", BaseRouter: router, ErrorHandlerFunc: notReadable,
		// The last one is the outer one: the institution comes before the check.
		Middlewares: []coreapi.MiddlewareFunc{guard.Wrap, a.forInstitution(guard)},
	})
	for _, i := range a.institutions.List {
		a.hubs[i.Code] = live.NewHub(log.With("institution", i.Code))
	}
	router.Handle("GET /v1/live", a.forInstitution(guard)(a.live(guard)))
	router.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		guard.Refuse(w, r, httpapi.Problem{Status: http.StatusNotFound, Code: "not_found", Message: "this address does not exist"})
	})
	// The entry of the field app leads to the same addresses. What it may do
	// there is less, and only with a phone that the office let in.
	doorway := http.NewServeMux()
	doorway.Handle("/", router)
	doorway.Handle("/field/", http.StripPrefix("/field", fromField(router)))
	a.handler = guard.Log(doorway)
	return a, nil
}

func (a *App) Handler() http.Handler { return a.handler }

// Inside answers the other programs of Binas Core.
func (a *App) Inside() http.Handler { return a.inside }

// Stop makes the server say "not ready", so that the entry sends new requests
// to the other server while this one finishes its work.
// Open pages connect to that one again.
func (a *App) Stop() {
	a.stopping.Store(true)
	for _, h := range a.hubs {
		h.End()
	}
}

func (a *App) Close() {
	a.access.Close()
	a.institutions.Close()
}

type institutionKey struct{}

// forInstitution finds the institution by the address of the request. From
// here on, only the database of that institution can be reached.
func (a *App) forInstitution(guard *httpapi.Guard) coreapi.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.Pattern, "/health/") {
				next.ServeHTTP(w, r)
				return
			}
			in, ok := a.institutions.ByHost(r.Host)
			if !ok {
				guard.Refuse(w, r, httpapi.Problem{Status: http.StatusMisdirectedRequest, Code: "unknown_institution",
					Message: "no institution uses this address"})
				return
			}
			visitor(next).ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), institutionKey{}, in)))
		})
	}
}

func current(ctx context.Context) *program.Institution {
	return ctx.Value(institutionKey{}).(*program.Institution)
}

// Watch keeps the session with the Vault, takes over new data keys and hears
// what is new for the open pages.
func (a *App) Watch(ctx context.Context) {
	for _, i := range a.institutions.List {
		if h := a.hubs[i.Code]; h != nil {
			go h.Listen(ctx, i.Pool)
		}
	}
	a.institutions.Watch(ctx)
}

func (a *App) GetLive(context.Context, coreapi.GetLiveRequestObject) (coreapi.GetLiveResponseObject, error) {
	return coreapi.GetLive200JSONResponse{Release: a.cfg.Release}, nil
}

// GetReady says no only when no institution can be served. One institution
// whose database is down must not stop the others.
func (a *App) GetReady(ctx context.Context, _ coreapi.GetReadyRequestObject) (coreapi.GetReadyResponseObject, error) {
	type down = struct {
		Institution string `json:"institution"`
		Reason      string `json:"reason"`
	}
	list := []down{}
	for _, code := range a.institutions.NotReady(ctx) {
		list = append(list, down{code, "database not ready"})
	}
	answer := coreapi.Ready{Ready: !a.stopping.Load() && len(list) < len(a.institutions.List), Release: a.cfg.Release, Institutions: &list}
	if !answer.Ready {
		return coreapi.GetReady503JSONResponse(answer), nil
	}
	return coreapi.GetReady200JSONResponse(answer), nil
}

func (a *App) GetSystem(ctx context.Context, _ coreapi.GetSystemRequestObject) (coreapi.GetSystemResponseObject, error) {
	in := current(ctx)
	date, err := organisation.BusinessDate(ctx, in.Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetSystem200JSONResponse{Institution: in.Code, BusinessDate: date,
		Environment: coreapi.SystemEnvironment(a.cfg.Environment), ServerTime: time.Now().UTC()}, nil
}
