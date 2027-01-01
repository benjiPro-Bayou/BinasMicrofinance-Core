// Package forms turns our values into the message of a partner and reads its
// answer, by the settings of the partner. It sends nothing. What it cannot read
// is unknown and never a failure, because a failure gives money back.
package forms

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"binascore.local/backend/platform/inside"
)

// Kinds of messages, with the names of the agreement.
const (
	JSON     = "json"
	XML      = "xml"
	ISO20022 = "iso20022"
	ISO8583  = "iso8583"
	FILES    = "files" // one file for each message, over SFTP
)

// Values are ours, by the name of the field in the agreement.
type Values map[string]string

// Message is ready to be sent.
type Message struct {
	Method string
	Path   string // with its question, when the message has no content
	Type   string // of the content
	Body   []byte
}

// Answer is what the settings find in the answer of a partner.
type Answer struct {
	Result string // paid, failed or unknown
	Code   string
	Why    string
	Found  map[string]string // by what was read, such as partner_reference
}

// Setting is a mistake in the settings, found before anything was sent.
type Setting struct{ Text string }

func (s Setting) Error() string { return s.Text }

func setting(format string, a ...any) error { return Setting{fmt.Sprintf(format, a...)} }

// ErrKind: no message of this kind can be made here.
var ErrKind = errors.New("forms: this kind of message is not known")

// pair is one filled field of the partner.
type pair struct{ place, value string }

var digit = regexp.MustCompile(`[0-9]`)

// changed writes a value as the partner wants it.
func changed(f inside.PartnerField, value string) (string, error) {
	switch f.Change {
	case "", "none":
	case "decimals":
		whole, part, _ := strings.Cut(value, ".")
		value = whole + "." + part + strings.Repeat("0", max(0, 2-len(part)))
	case "no_point":
		// Without decimals 12 would become 12 cents.
		whole, part, _ := strings.Cut(value, ".")
		if len(part) > 2 {
			return "", setting("%s: an amount with more than two decimals cannot go without the point", f.Theirs)
		}
		value = strings.TrimLeft(whole+(part + "00")[:2], "0")
		if value == "" {
			value = "0"
		}
	case "upper":
		value = strings.ToUpper(value)
	case "digits":
		value = strings.Join(digit.FindAllString(value, -1), "")
	case "date_compact", "time_compact":
		value = strings.NewReplacer("-", "", ":", "", "T", "", "Z", "", " ", "").Replace(value)
	default:
		return "", setting("%s: the change %q is not known", f.Theirs, f.Change)
	}
	if f.Length > 0 {
		if r := []rune(value); len(r) > f.Length {
			// A cut number is another account, and a cut amount another sum.
			if f.Ours != "note" && f.Ours != "from_name" && f.Ours != "to_name" {
				return "", setting("%s: %s is longer than %d signs and may not be cut", f.Theirs, f.Ours, f.Length)
			}
			value = string(r[:f.Length])
		}
	}
	return value, nil
}

// filled gives the fields that have a value. A field of ours without one is
// left out, because partners read an empty field as a value.
func filled(fields []inside.PartnerField, values Values) ([]pair, error) {
	list := []pair{}
	for _, f := range fields {
		value := values[f.Ours]
		if f.Fixed != nil {
			value = *f.Fixed
		}
		if value == "" {
			continue
		}
		value, err := changed(f, value)
		if err != nil {
			return nil, err
		}
		list = append(list, pair{f.Theirs, value})
	}
	return list, nil
}

var inPath = regexp.MustCompile(`\{([^{}]*)\}`)

// Build makes the message of one service.
func Build(kind string, s inside.PartnerService, values Values) (Message, error) {
	pairs, err := filled(s.Fields, values)
	if err != nil {
		return Message{}, err
	}
	if kind == ISO8583 {
		body, err := packCard(s.Method, pairs)
		return Message{Body: body}, err
	}
	m := Message{Method: s.Method}
	m.Path = inPath.ReplaceAllStringFunc(s.Path, func(name string) string {
		value := values[name[1:len(name)-1]]
		if value == "" {
			err = setting("the path needs %s, which this payment does not have", name)
		}
		// A name of a client must not lead to another address.
		return url.PathEscape(value)
	})
	if err != nil {
		return Message{}, err
	}
	if kind == FILES {
		if Leaves(s.Service) {
			m.Body, err = writeFile(pairs)
		}
		return m, err
	}
	if s.Method == "GET" {
		query := url.Values{}
		for _, p := range pairs {
			query.Add(p.place, p.value)
		}
		if len(query) > 0 {
			sign := "?"
			if strings.Contains(m.Path, "?") {
				sign = "&"
			}
			m.Path += sign + query.Encode()
		}
		return m, nil
	}
	switch kind {
	case JSON:
		m.Type = "application/json"
		m.Body, err = writeJSON(pairs)
	case XML, ISO20022:
		m.Type = "application/xml"
		m.Body, err = writeXML(pairs)
	default:
		err = ErrKind
	}
	return m, err
}

// Read finds the result in an answer. Only a code that the settings name has a
// meaning. Everything else stays unknown.
func Read(kind string, s inside.PartnerService, body []byte) Answer {
	a := Answer{Result: inside.ResultUnknown, Found: map[string]string{}}
	var look func(place string) (string, bool)
	var err error
	switch kind {
	case JSON:
		look, err = readJSON(body)
	case XML, ISO20022:
		look, err = readXML(body)
	case ISO8583:
		look, err = readCard(body)
	case FILES:
		look, err = readFile(body)
	default:
		err = ErrKind
	}
	if err != nil {
		return a
	}
	for _, r := range s.Reads {
		if value, there := look(r.Theirs); there {
			a.Found[r.What] = strings.TrimSpace(value)
		}
	}
	a.Code = a.Found["code"]
	for _, x := range s.Answers {
		if a.Code != "" && x.Theirs == a.Code {
			a.Result, a.Why = x.Result, x.Why
		}
	}
	return a
}
