package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/httpapi"
)

func (b books) number(w numbers.Want) (number string, err error) {
	if w.Record == uuid.Nil {
		w.Record = uuid.Must(uuid.NewV7())
	}
	err = b.book(func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		number, err = numbers.Give(ctx, tx, c, w)
		return err
	})
	return number, err
}

func (b books) wants(w numbers.Want, expected string) {
	b.t.Helper()
	if got, err := b.number(w); err != nil || got != expected {
		b.t.Errorf("%s got %s (%v), expected %s", w.Kind, got, err, expected)
	}
}

func codeOf(err error) string {
	var p httpapi.Problem
	errors.As(err, &p)
	return p.Code
}

// format gives the form of the newest format of a kind, ready to change.
func (s tester) format(kind string) object {
	s.t.Helper()
	return with(s.read("/number-formats/" + kind)["formats"].([]any)[0].(object)["format"].(object), object{})
}

func TestAccountNumbers(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-23")
	b := books{tester: s}
	east := s.office("District East", "DE", "District", s.top()) // the head office has code 1, this one 2
	bole := uuid.MustParse(s.office("Bole", "BL", "Branch", east))
	piassa := uuid.MustParse(s.office("Piassa", "PI", "Branch", east))
	if got := fmt.Sprint(s.read("/offices/" + bole.String() + "/number-codes")["codes"]); got != "[3]" {
		t.Errorf("codes of Bole: %s", got)
	}

	savings := numbers.Want{Kind: coreapi.NumberSavings, Office: bole, Product: 1, Record: uuid.Must(uuid.NewV7())}
	b.wants(savings, "0003010000010")
	other := savings
	other.Record = uuid.Nil
	b.wants(other, "0003010000028")
	b.wants(numbers.Want{Kind: coreapi.NumberSavings, Office: bole, Product: 2}, "0003020000018")
	b.wants(numbers.Want{Kind: coreapi.NumberSavings, Office: piassa, Product: 1}, "0004010000018")
	// A loan product never has the number of a savings account.
	b.wants(numbers.Want{Kind: coreapi.NumberLoan, Office: bole, Product: 1}, "0003010000036")
	b.wants(numbers.Want{Kind: coreapi.NumberClient, Office: bole}, "000000001")
	b.wants(numbers.Want{Kind: coreapi.NumberCompany, Office: bole}, "CO00000001")
	b.wants(numbers.Want{Kind: coreapi.NumberReceipt, Office: bole}, "000323122600001")
	b.wants(numbers.Want{Kind: coreapi.NumberReceipt, Office: bole}, "000323122600002")
	if n, err := b.number(numbers.Want{Kind: coreapi.NumberVirtual, Company: 12}); err != nil || !strings.HasPrefix(n, "90000001200001") {
		t.Errorf("virtual: %s %v", n, err)
	}
	if _, err := b.number(numbers.Want{Kind: coreapi.NumberSavings, Office: bole}); err == nil {
		t.Error("a number without the code of its product")
	}

	// A new format counts for new accounts only, from its day.
	form := with(s.format("savings"), object{"length": 12, "running": "office", "groups": []int{4, 4, 4}, "starts_on": "2026-12-24",
		"parts": []object{{"kind": "office", "length": 4}, {"kind": "running", "length": 7}, {"kind": "check", "length": 1}}})
	for expected, change := range map[string]object{
		"parts_do_not_add_up": {"length": 13},
		"too_little_room":     {"planned": 10_000_000},
		"date_passed":         {"starts_on": "2026-12-22"},
		"changed_meanwhile":   {"version": 0},
	} {
		s.put("/number-formats/savings", with(form, change), expected)
	}
	s.put("/number-formats/savings", form, "")
	s.put("/number-formats/savings", form, "changed_meanwhile")
	s.put("/number-formats/nothing", form, "not_found")
	b.wants(account1(bole), "0003010000044")
	row := s.read("/number-formats/savings")["row"].(object)
	if row["planned"] == nil || fmt.Sprint(row["now"].(object)["format"].(object)["length"]) != "13" {
		t.Errorf("before its day: %v", row)
	}
	s.moveBusinessDate("2026-12-24")
	b.wants(account1(bole), "000300000015")
	b.wants(account1(piassa), "000400000014")

	// The old number still finds the account, also one from another system.
	if err := b.book(func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return oldNumber(ctx, tx, c, coreapi.NumberSavings, savings.Record, "BL-100 442")
	}); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"0003 01 000001 0", "bl100442"} {
		found, err := numbers.Find(ctx, s.copy.db.App, text)
		if err != nil || len(found) != 1 || found[0].Record != savings.Record {
			t.Errorf("%s finds %v %v", text, found, err)
		}
	}
	// An old number that looks like the next new one: the new one steps over it.
	if err := b.book(func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return oldNumber(ctx, tx, c, coreapi.NumberSavings, uuid.Must(uuid.NewV7()), "000300000023")
	}); err != nil {
		t.Fatal(err)
	}
	b.wants(account1(bole), "000300000031")
	if err := b.book(func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return oldNumber(ctx, tx, c, coreapi.NumberLoan, uuid.Must(uuid.NewV7()), "000300000031")
	}); codeOf(err) != "number_used" {
		t.Errorf("a number twice: %v", err)
	}

	for text, expected := range map[string]string{
		"0003 0000 0015": "right true", "0003010000010": "right true", "0003010000994": "right false", "000300000014": "check false", "00030000001": "length false",
		"00030000001A": "characters false", "099900000011": "part false", "BL100442": "old true",
	} {
		a := s.read("/number-formats/savings/try?number=" + strings.ReplaceAll(text, " ", "%20"))
		if got := fmt.Sprint(a["result"], " ", a["known"]); got != expected {
			t.Errorf("%s is %s, expected %s", text, got, expected)
		}
	}
}

