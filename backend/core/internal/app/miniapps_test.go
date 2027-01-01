package app

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"binascore.local/backend/core/internal/miniapps"
	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/platform/inside"
)

func asksCore[Out any](x *billing, method, path string, in any) (Out, string) {
	out, err := inside.Ask[Out](ctx, x.door, x.in(), method, "/asking/"+path, in)
	return out, code(err)
}

func (x *billing) orders(number, amount string, change func(*inside.PartnerOrder)) string {
	in := inside.PartnerOrder{Number: number, Amount: amount, Currency: "ETB", Text: "Ride to Piassa"}
	if change != nil {
		change(&in)
	}
	out, no := asksCore[inside.PartnerOrderState](x, http.MethodPost, "RIDES/orders", in)
	return words(no, out.Number, out.State, out.Returned)
}

func (x *billing) order(number string) inside.PartnerOrderState {
	x.t.Helper()
	out, no := asksCore[inside.PartnerOrderState](x, http.MethodGet, "RIDES/order?number="+url.QueryEscape(number), nil)
	if no != "" {
		x.t.Errorf("order %s: %s", number, no)
	}
	return out
}

// rides plays a company with a mini app for the browser tests: its page, and its
// server, which alone knows the keys and the amounts.
func (s tester) rides(w http.ResponseWriter, r *http.Request) {
	keys, err := s.in().Keys(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	answer := func(out any, err error) {
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	}
	q := r.URL.Query()
	switch r.URL.Path {
	case "/v1/test/rides/person":
		id, err := s.app.payments.MiniAppsOf(r.Context(), s.in().Pool, "RIDES", false)
		if err != nil {
			answer(nil, err)
			return
		}
		out, err := miniapps.Who(r.Context(), s.in().Pool, keys, id, q.Get("ticket"))
		answer(out, err)
	case "/v1/test/rides/order":
		answer(s.app.payments.Order(r.Context(), s.in(), keys, "RIDES", inside.PartnerOrder{Number: q.Get("number"), Amount: q.Get("amount"), Currency: "ETB", Text: "Ride from Bole to Piassa"}))
	case "/v1/test/rides/state":
		answer(s.app.payments.OrderState(r.Context(), s.in(), keys, "RIDES", q.Get("number"), false))
	default:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(ridesPage))
	}
}

const ridesPage = `<!doctype html><html lang="en"><meta name="viewport" content="width=device-width"><title>Rides</title>
<style>body{font:17px system-ui;margin:0;padding:20px;background:#fff;color:#13233a}button{display:block;width:100%;min-height:52px;margin:12px 0;border:0;border-radius:12px;background:#0b6b4f;color:#fff;font:inherit}p{line-height:1.5}</style>
<main><h1>Rides</h1><p id="who">One moment</p><p>Bole to Piassa, 9 km, a car in 4 minutes.</p>
<button id="good">Order for ETB 120.00</button><button id="bad">Order a car that is full</button><p id="state" role="status"></p></main>
<script>
const at = '/v1/test/rides', say = (x) => { const text = JSON.stringify(x); window.ReactNativeWebView ? window.ReactNativeWebView.postMessage(text) : window.parent.postMessage(text, '*'); };
const show = (id, text) => { document.getElementById(id).textContent = text; };
fetch(at + '/person' + location.search).then((r) => r.json()).then((x) => show('who', 'Hello ' + (x.name || 'guest')));
const order = (end) => async () => { const number = 'R-' + Date.now() + end; await fetch(at + '/order?amount=120&number=' + number); say({ type: 'pay', order: number }); };
document.getElementById('good').onclick = order('1'); document.getElementById('bad').onclick = order('7');
window.addEventListener('message', async (e) => { const x = JSON.parse(e.data); const s = await (await fetch(at + '/state?number=' + x.order)).json(); show('state', 'The app says ' + x.state + ', our server says ' + s.state); });
</script></html>`

func miniApp(partner string, more object) object {
	return with(object{"version": 0, "partner_id": partner, "names": object{"en": "Rides", "am": "ጉዞ"}, "texts": object{"en": "Call a car"}, "icon": "Car", "address": "https://rides.example/start?from=binas", "category": "transport", "asks": []string{"name", "phone"}, "position": 1, "active": true}, more)
}

