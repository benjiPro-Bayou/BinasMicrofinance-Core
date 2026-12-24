package numbers

import (
	"errors"
	"testing"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
)

func parts(list ...any) (out []coreapi.NumberPart) {
	for n := 0; n < len(list); n += 2 {
		p := coreapi.NumberPart{Kind: list[n].(coreapi.NumberPartKind)}
		if text, fixed := list[n+1].(string); fixed {
			p.Text, p.Length = &text, len(text)
		} else {
			p.Length = list[n+1].(int)
		}
		out = append(out, p)
	}
	return out
}

func savings(office, product, running int) coreapi.NumberFormatInput {
	return coreapi.NumberFormatInput{Length: office + product + running + 1, Characters: coreapi.NumberDigits, Running: coreapi.RunningOfficeProduct, First: 1, Check: coreapi.CheckLuhn,
		Parts:  parts(coreapi.PartOffice, office, coreapi.PartProduct, product, coreapi.PartRunning, running, coreapi.PartCheck, 1),
		Groups: []int{office, product, running, 1}, Hide: coreapi.HideMiddle, Planned: 1000, Warn: 100}
}

func TestWritingNumbers(t *testing.T) {
	date, _ := day.Parse("2026-12-23")
	letters := coreapi.NumberFormatInput{Characters: coreapi.NumberLetters, Check: coreapi.CheckMod97, Groups: []int{4, 4, 4, 4, 4}, Hide: coreapi.HideAllButLast,
		Parts: parts(coreapi.PartCountry, 2, coreapi.PartCheck, 2, coreapi.PartFixed, "BINA", coreapi.PartYear, 4, coreapi.PartRunning, 8)}
	receipt := coreapi.NumberFormatInput{Characters: coreapi.NumberDigits, Check: coreapi.CheckNone, Groups: []int{15}, Hide: coreapi.HideNothing,
		Parts: parts(coreapi.PartOffice, 4, coreapi.PartDate, 6, coreapi.PartRunning, 5)}
	for _, x := range []struct {
		f            coreapi.NumberFormatInput
		running      int64
		number, seen string
	}{
		{savings(3, 2, 7), 812, "0010100008126", "001 0* ***0812 6"}, // the example of criterion A21.2
		{savings(4, 2, 6), 812, "0001010008124", "0001 ** **0812 4"},
		{receipt, 412, "000123122600412", "000123122600412"},
		{letters, 7, "", ""},
	} {
		number, err := write(x.f, values{office: 1, product: 1, country: "ET", date: date, running: x.running})
		if err != nil {
			t.Fatal(err)
		}
		x.f.Length = len(number)
		if x.number != "" && number != x.number {
			t.Errorf("%s, expected %s", number, x.number)
		}
		if got := hide(x.f, number); x.seen != "" && got != x.seen {
			t.Errorf("on the screen %s, expected %s", got, x.seen)
		}
		if x.f.Check == coreapi.CheckNone {
			continue
		}
		// Every single wrong sign is found.
		if got, _ := try(x.f, number); got != coreapi.TriedRight {
			t.Errorf("%s is %s", number, got)
		}
		for at := range number {
			for _, sign := range "0123456789ABCXYZ" {
				if byte(sign) == number[at] {
					continue
				}
				if got, _ := try(x.f, number[:at]+string(sign)+number[at+1:]); got == coreapi.TriedRight {
					t.Errorf("%s with %c at %d looks right", number, sign, at)
				}
			}
		}
	}
	if got := clean(" 0001-01 000812/4 "); got != "0001010008124" {
		t.Errorf("clean: %s", got)
	}
}

func TestSoundFormats(t *testing.T) {
	type format = coreapi.NumberFormatInput
	for expected, change := range map[string]func(f *format){
		"":                     func(f *format) {},
		"parts_do_not_add_up":  func(f *format) { f.Length = 14 },
		"groups_do_not_add_up": func(f *format) { f.Groups = []int{4, 4} },
		"too_little_room":      func(f *format) { f.Planned = 1_000_000 },
		"warn_too_early":       func(f *format) { f.Warn = 999_999 },
		"office_part_short":    func(f *format) { *f = savings(2, 4, 6) },
		"part_twice":           func(f *format) { f.Parts[1].Kind = coreapi.PartOffice },
		"no_running":           func(f *format) { f.Parts = parts(coreapi.PartOffice, 4, coreapi.PartProduct, 8, coreapi.PartCheck, 1) },
		"check_part":           func(f *format) { f.Check = coreapi.CheckNone },
		"part_length":          func(f *format) { f.Check = coreapi.CheckMod97 },
		"luhn_digits":          func(f *format) { f.Characters = coreapi.NumberLetters },
		"digits_only":          func(f *format) { f.Parts[1] = parts(coreapi.PartFixed, "AB")[0] },
		"fixed_text":           func(f *format) { f.Parts[1] = parts(coreapi.PartFixed, "a-")[0] },
		"running_needs_part":   func(f *format) { f.Parts[1] = parts(coreapi.PartFixed, "01")[0] },
		"part_not_for_kind":    func(f *format) { f.Parts[1].Kind = coreapi.PartCompany },
	} {
		f := savings(4, 2, 6)
		change(&f)
		err := sound(coreapi.NumberSavings, f, 805)
		var p httpapi.Problem
		errors.As(err, &p)
		if p.Code != expected {
			t.Errorf("%q, expected %q (%v)", p.Code, expected, err)
		}
	}
	// With the counter for each office, two products of one office count on.
	f := savings(4, 2, 6)
	f.Running = coreapi.RunningOffice
	if err := sound(coreapi.NumberSavings, f, 1); err != nil {
		t.Error(err)
	}
}
