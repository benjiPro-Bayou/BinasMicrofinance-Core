package app

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

// anew gives a setting a new version that counts from today on.
func (s tester) anew(path, id, name string, content, sample object, expected string) {
	s.t.Helper()
	form := object{"name": name, "status": "active", "content": content, "version": s.read(path + "/" + id)["versions"].([]any)[0].(object)["version"]}
	if sample != nil {
		result, _ := s.try(path, content, sample, "", id)
		form["tested"] = object{"sample": sample, "result": result}
	}
	s.put(path+"/"+id, form, expected)
}

// joins makes one record out of two.
func (s tester) joins(goes, stays string) {
	s.t.Helper()
	s.does("/clients/"+goes+"/merge", object{"version": s.version(goes), "into": stays, "reason": "Registered twice"}, "")
}

func TestCollateral(t *testing.T) {
	t.Parallel()
	s, bole := withStaff(t, "2026-12-24")
	officer, manager, _ := s.staffOf(bole, "bole")
	stranger, _, _ := s.staffOf(s.office("Piassa", "PI", "Branch", s.top()), "piassa")
	people := s.people(bole, "Almaz", "Tigist")
	almaz, tigist := people[0].(string), people[1].(string)

	gold := object{"quality": "21 carat", "unit": "gram", "currency": "ETB", "price": "9200", "share": "80"}
	sample := object{"quantity": "10"}
	types := "/risk-rules/collateral_type"
	metal := s.add(types, "Gold", gold, sample)
	machine := s.add(types, "Equipment", object{"quality": "Used", "unit": "piece", "currency": "ETB", "price": "18000", "share": "60"}, sample)
	if list := officer.items("/collateral-types"); texts(list, "name") != "Equipment, Gold" || texts(list, "unit") != "piece, gram" || texts(list, "price") != "18000, 9200" {
		t.Errorf("the types: %v", list)
	}

	at := "/clients/" + almaz + "/collateral"
	item := func(typ, name, quantity string, more object) object {
		return with(object{"version": 0, "type_id": typ, "name": name, "quantity": quantity, "files": []any{}, "status": "here"}, more)
	}
	// What cannot be.
	for expected, x := range map[string]object{
		"item_not_active":   item(newID(), "Gold", "1", nil),
		"field_wrong":       item(metal, "Gold", "0", nil),
		"too_many_decimals": item(metal, "Gold", "1", object{"valued_at": "10.005", "valued_on": "2026-12-01"}),
		"field_missing":     item(metal, "Gold", "1", object{"valued_at": "10"}),
		"date_wrong":        item(metal, "Gold", "1", object{"valued_at": "10", "valued_on": "2026-12-25"}),
		"status_wrong":      item(metal, "Gold", "1", object{"status": "gone", "reason": "Sold"}),
		"file_missing":      item(metal, "Gold", "1", object{"files": []any{newID()}}),
	} {
		officer.put(at+"/"+newID(), x, expected)
	}
	for field, x := range map[string]object{
		"valued_at":   {"valued_on": "2026-12-01"},
		"value_until": {"valued_at": "10", "valued_on": "2026-12-01", "value_until": "2026-11-30"},
		"insurance":   {"insured_until": "2027-12-01"},
		"name":        {"name": " "},
	} {
		if status, a := officer.sendOnly("PUT", at+"/"+newID(), item(metal, "Gold", "1", x), uuid.Must(uuid.NewV7())); status != 422 || a["field"] != field {
			t.Errorf("%s: %d %v", field, status, a)
		}
	}

	// The officer asks and the manager says yes.
	photo := officer.upload("machines.png", picture(), "")
	machines, chain := newID(), newID()
	asked := officer.waits("PUT", at+"/"+machines, item(machine, "Sewing machines", "2", object{"files": []any{photo}, "insurance": "Company 7, number 12", "insured_until": "2027-06-30"}))
	if list := officer.read(at); list["waits"].(object)["request_id"] != asked || len(list["items"].([]any)) != 0 || officer.client(almaz)["waits"].(object)["request_id"] != asked {
		t.Errorf("while it waits: %v", list)
	}
	lines := words(manager.read("/requests/" + asked)["lines"])
	for _, text := range []string{"Almaz Of Almaz", "Sewing machines", "Equipment", "2 piece", "ETB 36000.00", "ETB 21600.00", "machines.png"} {
		if !strings.Contains(lines, text) {
			t.Errorf("who decides does not read %q: %s", text, lines)
		}
	}
	manager.says(asked, "approve", "", 200, "approved")
	officer.put(at+"/"+chain, item(metal, "Gold chain", "2.5", nil), "")
	list := officer.read(at)
	first := list["items"].([]any)[0].(object)
	if texts(list["items"], "name") != "Sewing machines, Gold chain" || texts(list["items"], "value") != "36000.00, 23000.00" || texts(list["items"], "lending") != "21600.00, 18400.00" ||
		words(list["totals"]) != "[map[currency:ETB lending:40000.00 value:59000.00]]" || texts(first["files"], "name") != "machines.png" || words(first["added_on"], first["insured_until"]) != "2026-12-24 2027-06-30" {
		t.Errorf("what Almaz has: %v", list)
	}
	if code, _ := officer.file("GET", "/clients/"+almaz+"/files/"+photo, ""); code != 200 {
		t.Errorf("the photo of the machines: %d", code)
	}
	stranger.ask("GET", at, nil, "outside_office")
	stranger.put(at+"/"+newID(), item(metal, "Gold", "1", nil), "outside_office")
	officer.put("/clients/"+tigist+"/collateral/"+chain, with(item(metal, "Gold chain", "2.5", nil), object{"version": 1}), "not_found")

	// A new price counts for everybody at once, but not for what somebody
	// valued. The unit stays, because the quantities are in it.
	officer.put(at+"/"+machines, item(machine, "Sewing machines", "2", object{"version": 1, "files": []any{photo}, "valued_at": "30000", "valued_on": "2026-12-01", "value_until": "2026-12-23"}), "")
	s.anew(types, metal, "Gold", with(gold, object{"price": "10000"}), sample, "")
	s.anew(types, metal, "Gold", with(gold, object{"unit": "piece"}), sample, "stays")
	list = officer.read(at)
	first = list["items"].([]any)[0].(object)
	if texts(list["items"], "value") != "30000.00, 25000.00" || words(first["valued_at"], first["valued_on"], first["value_over"], first["insurance"], first["version"]) != "30000.00 2026-12-01 true <nil> 2" {
		t.Errorf("after the new price: %v", list)
	}
	// A closed type counts for what is there, and for nothing new.
	closed := object{"name": "Gold", "status": "closed", "content": with(gold, object{"price": "10000"}), "version": 2}
	s.put(types+"/"+metal, closed, "")
	officer.put(at+"/"+newID(), item(metal, "Gold ring", "1", nil), "item_not_active")
	officer.put(at+"/"+chain, item(metal, "Gold chain", "2", object{"version": 1}), "")
	officer.put(at+"/"+chain, item(metal, "Gold chain", "3", object{"version": 1}), "changed_meanwhile")

	// It is gone, but everybody can see that it was there.
	officer.put(at+"/"+chain, item(metal, "Gold chain", "2", object{"version": 2, "status": "gone"}), "field_missing")
	officer.put(at+"/"+chain, item(metal, "Gold chain", "2", object{"version": 2, "status": "gone", "reason": "Sold"}), "")
	if list = officer.read(at); words(list["totals"]) != "[map[currency:ETB lending:18000.00 value:30000.00]]" || texts(list["items"], "status") != "here, gone" || texts(list["items"], "reason") != "<nil>, Sold" {
		t.Errorf("after the chain was sold: %v", list)
	}

	// It goes along when two records are joined.
	s.joins(almaz, tigist)
	if list = officer.read("/clients/" + tigist + "/collateral"); texts(list["items"], "name") != "Sewing machines, Gold chain" {
		t.Errorf("after two records were joined: %v", list)
	}
	officer.put(at+"/"+newID(), item(machine, "Table", "1", nil), "client_merged")
}

