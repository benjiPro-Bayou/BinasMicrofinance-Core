package numbers

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
)

// values is what the parts of one number say.
type values struct {
	office, product, company int
	country, currency        string
	date                     day.Date
	running                  int64
}

// mayHold names the parts that make sense for a kind of number.
var mayHold = map[coreapi.NumberKind][]coreapi.NumberPartKind{
	coreapi.NumberSavings: accountParts,
	coreapi.NumberLoan:    accountParts,
	coreapi.NumberShare:   accountParts,
	coreapi.NumberClient:  clientParts,
	coreapi.NumberCompany: clientParts,
	coreapi.NumberVirtual: {coreapi.PartCompany, coreapi.PartRunning, coreapi.PartCheck, coreapi.PartFixed},
	coreapi.NumberReceipt: {coreapi.PartOffice, coreapi.PartDate, coreapi.PartRunning, coreapi.PartCheck, coreapi.PartFixed},
}

var (
	accountParts = []coreapi.NumberPartKind{coreapi.PartOffice, coreapi.PartProduct, coreapi.PartRunning, coreapi.PartCheck, coreapi.PartFixed, coreapi.PartCurrency, coreapi.PartCountry, coreapi.PartYear}
	clientParts  = []coreapi.NumberPartKind{coreapi.PartOffice, coreapi.PartRunning, coreapi.PartCheck, coreapi.PartFixed, coreapi.PartCountry, coreapi.PartYear}
)

// needs says which parts must be there, so that a running number that starts
// again never makes the same number twice.
var needs = map[coreapi.NumberFormatInputRunning][]coreapi.NumberPartKind{
	coreapi.RunningNever:         nil,
	coreapi.RunningOffice:        {coreapi.PartOffice},
	coreapi.RunningOfficeProduct: {coreapi.PartOffice, coreapi.PartProduct},
	coreapi.RunningOfficeDay:     {coreapi.PartOffice, coreapi.PartDate},
	coreapi.RunningCompany:       {coreapi.PartCompany},
}

var (
	onlyDigits  = regexp.MustCompile(`^[0-9]+$`)
	onlyCapital = regexp.MustCompile(`^[0-9A-Z]+$`)
)

func power(length int) int64 {
	n := int64(1)
	for range length {
		n *= 10
	}
	return n
}

func partLength(f coreapi.NumberFormatInput, kind coreapi.NumberPartKind) int {
	for _, p := range f.Parts {
		if p.Kind == kind {
			return p.Length
		}
	}
	return 0
}

// largest is the last running number that fits.
func largest(f coreapi.NumberFormatInput) int64 {
	return power(partLength(f, coreapi.PartRunning)) - 1
}

