package app

import (
	"maps"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"binascore.local/backend/core/internal/paying"
	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/platform/inside"
)

// withPaying has a client with a phone beside the partners of withBiller.
func withPaying(t *testing.T) (*billing, *handset) {
	t.Helper()
	x := withBiller(t, object{"proof": "token"})
	officer, manager, _ := x.staffOf(x.bole, "phones")
	server := httptest.NewServer(x.app.Inside())
	t.Cleanup(server.Close)
	c := &calling{tester: x.tester, door: inside.NewOther(server.URL, inside.CoreClient()), bole: x.bole, marta: x.marta, savings: x.savings, product: x.product, officer: officer, manager: manager}
	h := c.uses()
	return x, h
}

func (h *handset) ask(more object, expected string) clientapi.PayQuestion {
	h.x.t.Helper()
	q, no := sees[clientapi.PayQuestion](h, "/pay/ask", with(object{"account_id": h.x.savings}, more))
	if no != expected {
		h.x.t.Errorf("asking %v: %q, expected %q", more, no, expected)
	}
	return q
}

func (h *handset) agrees(q clientapi.PayQuestion, change object, expected string) clientapi.Receipt {
	h.x.t.Helper()
	total := ""
	if q.Total != nil {
		total = *q.Total
	}
	in := with(object{"id": q.Id, "total": total, "pin": martasPIN}, change)
	if in["proof"] == nil {
		in["proof"] = h.proof(inside.SignsPay, q.Id.String(), in["total"].(string))
	}
	r, no := sees[clientapi.Receipt](h, "/pay/make", in)
	if no != expected {
		h.x.t.Errorf("paying %s: %q, expected %q", q.Name, no, expected)
	}
	return r
}

func (h *handset) receipt(id uuid.UUID) string {
	h.x.t.Helper()
	r, no := sees[clientapi.Receipt](h, "/pay/one", object{"id": id})
	return words(no, r.Kind, r.State, r.Name, r.To, r.Amount, r.Fee, r.Total, r.Returned)
}

func with2(m map[string]string, key, value string) map[string]string {
	out := maps.Clone(m)
	out[key] = value
	return out
}

func opt(p *string) string {
	if p == nil {
		return "-"
	}
	return *p
}

// lies is what an account has.
func (x *billing) lies(account string) string {
	x.t.Helper()
	return x.read("/accounts/" + account)["account"].(object)["balance"].(string)
}

