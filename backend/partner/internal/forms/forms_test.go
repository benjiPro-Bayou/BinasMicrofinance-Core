package forms

import (
	"errors"
	"strings"
	"testing"

	"binascore.local/backend/platform/inside"
)

var payment = Values{"reference": "BC-1", "amount": "1500.5", "currency": "ETB", "to_number": "1000 2000/3", "to_name": "Almaz <b> & Söhne", "note": "School fees for two children", "date": "2026-12-24"}

func field(ours, theirs, change string, length int) inside.PartnerField {
	return inside.PartnerField{Ours: ours, Theirs: theirs, Change: change, Length: length}
}

func fixed(value, theirs string) inside.PartnerField {
	return inside.PartnerField{Fixed: &value, Theirs: theirs}
}

func build(t *testing.T, kind, method, path string, fields ...inside.PartnerField) Message {
	t.Helper()
	m, err := Build(kind, inside.PartnerService{Method: method, Path: path, Fields: fields}, payment)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func same(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s:\n got %s\nwant %s", what, got, want)
	}
}

func TestBuild(t *testing.T) {
	m := build(t, JSON, "POST", "/pay/{to_number}", field("amount", "payment.amount", "", 0), fixed("BINAS", "payment.sender"), field("reference", "ids.0.value", "", 0), field("to_alias", "alias", "", 0))
	same(t, "JSON", string(m.Body), `{"ids":[{"value":"BC-1"}],"payment":{"amount":"1500.5","sender":"BINAS"}}`)
	same(t, "a path keeps its parts", m.Path, "/pay/1000%202000%2F3")

	m = build(t, XML, "POST", "/", fixed("urn:iso:std:iso:20022:tech:xsd:pacs.008.001.08", "Document/@xmlns"), field("amount", "Document/Tx/Amt", "no_point", 0), field("currency", "Document/Tx/Amt/@Ccy", "", 0), field("to_name", "Document/Tx/Nm", "", 0))
	same(t, "XML in the order of the settings", string(m.Body), `<?xml version="1.0" encoding="UTF-8"?>`+"\n"+
		`<Document xmlns="urn:iso:std:iso:20022:tech:xsd:pacs.008.001.08"><Tx><Amt Ccy="ETB">150050</Amt><Nm>Almaz &lt;b&gt; &amp; Söhne</Nm></Tx></Document>`)

	m = build(t, JSON, "GET", "/status?v=2", field("reference", "id", "", 0))
	same(t, "a question without content", m.Path+string(m.Body), "/status?v=2&id=BC-1")
	m = build(t, ISO8583, "0200", "", field("amount", "4", "no_point", 0), fixed("123", "11"), fixed("ETB", "49"), field("to_number", "103", "digits", 0))
	same(t, "a card message", string(m.Body), "0200"+"9020000000008000"+"0000000002000000"+"000000150050"+"000123"+"ETB"+"09100020003")
}

func TestChanges(t *testing.T) {
	for _, x := range []struct{ change, value, want string }{
		{"no_point", "12", "1200"}, {"no_point", "12.5", "1250"}, {"no_point", "0.05", "5"}, {"no_point", "0", "0"}, {"decimals", "12", "12.00"}, {"decimals", "12.5", "12.50"}, {"decimals", "12.505", "12.505"},
		{"upper", "ab", "AB"}, {"digits", "+251 91-1", "251911"}, {"date_compact", "2026-12-24", "20261224"}, {"time_compact", "2026-12-24T10:20:30Z", "20261224102030"},
	} {
		got, err := changed(field("note", "x", x.change, 0), x.value)
		if err != nil || got != x.want {
			t.Errorf("%s of %s: %q %v, want %q", x.change, x.value, got, err, x.want)
		}
	}
}

