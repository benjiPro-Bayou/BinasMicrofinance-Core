package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/accounts"
)

// hears gives the messages since the last time, as phones show them, without
// the numbers of receipts.
func (s tester) hears(since *int64) string {
	s.t.Helper()
	if err := s.app.tellClients(ctx, s.in(), time.Now().Add(time.Minute)); err != nil {
		s.t.Fatal(err)
	}
	keys, err := s.in().Keys(ctx)
	if err != nil {
		s.t.Fatal(err)
	}
	rows, err := s.in().Pool.Query(ctx, `SELECT id, position, kind, sealed FROM messages.outgoing WHERE position > $1 AND kind ~ '^(accounts|loans|remittances)[.]' ORDER BY position`, *since)
	if err != nil {
		s.t.Fatal(err)
	}
	type message struct {
		ID       uuid.UUID
		Position int64
		Kind     string
		Sealed   []byte
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[message])
	if err != nil {
		s.t.Fatal(err)
	}
	out := []string{}
	for _, m := range list {
		*since = m.Position
		var one struct {
			Phone  string
			Values map[string]string
		}
		text, err := keys.Open(ctx, "messages.outgoing", m.ID.String(), m.Sealed)
		if err == nil {
			err = json.Unmarshal([]byte(text.Reveal()), &one)
		}
		if err != nil {
			s.t.Fatal(err)
		}
		if number, there := one.Values["number"]; there {
			if number == "" || number == "0" {
				s.t.Errorf("%s has no number", m.Kind)
			}
			one.Values["number"] = "N"
		}
		said, _, err := s.app.messages.Text(ctx, s.in().Pool, m.Kind, "en", one.Values)
		if err != nil {
			s.t.Fatal(err)
		}
		out = append(out, one.Phone[len(one.Phone)-4:]+" "+said.Body)
	}
	return strings.Join(out, "\n")
}

// Every payment gives a receipt on paper and as a message (1.8, 3.1). The
// institution can switch the message off.
func TestReceiptsByMessage(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	end := func(id string) string {
		number := x.read("/accounts/" + id)["account"].(object)["number"].(string)
		return number[len(number)-4:]
	}
	one, two := name4("Marta")[4:], name4("Yonas")[4:]
	var since int64
	x.hears(&since)

	in := x.abel.does("/counter/deposits", object{"account_id": x.savings, "amount": "1500"}, "")
	x.expect("a deposit", x.hears(&since), one+" ETB 1,500.00 came into your account ending in "+end(x.savings)+". Balance: ETB 101,500.00. No. N")
	x.abel.does("/counter/payments/"+in["id"].(string)+"/undoing", object{"reason": "The wrong account"}, "")
	x.expect("taken back", x.hears(&since), one+" A payment of ETB 1,500.00 on your account ending in "+end(x.savings)+" was taken back. Balance: ETB 100,000.00. No. N")
	x.out(x.abel, x.savings, "250.50", nil, "")
	x.expect("a withdrawal", x.hears(&since), one+" ETB 250.50 went out of your account ending in "+end(x.savings)+". Balance: ETB 99,749.50. No. N. Was it not you? Go to your branch.")
	x.does("/accounts/"+x.savings+"/transfers", object{"to_id": x.other, "amount": "1000"}, "")
	x.expect("a transfer", x.hears(&since), one+" ETB 1,000.00 went out of your account ending in "+end(x.savings)+". Balance: ETB 98,749.50. No. N. Was it not you? Go to your branch.\n"+
		two+" ETB 1,000.00 came into your account ending in "+end(x.other)+". Balance: ETB 101,000.00. No. N")
	own := x.opens(x.marta, x.product, nil, "")
	x.does("/accounts/"+x.savings+"/transfers", object{"to_id": own, "amount": "749.50"}, "")
	x.expect("between own accounts", x.hears(&since), one+" ETB 749.50 went out of your account ending in "+end(x.savings)+". Balance: ETB 98,000.00. No. N. Was it not you? Go to your branch.")
	x.does("/accounts/"+x.savings+"/deposits", object{"amount": "0", "payment_type_id": x.tester.bank()}, "field_wrong")
	x.expect("a payment that did not happen", x.hears(&since), "")

	x.put("/message-kinds/"+accounts.PaidIn, x.texts(accounts.PaidIn, object{"first": []string{}, "second": "email"}), "second_off")
	x.put("/message-kinds/"+accounts.PaidIn, x.texts(accounts.PaidIn, object{"first": []string{}}), "")
	x.put("/message-kinds/accounts.dormant", x.texts("accounts.dormant", object{"first": []string{}}), "field_missing")
	x.deposits(x.savings, "10", nil, "")
	x.expect("switched off", x.hears(&since), "")
	if k := x.read("/message-kinds/" + accounts.PaidIn)["kind"].(object); len(k["first"].([]any)) != 0 || k["can_be_off"] != true {
		t.Errorf("switched off: %v", k)
	}
}

