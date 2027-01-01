package payments

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/google/uuid"

	"binascore.local/backend/core/internal/forms"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// payer is a customer of a biller, as the biller knows it.
type payer struct {
	number string
	sent   []coreapi.FormSent // what the form of the biller asks besides
}

// key tells two customers apart: the same number can be another one when
// something else was filled in differently, such as the year of a student.
func (p payer) key() string {
	text := p.number
	for _, x := range p.sent {
		text += "\x00" + x.Theirs + "\x00" + x.Value
	}
	return text
}

// customerOf reads the number of a customer, out of the form when the biller
// has one. It also gives the amount that stands in the form.
func customerOf(ctx context.Context, q database.Querier, w partners.Way, number string, form *uuid.UUID, filled *coreapi.FormValues) (p payer, amount string, err error) {
	if b := w.Settings.Bills; b != nil && b.Arrives == coreapi.BillsOrder {
		if p.number = number; form != nil || filled != nil || !orderNumber.MatchString(number) {
			err = errOrder
		}
		return p, "", err
	}
	list, err := forms.Of(ctx, q, w.Partner.Id)
	if err != nil {
		return p, "", err
	}
	if form == nil && len(list) == 0 {
		p.number, err = customer(w, number, "number")
		return p, "", err
	}
	n := slices.IndexFunc(list, func(f coreapi.MenuForm) bool { return form != nil && f.Id == *form })
	if n < 0 {
		return p, "", httpapi.Wrong("form_id", "form_changed", w.Partner.Name+" has another form now; open it again")
	}
	_, main, _, err := organisation.Languages(ctx, q)
	if err != nil {
		return p, "", err
	}
	f, err := forms.Fill(ctx, q, list[n], main, main, value(filled))
	if err != nil {
		return p, "", err
	}
	at := "number"
	for _, x := range list[n].Fields {
		if x.Use == coreapi.EntersNumber {
			at = "values." + x.Key
		}
	}
	p.sent = f.Sent
	p.number, err = customer(w, f.Number, at)
	return p, f.Amount, err
}

// with adds what was filled in to what the partner gets.
func with(s coreapi.PartnerService, sent []coreapi.FormSent) coreapi.PartnerService {
	s.Fields = slices.Clone(s.Fields)
	for _, x := range sent {
		s.Fields = append(s.Fields, coreapi.PartnerField{Theirs: x.Theirs, Fixed: &x.Value})
	}
	return s
}

const filledPlace = "payments.payment.filled_in"

func sealFilled(keys *personal.Keys, id uuid.UUID, sent []coreapi.FormSent) ([]byte, error) {
	if len(sent) == 0 {
		return nil, nil
	}
	text, err := json.Marshal(sent)
	if err != nil {
		return nil, err
	}
	return keys.Seal(filledPlace, id.String(), personal.New(string(text)))
}

func openFilled(ctx context.Context, q database.Querier, keys *personal.Keys, id uuid.UUID) (sent []coreapi.FormSent, err error) {
	var sealed []byte
	if err := q.QueryRow(ctx, `SELECT filled_in FROM payments.payment WHERE id = $1`, id).Scan(&sealed); err != nil || sealed == nil {
		return nil, err
	}
	text, err := keys.Open(ctx, filledPlace, id.String(), sealed)
	if err != nil {
		return nil, err
	}
	return sent, json.Unmarshal([]byte(text.Reveal()), &sent)
}

// Ready says whether a service of a partner can be used now, for menus. With
// low, little money at the partner is enough to say no.
func Ready(ctx context.Context, q database.Querier, partner uuid.UUID, service coreapi.PartnerServiceName, low bool) (bool, error) {
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return false, err
	}
	w, err := partners.Of(ctx, q, partner, 0)
	if p := (httpapi.Problem{}); errors.Is(err, record.NotFound) || errors.As(err, &p) {
		return false, nil
	}
	if err != nil || partners.Service(w.Settings, service) == nil || w.Open(service, today) != nil {
		return false, err
	}
	pot := potOf(w)
	if err := pot.read(ctx, q, ``); err != nil {
		return false, err
	}
	if pot.kind == coreapi.PotWithPartner && pot.free().Sign() <= 0 {
		return false, nil
	}
	return pot.level == coreapi.LevelGood || pot.level != coreapi.LevelStop && !low, nil
}

// sameAmount refuses an amount in the form that is not the one that is paid.
func sameAmount(form, paid string) error {
	if form == "" {
		return nil
	}
	a, err := money.ParseDecimal(form)
	if err != nil {
		return err
	}
	if b, err := money.ParseDecimal(paid); err != nil || !a.Equal(b) {
		return httpapi.Wrong("amount", "form_amount_other", "the form has another amount")
	}
	return nil
}