// sound checks a format before it is saved. highest is the highest code that
// an office has.
func sound(kind coreapi.NumberKind, f coreapi.NumberFormatInput, highest int) error {
	wrong := func(field, code, message string, args ...any) error {
		return httpapi.Wrong(field, code, fmt.Sprintf(message, args...))
	}
	sum, seen := 0, map[coreapi.NumberPartKind]int{}
	for _, p := range f.Parts {
		sum += p.Length
		seen[p.Kind]++
		if !slices.Contains(mayHold[kind], p.Kind) {
			return wrong("parts", "part_not_for_kind", "the part %s does not belong in this kind of number", p.Kind)
		}
		if seen[p.Kind] > 1 && p.Kind != coreapi.PartFixed {
			return wrong("parts", "part_twice", "the part %s is there twice", p.Kind)
		}
		allowed := []int(nil)
		switch p.Kind {
		case coreapi.PartFixed:
			if p.Text == nil || len(*p.Text) != p.Length || !onlyCapital.MatchString(*p.Text) {
				return wrong("parts", "fixed_text", "a fixed text has digits and capital letters, as many as its length")
			}
			if f.Characters == coreapi.NumberDigits && !onlyDigits.MatchString(*p.Text) {
				return wrong("parts", "digits_only", "this number has digits only, so the fixed text has too")
			}
		case coreapi.PartRunning:
			if p.Length > 12 {
				return wrong("parts", "part_length", "a running number has at most 12 digits")
			}
		case coreapi.PartOffice, coreapi.PartProduct, coreapi.PartCompany:
			if p.Length > 8 {
				return wrong("parts", "part_length", "a code has at most 8 digits")
			}
		case coreapi.PartCurrency, coreapi.PartCountry:
			if f.Characters == coreapi.NumberDigits {
				return wrong("parts", "digits_only", "a currency or a country has letters, and this number has digits only")
			}
			allowed = []int{3}
			if p.Kind == coreapi.PartCountry {
				allowed = []int{2}
			}
		case coreapi.PartYear:
			allowed = []int{2, 4}
		case coreapi.PartDate:
			allowed = []int{6, 8}
		case coreapi.PartCheck:
			switch f.Check {
			case coreapi.CheckLuhn:
				allowed = []int{1}
			case coreapi.CheckMod97:
				allowed = []int{2}
			}
		}
		if allowed != nil && !slices.Contains(allowed, p.Length) {
			return wrong("parts", "part_length", "the part %s has %d signs", p.Kind, allowed[0])
		}
		if p.Kind != coreapi.PartFixed && p.Text != nil {
			return wrong("parts", "fixed_text", "only a fixed text has a text")
		}
	}
	if sum != f.Length {
		return wrong("length", "parts_do_not_add_up", "the parts add up to %d, not to %d", sum, f.Length)
	}
	if seen[coreapi.PartRunning] == 0 {
		return wrong("parts", "no_running", "a number needs a running number")
	}
	if (seen[coreapi.PartCheck] == 1) != (f.Check != coreapi.CheckNone) {
		return wrong("check", "check_part", "a check digit needs its part, and the part needs its method")
	}
	if f.Check == coreapi.CheckLuhn && f.Characters != coreapi.NumberDigits {
		return wrong("check", "luhn_digits", "Luhn works with digits only; take mod 97 for letters")
	}
	if kind == coreapi.NumberReceipt && f.Running != coreapi.RunningOfficeDay {
		return wrong("running", "receipt_running", "the running number of a receipt starts again each day in each office")
	}
	for _, p := range needs[f.Running] {
		if seen[p] == 0 {
			return wrong("running", "running_needs_part", "the running number can only start again when the part %s is in the number", p)
		}
	}
	shown := 0
	for _, g := range f.Groups {
		shown += g
	}
	if shown != f.Length {
		return wrong("groups", "groups_do_not_add_up", "the groups add up to %d, not to %d", shown, f.Length)
	}
	room := largest(f) - f.First + 1
	if room < f.Planned {
		return wrong("planned", "too_little_room", "there is room for %d numbers, and %d are planned", max(room, 0), f.Planned)
	}
	if f.Warn >= room {
		return wrong("warn", "warn_too_early", "the warning must come before all numbers are used")
	}
	if seen[coreapi.PartOffice] > 0 && int64(highest) >= power(partLength(f, coreapi.PartOffice)) {
		return wrong("parts", "office_part_short", "the office part is too short: an office has the code %d", highest)
	}
	return nil
}

var errPart = errors.New("a part of the number has no value or does not fit")

// write makes the number.
func write(f coreapi.NumberFormatInput, v values) (string, error) {
	pieces, at := make([]string, len(f.Parts)), -1
	for n, p := range f.Parts {
		count := func(value int64) error {
			if value < 1 || value >= power(p.Length) {
				return fmt.Errorf("%w: %s %d", errPart, p.Kind, value)
			}
			pieces[n] = fmt.Sprintf("%0*d", p.Length, value)
			return nil
		}
		var err error
		switch p.Kind {
		case coreapi.PartOffice:
			err = count(int64(v.office))
		case coreapi.PartProduct:
			err = count(int64(v.product))
		case coreapi.PartCompany:
			err = count(int64(v.company))
		case coreapi.PartRunning:
			err = count(v.running)
		case coreapi.PartFixed:
			pieces[n] = *p.Text
		case coreapi.PartCurrency:
			pieces[n] = v.currency
		case coreapi.PartCountry:
			pieces[n] = v.country
		case coreapi.PartYear:
			pieces[n] = v.date.String()[4-p.Length : 4]
		case coreapi.PartDate: // as people write it: day, month, year
			d := v.date.String()
			pieces[n] = d[8:10] + d[5:7] + d[8-p.Length:4]
		case coreapi.PartCheck:
			at = n
		}
		if err != nil {
			return "", err
		}
		if n != at && len(pieces[n]) != p.Length {
			return "", fmt.Errorf("%w: %s", errPart, p.Kind)
		}
	}
	if at >= 0 {
		pieces[at] = checkDigits(f.Check, strings.Join(pieces, ""))
	}
	return strings.Join(pieces, ""), nil
}

