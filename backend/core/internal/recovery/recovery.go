// Package recovery looks after loans that are paid late: what is done next by
// the late days, what was done, and what the client promised.
package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// Record is how the audit trail calls what is done with a late loan. The key
// is the one of the loan.
const Record = "recovery.loan"

const ruleRecord = "recovery.rule"

const (
	reminder = "recovery.reminder"
	tomorrow = "recovery.tomorrow"
)

func Actions() []action.Definition {
	see := []action.Name{"loans.account.view", "clients.client.view", "organisation.office.view"}
	with := append(see, "recovery.loan.view")
	return []action.Definition{
		{Name: "recovery.loan.view", Kind: action.View, Text: "See late loans and what was done", Needs: see},
		{Name: "recovery.contact.make", Kind: action.Change, Check: action.Afterwards, Text: "Write down calls, visits and promises to pay", Needs: with},
		{Name: "recovery.letter.make", Kind: action.Change, Text: "Send letters about late loans", Needs: with},
		{Name: "recovery.decision.make", Kind: action.Change, Text: "Decide what happens with a late loan", Needs: with},
		{Name: "recovery.court.save", Kind: action.Change, Text: "Write down cases in court about late loans", Needs: with},
		{Name: "recovery.security.take", Kind: action.Change, Text: "Take a security because a loan is not paid, or give it back", Needs: with},
		{Name: "recovery.security.sell", Kind: action.Money, Text: "Sell a security that was taken", Needs: append(with, "accounts.account.view")},
		{Name: "recovery.rule.view", Kind: action.View, Text: "See the steps for late loans"},
		{Name: "recovery.rule.save", Kind: action.Change, Text: "Set the steps for late loans"},
	}
}

func Messages() []messages.Kind {
	loan := messages.Field{Name: "loan", Text: "Last digits of the loan", Sample: "0218"}
	amount := messages.Field{Name: "amount", Text: "What is past its day", Sample: "ETB 2,875.50"}
	days := messages.Field{Name: "days", Text: "Days late", Sample: "15"}
	until := messages.Field{Name: "until", Text: "Pay until", Sample: "2027-01-08"}
	kind := func(kind, name, title, body string, fields ...messages.Field) messages.Kind {
		return messages.Kind{Kind: kind, Name: name, Group: "Late loans", Class: inside.ReminderClass, Fields: fields, First: []string{inside.SMS}, Title: title, Body: body}
	}
	return []messages.Kind{
		kind(reminder, "Loan payment is late", "Your loan payment is late", "[amount] of your loan ending in [loan] was not paid in time. Please pay today, or speak with your branch.", loan, amount),
		kind(tomorrow, "Promise to pay is tomorrow", "Your payment is tomorrow", "You promised to pay [amount] for your loan ending in [loan] on [date]. Thank you.", loan, messages.Field{Name: "amount", Text: "What was promised", Sample: "ETB 3,700.00"}, messages.Field{Name: "date", Text: "The day", Sample: "2026-12-28"}),
		kind(letterKind(coreapi.LetterFirst), "Letter: first reminder", "First reminder", "Your loan ending in [loan] is [days] days late. Please pay [amount] until [until]. If you cannot pay, come to your branch, and we look for a way together.", loan, amount, days, until),
		kind(letterKind(coreapi.LetterSecond), "Letter: second reminder", "Second reminder", "Your loan ending in [loan] is [days] days late, and we have not heard from you. Please pay [amount] until [until], or come to your branch.", loan, amount, days, until),
		kind(letterKind(coreapi.LetterGuarantor), "Letter: to the guarantor", "A loan that you stand for is late", "You stand for the loan ending in [loan]. It is [days] days late, and [amount] must be paid. Please speak with the client, or come to our branch until [until].", loan, amount, days, until),
		kind(letterKind(coreapi.LetterLast), "Letter: the last before security is taken", "Last letter", "Your loan ending in [loan] is [days] days late. If [amount] is not paid until [until], we take the security or go to court. Please come to your branch before that day.", loan, amount, days, until),
	}
}

func letterKind(k coreapi.LateLetterKind) string { return "recovery.letter_" + string(k) }

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var (
	errNotLate   = problem("not_late", "this loan is not late")
	errComplaint = problem("complaint_open", "the client has an open complaint about a loan; answer it before a letter goes out")
)

type Module struct {
	Loans    *loans.Module
	Messages *messages.Module
	// Tell sends a message to a client who has a phone.
	Tell func(ctx context.Context, tx pgx.Tx, k *personal.Keys, client uuid.UUID, kind string, values func(string) map[string]string) (bool, error)
}