// texts is the form of a message kind as it is now.
func (s tester) texts(kind string, more object) object {
	s.t.Helper()
	full := s.read("/message-kinds/" + kind)
	k := full["kind"].(object)
	return with(object{"version": k["version"], "first": k["first"], "second_after": 120, "texts": full["texts"]}, more)
}

// What a loan does is told too, and an account that pays a loan says so.
func TestReceiptsOfLoans(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	var since int64
	x.hears(&since)
	l, _, loan, _ := x.borrows()
	if got := x.hears(&since); !strings.Contains(got, "Your loan is paid out: ETB ") {
		t.Errorf("paid out: %s", got)
	}
	in := x.abel.does("/counter/loans", object{"loan_id": loan, "what": "pay", "amount": "4000"}, "")
	if got := x.hears(&since); !strings.Contains(got, "We got ETB 4,000.00 for your loan ending in ") || !strings.Contains(got, "Left without interest: ETB 3") {
		t.Errorf("a payment in cash: %s", got)
	}
	x.abel.does("/counter/payments/"+in["id"].(string)+"/undoing", object{"reason": "The wrong loan"}, "")
	if got := x.hears(&since); !strings.Contains(got, "The payment of ETB 4,000.00 for your loan ending in ") || !strings.Contains(got, "ETB 40,000.00") {
		t.Errorf("taken back: %s", got)
	}
	total := l.read("/loans/" + loan + "/payment?what=close")["result"].(object)["amount"]
	l.paid(loan, x.savings, "2026-12-24", total.(string), object{"what": "close"}, "")
	if got := x.hears(&since); !strings.Contains(got, " to your loan. Balance: ") || !strings.Contains(got, "is paid back. Thank you.") {
		t.Errorf("the last payment: %s", got)
	}
}

// The sender and the receiver of money hear of it. No message holds the
// reference, and nobody hears while head office looks at the names.
func TestMessagesAboutMoneyByName(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	var since int64
	x.hears(&since)
	lulit := object{"name": "Lulit Abera", "phone": "0911223344"}
	id := x.remits(x.abel, "7850", lulit, "")
	got := x.hears(&since)
	mobile := got[:4]
	x.expect("sent", got, mobile+" You sent ETB 7,850.00 to Lulit Abera. It waits until 23 Jan 2027. Give the reference on your receipt only to Lulit Abera. Receipt N\n"+
		"3344 Marta Of Marta sent you ETB 7,850.00. Ask Marta Of Marta for the reference and bring it with your ID to one of our branches before 23 Jan 2027.")
	reference := x.abel.read("/remittances/" + id)["reference"]
	x.hana.does("/remittances/"+id+"/payout", paper(reference, "Lulit Abera", "K-100"), "")
	x.expect("paid", x.hears(&since), mobile+" Lulit Abera got the ETB 7,850.00 that you sent.")

	held := "/remittances/" + x.remits(x.abel, "500", object{"name": "Bekele Danger Sample", "phone": "0911223355"}, "")
	x.expect("held", x.hears(&since), mobile+" You sent ETB 500.00 to Bekele Danger Sample. It waits until 23 Jan 2027. Give the reference on your receipt only to Bekele Danger Sample. Receipt N")
	x.put(held+"/release", object{"version": 1, "reason": "Another person"}, "")
	x.expect("let go", x.hears(&since), "3355 Marta Of Marta sent you ETB 500.00. Ask Marta Of Marta for the reference and bring it with your ID to one of our branches before 23 Jan 2027.")
	x.abel.does(held+"/return", object{"reason": "Nobody came", "seen": true}, "")
	x.expect("given back", x.hears(&since), mobile+" The ETB 500.00 that you sent to Bekele Danger Sample was given back to you. Receipt N")
}
