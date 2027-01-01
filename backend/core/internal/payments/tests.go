package payments

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/program"
)

// Away: the partner program does not answer.
var Away = httpapi.Problem{Status: 503, Code: "partner_program_away", Message: "the program that talks to partners does not answer; try again in a minute"}

func away(err error) error {
	if errors.Is(err, inside.ErrAway) {
		return Away
	}
	return err
}

// samples fill a message that only shows how it would look.
func samples(s coreapi.PartnerService, currency string) map[string]string {
	v := values("700112345678", currency, "100.00", "1000123456789", coreapi.Bank{Code: "SAMPLE"}, s.Service)
	for name, text := range map[coreapi.PartnerOurField]string{coreapi.OursFirstReference: "700112345670", coreapi.OursPartnerReference: "SAMPLE-1", coreapi.OursFee: "2.00", coreapi.OursFromNumber: "0001010000014", coreapi.OursFromName: "Almaz Tesfaye",
		coreapi.OursToName: "Dawit Bekele", coreapi.OursToAlias: "0911000000", coreapi.OursAliasKind: "phone", coreapi.OursNote: "School fee", coreapi.OursBillNumber: "4400012345", coreapi.OursBillReference: "SAMPLE-BILL", coreapi.OursExtra: "0000"} {
		v[string(name)] = text
	}
	return v
}

// Preview shows the message that settings would make.
func (m *Module) Preview(ctx context.Context, i *program.Institution, in coreapi.PartnerPreviewInput) (out coreapi.PartnerPreview, err error) {
	for _, s := range in.Settings.Services {
		if s.Service != in.Service {
			continue
		}
		p, err := inside.Ask[inside.PartnerPreviewed](ctx, m.Partner, i, "POST", "/previews", inside.PartnerPreview{Type: string(in.Settings.Connection.Type), Service: told(s), Values: samples(s, in.Settings.Money.Currency)})
		var no inside.Refusal
		if errors.As(err, &no) && no.Code == "message_wrong" {
			return out, httpapi.Problem{Status: no.Status, Code: no.Code, Message: no.Message}
		}
		return coreapi.PartnerPreview{Head: p.Head, Body: p.Body}, away(err)
	}
	return out, httpapi.Wrong("service", "service_missing", "this service is not in the settings")
}

var testTexts = map[string]string{inside.ResultPaid: "paid", inside.ResultFailed: "refused", inside.ResultUnknown: "no clear answer", inside.ResultNotSent: "could not be sent"}

// Test runs one test at the test address of a partner. No money moves here.
func (m *Module) Test(ctx context.Context, i *program.Institution, user, id uuid.UUID, in coreapi.PartnerTestInput, live bool) (out coreapi.PartnerTest, err error) {
	w, err := partners.Newest(ctx, i.Pool, id)
	if err != nil {
		return out, err
	}
	if in.Settings != nil {
		if err := partners.CheckSettings(ctx, i.Pool, in.Settings, live); err != nil {
			return out, err
		}
		w.Settings = *in.Settings
	}
	if in.Kind == coreapi.TestReceived {
		if w.Settings.Connection.Type != coreapi.ConnectSimulator {
			return out, problem("partner_sends_it", "this test passes when the partner sends a signed payment to our test address")
		}
		// We play the partner, so only our side can be looked at.
		ok := partners.Service(w.Settings, coreapi.ServiceReceive) != nil && slices.Contains(w.Settings.Access.May, coreapi.MaySend)
		return partners.KeepTest(ctx, i.Pool, id, w.Settings, in.Kind, ok, map[bool]string{true: "paid", false: "the partner may not send money in these settings"}[ok], &user)
	}
	if w.Settings.Connection.TestAddress == "" && w.Settings.Connection.Type != coreapi.ConnectSimulator {
		return out, problem("partner_not_ready", "this partner has no test address")
	}
	s := partners.Tested(w.Settings)
	if in.Kind == coreapi.TestReturned {
		s = partners.Service(w.Settings, coreapi.ServiceReverse)
	}
	if in.Kind == coreapi.TestNameCheck {
		s = partners.Service(w.Settings, coreapi.ServiceNameCheck)
	}
	if s == nil {
		return out, problem("partner_service_off", "the service for this test is not switched on")
	}
	amount := w.Settings.Limits.Least
	if in.Amount != nil {
		amount = *in.Amount
	}
	currency, d, err := currencyOf(ctx, i.Pool, w.Settings.Money.Currency, amount)
	if err != nil {
		return out, err
	}
	message, err := uuid.NewV7()
	if err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	reference, err := newReference(ctx, i.Pool, today)
	if err != nil {
		return out, err
	}
	amount = d.StringFixed(int32(currency.Decimals()))
	v := samples(*s, currency.Code())
	for name, text := range map[coreapi.PartnerOurField]string{coreapi.OursReference: reference, coreapi.OursAmount: amount, coreapi.OursToNumber: in.Number, coreapi.OursToBank: value(in.Bank), coreapi.OursBillNumber: in.Number} {
		v[string(name)] = text
	}
	moves := in.Kind != coreapi.TestNameCheck
	ask := func() (inside.PartnerResult, error) {
		return m.talk(ctx, i, w, true, message, *s, moves, reference, amount, v)
	}
	r, err := ask()
	if err != nil {
		return out, away(err)
	}
	what, ok := testTexts[r.Result], false
	if r.Code != "" {
		what += ", code " + cut(r.Code, 60)
	}
	if r.Problem != "" {
		what += ", " + r.Problem
	}
	switch in.Kind {
	case coreapi.TestNameCheck:
		// A biller says how much there is to pay, and not always for whom.
		field := "name"
		if b := w.Settings.Bills; b != nil && b.Arrives == coreapi.BillsLive && partners.Service(w.Settings, coreapi.ServiceBill) != nil {
			field = "amount"
		}
		if ok = r.Result == inside.ResultPaid && r.Found[field] != ""; r.Result == inside.ResultPaid && !ok {
			what += map[string]string{"name": ", but without a name", "amount": ", but without an amount"}[field]
		}
	case coreapi.TestAccepted, coreapi.TestReturned:
		ok = r.Result == inside.ResultPaid
	case coreapi.TestRefused:
		ok = r.Result == inside.ResultFailed
	case coreapi.TestNoAnswer:
		// The same message again must not go out a second time.
		second, err := ask()
		if err != nil {
			return out, away(err)
		}
		ok = r.Result == inside.ResultUnknown && second.Result == inside.ResultUnknown
	}
	return partners.KeepTest(ctx, i.Pool, id, w.Settings, in.Kind, ok, what, &user)
}