// Join lets everything go along when two records of a client are joined.
func Join(c *clients.Module) {
	c.Joined = append(c.Joined, func(ctx context.Context, tx pgx.Tx, _ change.Record, from, to uuid.UUID) error {
		for _, sql := range []string{`UPDATE recovery.late SET client_id = $2 WHERE client_id = $1`, `UPDATE recovery.promise SET client_id = $2 WHERE client_id = $1`,
			`UPDATE recovery.event SET to_id = $2 WHERE to_id = $1`, `UPDATE recovery.tell SET client_id = $2 WHERE client_id = $1`,
			`UPDATE recovery.security SET client_id = $2 WHERE client_id = $1`} {
			if _, err := tx.Exec(ctx, sql, from, to); err != nil {
				return err
			}
		}
		return nil
	})
}

// usual counts until somebody sets the rule.
func usual() coreapi.LateLoanRule {
	return coreapi.LateLoanRule{Broken: 2, From: "08:00", Until: "20:00", Steps: []coreapi.LateStepRule{
		{Days: 1, What: coreapi.StepMessage, Who: coreapi.ByTheSystem},
		{Days: 3, What: coreapi.StepCall, Who: coreapi.ByTheOfficer, Within: 2},
		{Days: 15, What: coreapi.StepVisit, Who: coreapi.ByTheOfficer, Within: 5},
		{Days: 30, What: coreapi.StepLetter, Who: coreapi.ByTheManager, Within: 5},
		{Days: 60, What: coreapi.StepNotice, Who: coreapi.ByTheManager, Within: 10},
		{Days: 90, What: coreapi.StepDecision, Who: coreapi.ByTheCommittee, Within: 30},
	}}
}

func Rule(ctx context.Context, q database.Querier) (coreapi.LateLoanRule, error) {
	var steps []byte
	r := coreapi.LateLoanRule{}
	err := q.QueryRow(ctx, `SELECT steps, broken, to_char(from_time, 'HH24:MI'), to_char(until, 'HH24:MI'), version FROM recovery.rule`).Scan(&steps, &r.Broken, &r.From, &r.Until, &r.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return usual(), nil
	}
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(steps, &r.Steps)
}

var stepNames = map[coreapi.RecoveryStepWhat]string{coreapi.StepMessage: "Message", coreapi.StepCall: "Call", coreapi.StepVisit: "Visit and written promise", coreapi.StepLetter: "Letter", coreapi.StepNotice: "New terms or last letter", coreapi.StepDecision: "Decision"}

func SaveRule(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.LateLoanRule) (int, error) {
	if in.Until <= in.From {
		return 0, httpapi.Wrong("until", "time_wrong", "this must be later than the start")
	}
	last := 0
	for n, s := range in.Steps {
		field := func(name string) string { return fmt.Sprintf("steps.%d.%s", n, name) }
		if s.Days <= last {
			return 0, httpapi.Wrong(field("days"), "steps_order", "each step comes later than the one before")
		}
		if (s.What == coreapi.StepMessage) != (s.Who == coreapi.ByTheSystem) {
			return 0, httpapi.Wrong(field("who"), "step_who", "the system sends messages, and people do everything else")
		}
		last = s.Days
	}
	steps, err := json.Marshal(in.Steps)
	if err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: ruleRecord}, in.Version, map[string]error{"rule_pkey": record.Changed}, func() (*map[string]any, error) {
		r, err := Rule(ctx, tx)
		if err != nil || r.Version == 0 {
			return nil, err
		}
		out := map[string]any{"name": "Steps for late loans", "broken promises": r.Broken, "calls and visits": r.From + " to " + r.Until}
		for _, s := range r.Steps {
			out[fmt.Sprintf("day %d", s.Days)] = fmt.Sprintf("%s, %s, within %d days", stepNames[s.What], s.Who, s.Within)
		}
		return &out, nil
	}, func() error {
		return record.Write(ctx, tx, in.Version, `INSERT INTO recovery.rule (steps, broken, from_time, until, change_id, version) VALUES ($1, $2, $3::text::time, $4::text::time, $5, $6 + 1)`,
			`UPDATE recovery.rule SET steps = $1, broken = $2, from_time = $3::text::time, until = $4::text::time, change_id = $5, version = version + 1 WHERE version = $6`, steps, in.Broken, in.From, in.Until, c.ID)
	})
}
