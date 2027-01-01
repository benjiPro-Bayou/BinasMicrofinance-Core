package traffic

import (
	"strconv"
	"strings"

	"binascore.local/backend/platform/inside"
)

// Played is the kind of a partner that we play ourselves, to try everything
// without a contract. The core refuses it where real money moves.
const Played = "simulator"

// played answers by the last digit of the number, so that a tester can choose
// what happens: 7 is refused, 8 gives no answer and is paid when we ask again,
// 9 gives no answer at all, 6 is never reached, and all others are paid.
func played(c inside.PartnerCall) inside.PartnerResult {
	paid := inside.PartnerResult{Result: inside.ResultPaid, Code: "00", TookMs: 1, Found: map[string]string{"partner_reference": "PLAY-" + c.Reference}}
	number := c.Values["to_number"] + c.Values["bill_number"]
	question := c.Service.Service == "status"
	switch last := number[max(len(number)-1, 0):]; {
	case c.Service.Service == "name_check" && last == "5":
		return inside.PartnerResult{Result: inside.ResultFailed, Code: "14", Why: "No account has this number", TookMs: 1}
	case c.Service.Service == "name_check" && c.Values["bill_number"] != "":
		// The same number always has the same bill, so it can be paid once.
		paid.Found = map[string]string{"partner_reference": "BILL-" + number, "name": "Played Customer", "amount": strconv.Itoa(100+10*len(number)) + ".00"}
		return paid
	case c.Service.Service == "name_check":
		paid.Found["name"] = "Played Person " + strings.Repeat("I", max(len(number)%4, 1))
		return paid
	case last == "6":
		return inside.PartnerResult{Result: inside.ResultNotSent, Problem: "no_connection", TookMs: 1}
	case last == "7":
		return inside.PartnerResult{Result: inside.ResultFailed, Code: "51", Why: "The account cannot take this payment", TookMs: 1}
	case last == "8" && !question, last == "9":
		return inside.PartnerResult{Result: inside.ResultUnknown, Problem: "no_answer", TookMs: 1}
	case c.Service.Service == "bill":
		paid.Found["token"] = "1234 5678 9012 3456 7890"
	}
	return paid
}