// checkDigits works out the check for all other signs of a number.
func checkDigits(method coreapi.NumberFormatInputCheck, rest string) string {
	if method == coreapi.CheckMod97 { // ISO 7064, as in an IBAN
		return fmt.Sprintf("%02d", 98-mod97(rest+"00"))
	}
	sum := 0
	for n := range len(rest) {
		d := int(rest[len(rest)-1-n] - '0')
		if n%2 == 0 {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return strconv.Itoa((10 - sum%10) % 10)
}

func mod97(text string) int {
	left := 0
	for _, r := range text {
		if r >= 'A' {
			left = (left*100 + int(r-'A') + 10) % 97
		} else {
			left = (left*10 + int(r-'0')) % 97
		}
	}
	return left
}

// clean takes away what people type between the digits.
func clean(number string) string {
	return strings.ToUpper(strings.Map(func(r rune) rune {
		if strings.ContainsRune(" -./\u00a0", r) {
			return -1
		}
		return r
	}, number))
}

// try looks at a clean number. It also gives the code of the office in it.
func try(f coreapi.NumberFormatInput, number string) (coreapi.NumberTriedResult, int) {
	if len(number) != f.Length {
		return coreapi.TriedLength, 0
	}
	if !onlyCapital.MatchString(number) || f.Characters == coreapi.NumberDigits && !onlyDigits.MatchString(number) {
		return coreapi.TriedCharacters, 0
	}
	at, office, rest, check, result := 0, 0, "", "", coreapi.TriedRight
	for _, p := range f.Parts {
		piece := number[at : at+p.Length]
		at += p.Length
		if p.Kind == coreapi.PartCheck {
			check = piece
			continue
		}
		rest += piece
		switch p.Kind {
		case coreapi.PartFixed:
			if piece != *p.Text {
				result = coreapi.TriedPart
			}
		case coreapi.PartCurrency, coreapi.PartCountry:
			if strings.ContainsAny(piece, "0123456789") {
				result = coreapi.TriedPart
			}
		default:
			value, err := strconv.ParseInt(piece, 10, 64)
			if err != nil {
				return coreapi.TriedCharacters, 0
			}
			if value == 0 {
				result = coreapi.TriedPart
			}
			if p.Kind == coreapi.PartOffice {
				office = int(value)
			}
		}
	}
	if f.Check != coreapi.CheckNone && checkDigits(f.Check, rest) != check {
		return coreapi.TriedCheck, office
	}
	return result, office
}

// show writes a number in its groups.
func show(f coreapi.NumberFormatInput, number string) string {
	var groups []string
	for _, g := range f.Groups {
		if g > len(number) {
			break
		}
		groups, number = append(groups, number[:g]), number[g:]
	}
	if number != "" {
		groups = append(groups, number)
	}
	return strings.Join(groups, " ")
}

// hide covers the digits that not everybody needs to see.
func hide(f coreapi.NumberFormatInput, number string) string {
	from, to := 0, 0
	switch f.Hide {
	case coreapi.HideMiddle:
		from = max((len(number)-4)/2, 0)
		to = min(from+4, len(number))
	case coreapi.HideAllButLast:
		to = max(len(number)-4, 0)
	}
	return show(f, number[:from]+strings.Repeat("*", to-from)+number[to:])
}
