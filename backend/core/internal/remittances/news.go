package remittances

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// The messages about money sent by name.
const (
	Sent    = "remittances.sent"
	Waits   = "remittances.waits"
	PaidOut = "remittances.paid"
	Back    = "remittances.returned"
)

func Messages() []messages.Kind {
	field := func(name, text, sample string) messages.Field {
		return messages.Field{Name: name, Text: text, Sample: sample}
	}
	amount, receiver := field("amount", "Amount", "ETB 1,500.00"), field("receiver", "Who gets it", "Sara Bekele")
	number, until := field("number", "Number of the receipt", "R-100482"), field("until", "Last day", "25 Jan 2027")
	kind := func(kind, name, title, body string, fields ...messages.Field) messages.Kind {
		return messages.Kind{Kind: kind, Name: name, Group: "Money sent by name", Class: inside.PaymentClass, Fields: fields, First: []string{inside.SMS}, Title: title, Body: body, Optional: true}
	}
	return []messages.Kind{
		kind(Sent, "Money sent, to the sender", "Money sent", "You sent [amount] to [receiver]. It waits until [until]. Give the reference on your receipt only to [receiver]. Receipt [number]", amount, receiver, until, number),
		kind(Waits, "Money waits, to the receiver", "Money waits for you", "[sender] sent you [amount]. Ask [sender] for the reference and bring it with your ID to one of our branches before [until].", amount, field("sender", "Who sent it", "Almaz Tesfaye"), until),
		kind(PaidOut, "Money given to the receiver", "Your money has arrived", "[receiver] got the [amount] that you sent.", amount, receiver),
		kind(Back, "Money given back to the sender", "Money given back", "The [amount] that you sent to [receiver] was given back to you. Receipt [number]", amount, receiver, number),
	}
}

// News is one message about money sent by name. The sender is a client; the
// receiver only has a phone.
type News struct {
	Client uuid.UUID
	Phone  personal.Text
	Kind   string
	Values map[string]string
}

// Tells says what the sender and the receiver hear when one was sent, paid or
// given back. No message holds the reference: who reads the phone of somebody
// else could take the money with it. While head office looks at the names, the
// receiver hears nothing.
func Tells(ctx context.Context, tx pgx.Tx, k *personal.Keys, id uuid.UUID) (out []News, err error) {
	list, err := rows(ctx, tx, `WHERE r.id = $1`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, record.NotFound
	}
	x := list[0]
	currency, err := organisation.Currency(ctx, tx, x.Currency)
	if err != nil {
		return nil, err
	}
	amount := x.Currency + " " + x.Amount.StringFixed(int32(currency.Decimals()))
	switch x.State {
	case coreapi.RemittancePaid:
		return []News{{Client: x.Client, Kind: PaidOut, Values: map[string]string{"amount": amount, "receiver": x.Receiver}}}, nil
	case coreapi.RemittanceReturned:
		return []News{{Client: x.Client, Kind: Back, Values: map[string]string{"amount": amount, "receiver": x.Receiver, "number": *x.endReceipt}}}, nil
	}
	if x.Version == 1 { // not when it was corrected or let go
		out = append(out, News{Client: x.Client, Kind: Sent, Values: map[string]string{"amount": amount, "receiver": x.Receiver, "until": x.LastDay.String(), "number": x.Receipt}})
	}
	if x.Held || x.phone == nil {
		return out, nil
	}
	phone, err := k.Open(ctx, phonePlace, id.String(), x.phone)
	if err != nil {
		return nil, err
	}
	names, err := clients.Names(ctx, tx, []uuid.UUID{x.Client})
	if err != nil {
		return nil, err
	}
	return append(out, News{Client: x.Client, Phone: phone, Kind: Waits, Values: map[string]string{"amount": amount, "sender": names[x.Client], "until": x.LastDay.String()}}), nil
}