func oldNumber(ctx context.Context, tx pgx.Tx, c change.Record, kind coreapi.NumberKind, record uuid.UUID, number string) error {
	list, err := numbers.AddOld(ctx, tx, c, false, []numbers.Before{{Kind: kind, Record: record, Number: number}})
	if err == nil {
		err = list[0]
	}
	return err
}

func account1(office uuid.UUID) numbers.Want {
	return numbers.Want{Kind: coreapi.NumberSavings, Office: office, Product: 1}
}

// When all numbers of an office are used, it gets its next code by itself.
func TestNumbersRunOut(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-23")
	b := books{tester: s}
	bole := uuid.MustParse(s.office("Bole", "BL", "District", s.top()))
	form := with(s.format("savings"), object{"length": 8, "groups": []int{8}, "planned": 5, "warn": 4, "first": 4,
		"parts": []object{{"kind": "office", "length": 4}, {"kind": "product", "length": 2}, {"kind": "running", "length": 1}, {"kind": "check", "length": 1}}})
	s.put("/number-formats/savings", form, "")
	var got []string
	for range 7 {
		n, err := b.number(account1(bole))
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, n[:7])
	}
	if expected := "[0002014 0002015 0002016 0002017 0002018 0002019 0003014]"; fmt.Sprint(got) != expected {
		t.Errorf("%v, expected %s", got, expected)
	}
	room := s.read("/number-formats/savings")["row"].(object)["room"].(object)
	if fmt.Sprint(room["left"]) != "0" || room["few"] != true || room["office"].(object)["name"] != "Bole" {
		t.Errorf("room: %v", room)
	}
	codes := "/offices/" + bole.String() + "/number-codes"
	s.does(codes, object{"code": 1}, "office_code_used")
	s.does(codes, object{"code": 10000}, "office_code_long")
	s.does(codes, object{"code": 70}, "")
	s.does(codes, object{}, "")
	if got := fmt.Sprint(s.read(codes)["codes"]); got != "[2 3 70 71]" {
		t.Errorf("codes: %s", got)
	}
	// Many in one go: they take what is left of one code and go on with the next.
	want, many := account1(bole), []numbers.Want{}
	for range 8 {
		want.Record = uuid.Must(uuid.NewV7())
		many = append(many, want)
	}
	if err := b.book(func(ctx context.Context, tx pgx.Tx, c change.Record) (err error) {
		got, err = numbers.GiveMany(ctx, tx, c, many)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for n := range got {
		got[n] = got[n][:7]
	}
	if expected := "[0003015 0003016 0003017 0003018 0003019 0070014 0070015 0070016]"; fmt.Sprint(got) != expected {
		t.Errorf("%v, expected %s", got, expected)
	}
	// The product needs a longer part than the format has.
	if _, err := b.number(numbers.Want{Kind: coreapi.NumberSavings, Office: bole, Product: 100}); err == nil {
		t.Error("a product code that does not fit")
	}
}

func TestTheDatabaseKeepsTheNumbers(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-23")
	b := books{tester: s}
	bole := uuid.MustParse(s.office("Bole", "BL", "District", s.top()))
	if _, err := b.number(account1(bole)); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`DELETE FROM numbers.given`, `UPDATE numbers.given SET record_id = uuidv7()`, `UPDATE numbers.office_code SET code = 9`, `DELETE FROM numbers.office_code`,
		`UPDATE numbers.format SET starts_on = '2020-01-01'`, `UPDATE numbers.counter SET last = 1`, `DELETE FROM numbers.counter`,
	} {
		if _, err := s.copy.db.App.Exec(ctx, sql); err == nil {
			t.Errorf("allowed: %s", sql)
		}
	}
	for _, sql := range []string{`DELETE FROM numbers.given`, `TRUNCATE numbers.given`, `UPDATE numbers.counter SET last = last`} {
		if _, err := s.copy.db.Owner.Exec(ctx, sql); err == nil {
			t.Errorf("allowed for the owner: %s", sql)
		}
	}

	// Many accounts at the same moment, in one office: no number twice, none
	// left out.
	var mu sync.Mutex
	var all []string
	var work sync.WaitGroup
	for range 8 {
		work.Go(func() {
			for range 25 {
				n, err := b.number(account1(bole))
				if err != nil {
					t.Error(err)
				}
				mu.Lock()
				all = append(all, n[:12])
				mu.Unlock()
			}
		})
	}
	work.Wait()
	slices.Sort(all)
	if len(slices.Compact(slices.Clone(all))) != 200 || all[199] != "000201000201" {
		t.Errorf("%d numbers, the last is %s", len(all), all[len(all)-1])
	}
}