// A mistake in the settings is found before anything goes out.
func TestWrongSettings(t *testing.T) {
	for name, x := range map[string]struct {
		kind, method, path string
		fields             []inside.PartnerField
	}{
		"a cut account":         {JSON, "POST", "/", []inside.PartnerField{field("to_number", "a", "", 5)}},
		"a cut amount":          {JSON, "POST", "/", []inside.PartnerField{field("amount", "a", "", 3)}},
		"a path without value":  {JSON, "POST", "/{to_alias}", nil},
		"two values":            {JSON, "POST", "/", []inside.PartnerField{field("amount", "a", "", 0), field("note", "a", "", 0)}},
		"below a value":         {JSON, "POST", "/", []inside.PartnerField{field("amount", "a", "", 0), field("note", "a.b", "", 0)}},
		"a gap in a list":       {JSON, "POST", "/", []inside.PartnerField{field("amount", "a.1", "", 0)}},
		"an empty step":         {JSON, "POST", "/", []inside.PartnerField{field("amount", "a..b", "", 0)}},
		"two first elements":    {XML, "POST", "/", []inside.PartnerField{field("amount", "a", "", 0), field("note", "b", "", 0)}},
		"a text beside parts":   {XML, "POST", "/", []inside.PartnerField{field("amount", "a", "", 0), field("note", "a/b", "", 0)}},
		"a name with a bracket": {XML, "POST", "/", []inside.PartnerField{field("amount", "a><b", "", 0)}},
		"letters for digits":    {ISO8583, "0200", "", []inside.PartnerField{field("note", "4", "", 0)}},
		"an unknown field":      {ISO8583, "0200", "", []inside.PartnerField{field("note", "65", "", 0)}},
		"no kind":               {ISO8583, "POST", "", nil},
	} {
		_, err := Build(x.kind, inside.PartnerService{Method: x.method, Path: x.path, Fields: x.fields}, payment)
		var s Setting
		if !errors.As(err, &s) {
			t.Errorf("%s: %v", name, err)
		}
	}
	m := build(t, JSON, "POST", "/", field("note", "a", "", 6))
	same(t, "a note may be cut", string(m.Body), `{"a":"School"}`)
}

func TestRead(t *testing.T) {
	s := func(code, reference string) inside.PartnerService {
		return inside.PartnerService{Reads: []inside.PartnerRead{{What: "code", Theirs: code}, {What: "partner_reference", Theirs: reference}},
			Answers: []inside.PartnerAnswer{{Theirs: "00", Result: "paid"}, {Theirs: "14", Result: "failed", Why: "No such account"}}}
	}
	card, err := packCard("0210", []pair{{"39", "00"}, {"37", "ABC"}, {"102", "77"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct{ name, kind, body, code, reference, want string }{
		{"paid", JSON, `{"s":{"code":"00"},"list":[{"id":9007199254740993}]}`, "s.code", "list.0.id", "paid 00 9007199254740993"},
		{"failed", JSON, `{"s":"14"}`, "s", "x", "failed 14 "},
		{"a code nobody set", JSON, `{"s":"99"}`, "s", "x", "unknown 99 "},
		{"no code", JSON, `{"x":"1"}`, "s", "x", "unknown  1"},
		{"no JSON", JSON, `<html>Bad gateway</html>`, "s", "x", "unknown  "},
		{"cut off", JSON, `{"s":"00"`, "s", "x", "unknown  "},
		{"more after it", JSON, `{"s":"00"}{"s":"14"}`, "s", "x", "unknown  "},
		{"XML", XML, `<n:Doc xmlns:n="urn:x"><n:Sts Cd="00"> A </n:Sts></n:Doc>`, "Doc/Sts/@Cd", "Doc/Sts", "paid 00 A"},
		{"the first of two", ISO20022, `<D><S>14</S><S>00</S></D>`, "D/S", "x", "failed 14 "},
		{"XML cut off", XML, `<D><S>00</S>`, "D/S", "x", "unknown  "},
		{"XML with other files", XML, `<!DOCTYPE D [<!ENTITY e SYSTEM "file:///etc/passwd">]><D><S>00</S></D>`, "D/S", "x", "unknown  "},
		{"card", ISO8583, string(card), "39", "37", "paid 00 ABC"},
		{"card cut off", ISO8583, string(card[:len(card)-1]), "39", "37", "unknown  "},
		{"card with more", ISO8583, string(card) + "1", "39", "37", "unknown  "},
		{"nothing", ISO8583, "", "39", "37", "unknown  "},
	} {
		a := Read(x.kind, s(x.code, x.reference), []byte(x.body))
		same(t, x.name, strings.Join([]string{a.Result, a.Code, a.Found["partner_reference"]}, " "), x.want)
	}
}