// An app of another company opens in the client app and is paid on our own
// screen (A24.1 to A24.7).
func TestMiniApps(t *testing.T) {
	t.Parallel()
	x, h := withPaying(t)
	x.sql(`UPDATE devices.rule SET day_most = 90000`)
	shop := x.newBiller("RIDES", object{"arrives": "order"})
	apps := func() clientapi.MiniApps {
		t.Helper()
		out, no := sees[clientapi.MiniApps](h, "/mini-apps", object{"language": "am"})
		if no != "" {
			t.Errorf("the mini apps: %s", no)
		}
		return out
	}

	// Two persons turn it on (A24.1).
	id := newID()
	path := "/mini-apps/" + id
	x.put(path, miniApp(x.biller, nil), "mini_app_orders")
	x.put(path, miniApp(shop, object{"address": "http://rides.example"}), "address_wrong")
	x.waits("PUT", path, miniApp(shop, nil))
	x.expect("before the second person", words(len(apps().Items)), "0")
	x.put(path, miniApp(shop, nil), "")
	a := apps().Items[0]
	x.expect("the mini app", words(a.Name, opt(a.Text), a.Company, a.Decided, len(a.Asks), len(a.Shares)), "ጉዞ Call a car Biller RIDES false 2 0")

	// The company learns a code, and more only after a yes (A24.7).
	_, no := sees[clientapi.MiniAppOpened](h, "/mini-apps/open", object{"id": id, "language": "am"})
	x.expect("not asked yet", no, "mini_app_asks")
	opens := func(shares any) inside.PartnerHearsPerson {
		t.Helper()
		page, no := sees[clientapi.MiniAppOpened](h, "/mini-apps/open", object{"id": id, "language": "am", "shares": shares})
		u, err := url.Parse(page.Address)
		if err != nil || no != "" {
			t.Fatalf("the page: %v %s", err, no)
		}
		x.expect("the address", words(u.Scheme, u.Host, u.Path, u.Query().Get("from"), u.Query().Get("language"), len(u.Query())), "https rides.example /start binas am 3")
		who, no := asksCore[inside.PartnerHearsPerson](x, http.MethodPost, "RIDES/people", inside.PartnerAsksPerson{Ticket: u.Query().Get("ticket")})
		if no != "" {
			t.Errorf("who it is: %s", no)
		}
		_, no = asksCore[inside.PartnerHearsPerson](x, http.MethodPost, "WATER/people", inside.PartnerAsksPerson{Ticket: u.Query().Get("ticket")})
		x.expect("another company", no, "service_off")
		return who
	}
	first := opens([]string{})
	x.expect("only a code", words(first.Name, first.Phone, first.Person != uuid.Nil), "true")
	second := opens([]string{"name"})
	x.expect("the name too", words(second.Name != "", second.Phone, second.Person == first.Person), "true  true")
	x.expect("shared", words(apps().Items[0].Decided, len(apps().Items[0].Shares)), "true 1")
	if _, no := sees[clientapi.Done](h, "/mini-apps/shares", object{"id": id, "shares": []string{}}); no != "" {
		t.Errorf("taking it back: %s", no)
	}
	x.expect("taken back", opens(nil).Name, "")
	_, no = asksCore[inside.PartnerHearsPerson](x, http.MethodPost, "RIDES/people", inside.PartnerAsksPerson{Ticket: "ABC"})
	x.expect("no such ticket", no, "ticket_unknown")

	// The order comes from the company, never from the page.
	x.expect("an order", x.orders("R-1", "250.00", nil), "R-1 open 0.00")
	x.expect("the same again", x.orders("R-1", "250", nil), "R-1 open 0.00")
	x.expect("with another amount", x.orders("R-1", "25.00", nil), "reference_used")
	x.expect("no amount", x.orders("R-2", "0", nil), "amount_wrong")
	other := uuid.New()
	x.orders("R-3", "10", func(o *inside.PartnerOrder) { o.Person = &other })
	h.ask(object{"kind": "bill", "app_id": id, "number": "R-3"}, "order_other")
	h.ask(object{"kind": "bill", "app_id": id, "number": "R-9"}, "order_unknown")
	h.ask(object{"kind": "bill", "biller_id": shop, "number": "R-1"}, "field_wrong")
	h.ask(object{"kind": "bill", "app_id": id, "number": "R-1", "amount": "1"}, "bill_amount")
	x.expect("not at the counter", words(x.abel.does("/bills/questions", object{"partner_id": shop, "account_id": x.savings, "number": "R-1"}, "partner_service_off")["code"] != nil), "true")
	places, _ := sees[clientapi.PayPlaces](h, "/pay/places", object{"language": "am"})
	x.expect("not among the bills", words(len(places.Billers)), "1")

	// Paid once, on our own screen and with the PIN (A24.2, A24.3).
	before := x.lies(x.savings)
	ask := object{"kind": "bill", "app_id": id, "number": "R-1"}
	q := h.ask(ask, "")
	x.expect("what it costs", words(q.Name, opt(q.Amount), opt(q.Total), opt(q.Period), *q.Category), "Biller RIDES 250.00 255.75 Ride to Piassa transport")
	late := h.ask(ask, "")
	h.agrees(q, object{"pin": "111222"}, "pin_wrong")
	x.expect("no money without the PIN", words(before == x.lies(x.savings), x.order("R-1").State), "true open")
	x.says(inside.ResultUnknown)
	paid := h.agrees(q, nil, "")
	h.agrees(late, nil, "bill_paid")
	x.work()
	x.expect("not known yet", words(h.receipt(paid.Id), x.order("R-1").State), "bill checking Biller RIDES Biller RIDES 250.00 5.75 255.75 0.00 checking")
	x.says(inside.ResultPaid)
	x.due()
	now := x.order("R-1")
	x.expect("paid", words(now.State, now.Reference == paid.Number), "paid true")
	for range 10 {
		x.expect("sent again", x.orders("R-1", "250.00", nil), "R-1 paid 0.00")
	}
	h.ask(ask, "bill_paid")

	// A try that fails gives the money back, and it can be paid again.
	x.orders("R-4", "40", nil)
	x.says(inside.ResultFailed)
	failed := h.agrees(h.ask(object{"kind": "bill", "app_id": id, "number": "R-4"}, ""), nil, "")
	x.work()
	x.expect("refused", words(x.order("R-4").State, strings.Fields(h.receipt(failed.Id))[1]), "refused returned")
	x.says(inside.ResultPaid)
	h.agrees(h.ask(object{"kind": "bill", "app_id": id, "number": "R-4"}, ""), nil, "")
	x.work()
	x.expect("the second time", x.order("R-4").State, "paid")

	// It gives back, never more than it got, to the same account (A24.5).
	back := func(reference, amount string) string {
		_, no := asksCore[inside.PartnerArrived](x, http.MethodPost, "RIDES/returns", inside.PartnerReturn{Reference: reference, FirstReference: now.Reference, Amount: amount, Reason: "No car came"})
		return no
	}
	had := x.lies(x.savings)
	x.expect("a part", back("B-1", "100.10"), "")
	x.expect("the same part", back("B-1", "100.10"), "")
	x.expect("too much", back("B-2", "149.91"), "return_too_much")
	x.expect("the rest", back("B-3", "49.90"), "")
	x.expect("the account", words(had, x.lies(x.savings)), "99698.50 99848.50")
	x.expect("the order", words(x.order("R-1").State, x.order("R-1").Returned), "paid 150.00")

	// What the company gets is what was paid less what it gave back and our
	// part (A24.6): 290.00 - 150.00 - 1% of 140.00.
	due := x.read("/partners/" + shop + "/unsettled")
	x.expect("the settlement", words(due["net"], due["we_pay"]), "138.60 true")

	// The rules for every payment count here too (A24.4).
	x.orders("R-5", "60000", nil)
	h.ask(object{"kind": "bill", "app_id": id, "number": "R-5"}, "partner_amount")

	// Turned off: gone at once, and a yes that was ready pays nothing (A24.1).
	x.orders("R-6", "20", nil)
	ready := h.ask(object{"kind": "bill", "app_id": id, "number": "R-6"}, "")
	x.does(path+"/stop", object{"reason": "The cars do not come"}, "")
	x.expect("gone", words(len(apps().Items)), "0")
	h.agrees(ready, nil, "mini_app_closed")
	_, no = sees[clientapi.MiniAppOpened](h, "/mini-apps/open", object{"id": id, "language": "am"})
	x.expect("the page", no, "mini_app_closed")
	shown := x.read("/mini-apps")["items"].([]any)[0].(object)
	x.expect("the list", words(shown["active"], shown["stopped_why"], shown["clients"]), "false The cars do not come 1")
	x.expect("money still comes back", back("B-4", "1"), "")
}