// A client pays alone: the name and the cost come first, the yes is signed
// by the phone and given with the PIN, and nothing is called paid before it
// arrived (A3.4, A3.12, A8.4, A8.7, A8.12, A26.6).
func TestPayingFromThePhone(t *testing.T) {
	t.Parallel()
	x, h := withPaying(t)
	x.sql(`UPDATE devices.rule SET day_most = 90000`)
	x.sql(`INSERT INTO devices.rule (clients, branch_only, day_most, lower_days, changed_system, changed_app, oldest_app, keep_months, change_id, version) SELECT 3, false, 90000, 3, 'lower', 'refuse', '1', 24, (SELECT id FROM platform.change LIMIT 1), 1 WHERE NOT EXISTS (SELECT FROM devices.rule)`)

	// To somebody here, by the account number.
	number := h.x.numberOf(x.other)
	found, no := sees[clientapi.Receiver](h, "/pay/find", object{"value": number, "currency": "ETB"})
	x.expect("the name", words(no, found.Name, found.Here, found.Shown == number), "Yonas O••• Y••• true true")
	q := h.ask(object{"kind": "person", "found_id": found.Id, "amount": "300", "note": "Rent"}, "")
	x.expect("what it costs", words(q.Name, opt(q.Amount), opt(q.Fee), opt(q.Total), q.Enough), "Yonas O••• Y••• 300.00 0.00 300.00 true")
	h.agrees(q, object{"pin": "111222"}, "pin_wrong")
	h.agrees(q, object{"total": "200.00"}, "cost_changed")
	h.agrees(q, object{"proof": h.proof(inside.SignsPay, q.Id.String(), "1.00")}, "proof_wrong")
	r := h.agrees(q, nil, "")
	again := h.agrees(q, nil, "")
	x.expect("the receipt", words(r.State, r.Number != "", again.Number == r.Number, r.AccountNumber == h.x.numberOf(x.savings), opt(r.Note)), "paid true true true Rent")
	x.expect("twice the same yes", x.lies(x.other), "100300.00")
	if h.ask(object{"kind": "person", "found_id": found.Id, "amount": "100000"}, "").Enough {
		t.Error("more than there is")
	}

	x.loads(x.partner, "5000", "T-1", "")
	// To another bank. The partner does not answer at first.
	x.program.answer(func(c inside.PartnerCall) inside.PartnerResult { return plays(c, inside.ResultUnknown) })
	q = h.ask(object{"kind": "bank", "bank_id": x.bank, "number": theirNumber, "amount": "100"}, "")
	if q.Problem == nil || q.Total != nil {
		t.Errorf("no name, and it can be paid: %+v", q)
	}
	x.program.answer(says(inside.ResultPaid))
	q = h.ask(object{"kind": "bank", "bank_id": x.bank, "number": theirNumber, "amount": "100"}, "")
	sent := h.agrees(q, nil, "")
	x.expect("before the answer", words(q.Name, q.To, sent.State), "Dawit Bekele Awash Bank, ••7890 checking")
	x.program.answer(says(inside.ResultUnknown))
	x.work()
	x.expect("no answer", h.receipt(sent.Id), "bank checking Dawit Bekele Awash Bank, ••7890 100.00 "+sent.Fee+" "+sent.Total+" 0.00")
	x.program.answer(says(inside.ResultFailed))
	x.due()
	x.expect("it failed", h.receipt(sent.Id), "bank returned Dawit Bekele Awash Bank, ••7890 100.00 "+sent.Fee+" "+sent.Total+" "+sent.Total)
	x.expect("the money is back", x.lies(x.savings), "99700.00")

	// A bill, with a code for prepaid power.
	places, no := sees[clientapi.PayPlaces](h, "/pay/places", object{"language": "am"})
	x.expect("where to pay", words(no, len(places.Banks), len(places.Billers), places.Billers[0].Name, places.Billers[0].NumberName, places.Billers[0].Finds), "1 1 Biller WATER Meter number true")
	x.says(inside.ResultPaid)
	q = h.ask(object{"kind": "bill", "biller_id": x.biller, "number": meter}, "")
	x.expect("the bill", words(q.Name, q.To, opt(q.Reference), q.DueOn, opt(q.Left), opt(q.Fee), opt(q.Total)), "Almaz Tesfaye Biller WATER B-1 2026-12-30 1000.00 5.75 1005.75")
	second := x.opens(x.marta, x.product, nil, "")
	x.deposits(second, "60", nil, "")
	other := h.ask(object{"kind": "bill", "again": q.Id, "account_id": second}, "")
	x.expect("with another card", words(opt(other.Total), other.Enough, other.AccountId == uuid.MustParse(second)), "1005.75 false true")
	h.agrees(other, nil, "not_enough_money")
	paid := h.agrees(q, nil, "")
	x.work()
	x.expect("without its code", h.receipt(paid.Id), "bill checking Almaz Tesfaye Biller WATER 1000.00 5.75 1005.75 0.00")
	h.ask(object{"kind": "bill", "biller_id": x.biller, "number": meter}, "bill_paid")
	x.program.answer(func(c inside.PartnerCall) inside.PartnerResult {
		r := plays(c, inside.ResultPaid)
		if r.Found["token"] = "1111 2222 3333 4444"; c.Service.Service == "name_check" {
			r.Found = x.owes
		}
		return r
	})
	x.owes = with2(x.owes, "partner_reference", "B-2")
	q = h.ask(object{"kind": "bill", "biller_id": x.biller, "number": meter}, "")
	paid = h.agrees(q, nil, "")
	x.work()
	late, _ := sees[clientapi.Receipt](h, "/pay/one", object{"id": paid.Id})
	x.expect("with its code", words(late.State, opt(late.Code), late.WantsCode), "paid 1111 2222 3333 4444 true")

	// Between the own accounts.
	q = h.ask(object{"kind": "own", "to_account_id": second, "amount": "40"}, "")
	h.agrees(q, nil, "")
	x.expect("the own accounts", x.lies(second), "100.00")
	h.ask(object{"kind": "own", "to_account_id": x.other, "amount": "40"}, "account_not_usable")
	h.ask(object{"kind": "own", "account_id": x.other, "to_account_id": second, "amount": "40"}, "account_not_usable")

	list, no := sees[clientapi.Payments](h, "/pay/month", object{"month": "2026-12"})
	kinds := []any{no}
	for _, r := range list.Items {
		kinds = append(kinds, r.Kind, r.State)
	}
	x.expect("the month", words(kinds...), "own paid bill paid bill checking bank returned person paid")
	if list, _ := sees[clientapi.Payments](h, "/pay/month", object{"month": "2027-01"}); len(list.Items) != 0 {
		t.Error("another month has them as well")
	}
	if got := x.copy.db.Count(t, `SELECT count(*) FROM devices.use WHERE what = 'payment'`); got != 5 {
		t.Errorf("the phone made %d payments", got)
	}

	// An old question is no yes.
	q = h.ask(object{"kind": "own", "to_account_id": second, "amount": "40"}, "")
	if _, err := x.copy.db.Owner.Exec(ctx, `UPDATE paying.question SET ends_at = now() - interval '2 days'`); err != nil {
		t.Fatal(err)
	}
	h.agrees(q, nil, "question_old")
	tx, err := x.in().Pool.Begin(ctx)
	if err == nil {
		err = paying.Forget(ctx, tx)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil || x.copy.db.Count(t, `SELECT count(*) FROM paying.question`) != 0 {
		t.Errorf("old questions stay: %v", err)
	}
}