func TestSurveys(t *testing.T) {
	t.Parallel()
	s, bole := withStaff(t, "2026-12-24")
	officer, _, _ := s.staffOf(bole, "bole")
	people := s.people(bole, "Almaz", "Tigist")
	almaz, tigist := people[0].(string), people[1].(string)

	question := func(text string, answers ...any) object {
		list := []any{}
		for n := 0; n < len(answers); n += 2 {
			list = append(list, object{"answer": answers[n], "score": answers[n+1]})
		}
		return object{"question": text, "answers": list}
	}
	card := object{"key": "poverty", "country": "Ethiopia", "description": "Ask at home",
		"questions": []any{question("How many people live in the home?", "1 to 2", 30, "3 to 5", 20, "6 or more", 0), question("What fuel do you cook with?", "Electricity", 40, "Charcoal", 15, "Wood", -5)},
		"readings":  []any{object{"from": 0, "reading": "Poor"}, object{"from": 40, "reading": "Vulnerable"}, object{"from": 60, "reading": "Improving"}}}
	forms := "/forms/survey"
	s.put(forms+"/"+newID(), object{"name": "Card", "status": "active", "version": 0, "content": with(card, object{"readings": []any{object{"from": 5, "reading": "A"}, object{"from": 5, "reading": "B"}}})}, "order_wrong")
	survey := s.add(forms, "Poverty scorecard", card, nil)
	asks := officer.items("/surveys")
	if words(asks[0]) != "map[country:Ethiopia description:Ask at home id:"+survey+" name:Poverty scorecard questions:[map[answers:[1 to 2 3 to 5 6 or more] question:How many people live in the home?] map[answers:[Electricity Charcoal Wood] question:What fuel do you cook with?]] version:1]" {
		t.Errorf("the surveys: %v", asks)
	}

	at := "/clients/" + almaz + "/surveys"
	form := func(day string, answers ...any) object {
		return object{"survey_id": survey, "survey_version": 1, "taken_on": day, "answers": answers}
	}
	for expected, x := range map[string]object{
		"field_missing":     form("2026-12-20", 1),
		"not_in_list":       form("2026-12-20", 1, 3),
		"date_wrong":        form("2026-12-25", 1, 1),
		"item_not_active":   with(form("2026-12-20", 1, 1), object{"survey_id": newID()}),
		"changed_meanwhile": with(form("2026-12-20", 1, 1), object{"survey_version": 2}),
	} {
		officer.put(at+"/"+newID(), x, expected)
	}
	first, second := newID(), newID()
	officer.put(at+"/"+first, form("2026-02-04", 2, 2), "")
	officer.put(at+"/"+second, form("2026-12-20", 1, 0), "")
	officer.put(at+"/"+newID(), form("2026-12-20", 0, 0), "row_twice")
	officer.put(at+"/"+second, form("2026-12-21", 1, 0), "changed_meanwhile")
	list := officer.items(at)
	if texts(list, "name") != "Poverty scorecard, Poverty scorecard" || texts(list, "score") != "60, -5" || texts(list, "reading") != "Improving, <nil>" || texts(list, "taken_on") != "2026-12-20, 2026-02-04" || texts(list, "by") != "officer bole, officer bole" {
		t.Errorf("what Almaz answered: %v", list)
	}

	// Other questions later change nothing in what was answered.
	s.anew(forms, survey, "Poverty card", with(card, object{"questions": []any{question("Do all children go to school?", "Yes", 10, "No", 0)}}), nil, "")
	full := officer.read(at + "/" + second)
	if words(full["answers"]) != "[map[answer:3 to 5 question:How many people live in the home? score:20] map[answer:Electricity question:What fuel do you cook with? score:40]]" || words(full["survey"].(object)["score"], full["survey"].(object)["by"]) != "60 officer bole" {
		t.Errorf("the answers after new questions: %v", full)
	}
	officer.put(at+"/"+newID(), form("2026-12-24", 1, 0), "changed_meanwhile")

	// Wrong answers are crossed out and stay to be seen.
	officer.does(at+"/"+second+"/cross-out", object{"version": 1, "reason": " "}, "field_missing")
	officer.does(at+"/"+second+"/cross-out", object{"version": 2, "reason": "Another client"}, "changed_meanwhile")
	officer.does(at+"/"+second+"/cross-out", object{"version": 1, "reason": "Another client"}, "")
	officer.does(at+"/"+second+"/cross-out", object{"version": 2, "reason": "Again"}, "status_wrong")
	officer.does(at+"/"+newID()+"/cross-out", object{"version": 1, "reason": "Again"}, "not_found")
	if list = officer.items(at); texts(list, "crossed_out") != "Another client, <nil>" {
		t.Errorf("after it was crossed out: %v", list)
	}
	events := words(officer.items("/clients/" + almaz + "/history"))
	for _, text := range []string{"Cross out answers that are wrong", "What fuel do you cook with? Electricity", "Improving"} {
		if !strings.Contains(events, text) {
			t.Errorf("the history does not tell %q: %s", text, events)
		}
	}

	s.joins(almaz, tigist)
	if list = officer.items("/clients/" + tigist + "/surveys"); len(list) != 2 {
		t.Errorf("after two records were joined: %v", list)
	}
}
