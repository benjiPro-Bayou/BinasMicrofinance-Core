package app

import (
	"testing"

	"binascore.local/backend/platform/config"
)

// Reports on clients show a branch only its own ones, also in the extra
// fields, in groups and in surveys.
func TestReportsOnClients(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true, func(c *config.Config) { withReports(t, c); keepFiles(t, &c.Institutions[0]) })
	testSenders(s)
	bole := s.branchForClients()
	piassa := s.office("Piassa", "PI", "Branch", s.top())
	officer, manager, employee := s.staffOf(bole, "bole")
	here := []any{}
	for _, name := range []string{"Marta", "Tigist", "Hanna"} {
		here = append(here, officer.registers(person(bole, name, "Of "+name, "09"+name4(name), object{"staff_id": employee})))
	}
	there := s.people(piassa, "Lemlem", "Yonas", "Dawit")
	selam, abay := s.group(bole, "Selam", here, nil), s.group(piassa, "Abay", there, nil)

	period := object{"from": "2026-12-01", "to": "2026-12-24"}
	s.expects("Active clients", object{}, "6")
	manager.expects("Active clients", object{}, "3")
	s.expects("Clients by office", object{}, "East district | Bole | 3 | 0 | 1 | 0\nPiassa | Piassa | 3 | 0 | 1 | 0\n- | - | 6 | 0 | 2 | 0")
	manager.expects("Clients by office", object{}, "East district | Bole | 3 | 0 | 1 | 0\n- | - | 3 | 0 | 1 | 0")
	s.expects("New clients by district", period, "East district | 3\nPiassa | 3\n- | 6")
	manager.expects("New clients", period, "2026-12-24 | Bole | 000000001 | Marta Of Marta | 1 | Selam Of bole\n2026-12-24 | Bole | 000000002 | Tigist Of Tigist | 1 | Selam Of bole\n"+
		"2026-12-24 | Bole | 000000003 | Hanna Of Hanna | 1 | Selam Of bole")
	s.expects("Clients of each officer", object{}, "Bole | Selam Of bole | 3 | 0 | 0\nPiassa | - | 3 | 0 | 0\n- | - | 6 | 0 | 0")

	came := func(list []any, how ...string) object {
		members := []any{}
		for n, h := range how {
			members = append(members, object{"id": list[n], "came": h})
		}
		return object{"version": 0, "members": members}
	}
	s.put("/groups/"+selam+"/meetings/2026-12-24", came(here, "present", "late", "absent"), "")
	s.put("/groups/"+abay+"/meetings/2026-12-24", came(there, "present", "present", "present"), "")
	s.expects("Attendance of groups", period, "Bole | 000000007 | Selam | 1 | 66.70 | 33.30\nPiassa | 000000008 | Abay | 1 | 100.00 | 0.00\n- | - | - | 2 | - | -")
	manager.expects("Attendance of groups", period, "Bole | 000000007 | Selam | 1 | 66.70 | 33.30\n- | - | - | 1 | - | -")

	// Reports that somebody makes, for the branch managers.
	marta, lemlem := here[0].(string), there[0].(string)
	house := s.add("/forms/data_table", "House", object{"belongs_to": "client", "client_kind": "all", "many": false, "columns": []object{{"name": "Rent", "type": "decimal"}}}, nil)
	survey := s.add("/forms/survey", "Card", object{"key": "card", "questions": []any{object{"question": "Rent or own?", "answers": []any{object{"answer": "Rent", "score": 3}, object{"answer": "Own", "score": 9}}}},
		"readings": []any{object{"from": 5, "reading": "Good"}}}, nil)
	for n, client := range []string{marta, lemlem} {
		s.put("/clients/"+client+"/extra-fields/"+house+"/"+client, object{"version": 0, "content": object{"c1": words(100 * (n + 1))}}, "")
		s.put("/clients/"+client+"/surveys/"+newID(), object{"survey_id": survey, "survey_version": 1, "taken_on": "2026-12-20", "answers": []any{1 - n}}, "")
	}
	for name, x := range map[string][3]string{
		"Fields": {`SELECT c.client AS "Client", x.field AS "Field", x.value AS "Value" FROM report.clients_extra_fields x JOIN report.clients_clients c ON c.client_id = x.client_id ORDER BY 1`,
			"Lemlem Of Lemlem | Rent | 200\nMarta Of Marta | Rent | 100", "Marta Of Marta | Rent | 100"},
		"Answers": {`SELECT c.client AS "Client", t.survey AS "Survey", t.score AS "Score", t.reading AS "Reading" FROM report.surveys_taken t JOIN report.clients_clients c ON c.client_id = t.client_id ORDER BY 1`,
			"Lemlem Of Lemlem | Card | 3 | -\nMarta Of Marta | Card | 9 | Good", "Marta Of Marta | Card | 9 | Good"},
		"Members": {`SELECT m.group_name AS "Group", c.client AS "Client", c.gender AS "Gender" FROM report.groups_members m JOIN report.clients_clients c ON c.client_id = m.member_id WHERE m.until_on IS NULL ORDER BY 1, 2`,
			"Abay | Dawit Of Dawit | Female\nAbay | Lemlem Of Lemlem | Female\nAbay | Yonas Of Yonas | Female\nSelam | Hanna Of Hanna | Female\nSelam | Marta Of Marta | Female\nSelam | Tigist Of Tigist | Female",
			"Selam | Hanna Of Hanna | Female\nSelam | Marta Of Marta | Female\nSelam | Tigist Of Tigist | Female"},
	} {
		s.put("/report-definitions/"+newID(), object{"version": 0, "name": name, "description": "A sample", "area": "clients", "kind": "table", "on_home": false, "dates": "none", "by_currency": false, "by_account": false,
			"by_staff": false, "totals": []string{}, "query": x[0], "roles": []any{s.role("Branch manager")["id"], s.role("Administrator")["id"]}, "status": "active"}, "")
		s.expects(name, object{}, x[1])
		manager.expects(name, object{}, x[2])
	}
	// What nobody may read in a report.
	for _, query := range []string{`SELECT name AS "Name" FROM clients.client`, `SELECT value AS "Value" FROM report.products_extra_values`, `SELECT client AS "Client" FROM clients.reported`} {
		s.ask("POST", "/report-tries", object{"name": "Try", "kind": "table", "totals": []string{}, "query": query, "choices": object{}}, "query_wrong")
	}
}

// Whom the institution reaches, by year and by office, and how a poverty score
// changes (A16.7).
func TestSocialResults(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true, func(c *config.Config) { withReports(t, c); keepFiles(t, &c.Institutions[0]) })
	testSenders(s)
	bole := s.branchForClients()
	piassa := s.office("Piassa", "PI", "Branch", s.top())
	_, manager, _ := s.staffOf(bole, "bole")
	joins := func(office, name, gender, born, place string) string {
		form := person(office, name, "Of "+name, "09"+name4(name), nil)
		who := form["client"].(object)
		who["person"] = with(who["person"].(object), object{"gender": gender, "born_on": born})
		if place != "" {
			who["addresses"] = []any{object{"type": "business", "city": "Adama", "settlement": "town", "current": true}, object{"type": "home", "city": "Sebeta", "settlement": place, "current": true}}
		}
		return s.registers(form)
	}
	marta := joins(bole, "Marta", "Female", "1990-05-14", "countryside")
	abel := joins(bole, "Abel", "Male", "1996-12-31", "town") // 30 on the last day of the year
	lemlem := joins(piassa, "Lemlem", "Female", "2001-01-01", "")
	form := person(bole, "Wrong", "Place", "0911222333", nil)
	form["client"].(object)["addresses"] = []any{object{"type": "home", "city": "Sebeta", "settlement": "sea", "current": true}}
	s.does("/clients/"+newID()+"/registration", form, "field_wrong")

	survey := s.add("/forms/survey", "Card", object{"key": "card", "questions": []any{object{"question": "Rent or own?", "answers": []any{object{"answer": "Rent", "score": 3}, object{"answer": "Own", "score": 9}}}},
		"readings": []any{object{"from": 0, "reading": "Poor"}, object{"from": 5, "reading": "Better off"}}}, nil)
	answers := func(client, day string, answer int) {
		s.put("/clients/"+client+"/surveys/"+newID(), object{"survey_id": survey, "survey_version": 1, "taken_on": day, "answers": []any{answer}}, "")
	}
	answers(marta, "2025-03-01", 1)
	answers(marta, "2025-06-01", 0) // the newest of its year counts
	answers(marta, "2026-06-01", 1)
	answers(abel, "2026-06-01", 0)
	answers(lemlem, "2025-06-01", 1)
	answers(lemlem, "2026-06-01", 0)

	s.nights("2027-01-02")
	s.does("/clients/"+abel+"/status", object{"version": s.version(abel), "status": "closed", "reason": "Moved away"}, "")
	joins(bole, "Hanna", "Female", "2000-01-01", "countryside")
	day := object{"day": "2027-01-02"}
	s.expects("Social results by year", day, "2027-01-02 | 3 | 3 | 2 | 2 | 100.00 | 66.70 | 66.70 | 1\n2026-12-31 | 3 | 2 | 1 | 1 | 66.70 | 33.30 | 33.30 | 1")
	manager.expects("Social results by year", day, "2027-01-02 | 2 | 2 | 1 | 2 | 100.00 | 50.00 | 100.00 | 0\n2026-12-31 | 2 | 1 | 0 | 1 | 50.00 | 0.00 | 50.00 | 0")
	s.expects("Social results by office", object{"day": "2026-12-31"}, "East district | Bole | 2 | 1 | 0 | 1 | 50.00 | 0.00 | 50.00 | 0\nPiassa | Piassa | 1 | 1 | 1 | 0 | 100.00 | 100.00 | 0.00 | 1\n- | - | 3 | 2 | 1 | 1 | - | - | - | 1")
	s.expects("Poverty level by year", day, "2026 | Card | Poor | 2 | 66.70 | 3.00\n2026 | Card | Better off | 1 | 33.30 | 9.00\n2025 | Card | Poor | 1 | 50.00 | 3.00\n2025 | Card | Better off | 1 | 50.00 | 9.00")
	s.expects("Change of the poverty score", day, "Bole | Card | 1 | 0 | 1 | 0 | 9.00 | 9.00\nPiassa | Card | 1 | 0 | 0 | 1 | 9.00 | 3.00\n- | - | 2 | 0 | 1 | 1 | - | -")
	manager.expects("Change of the poverty score", object{"day": "2025-12-31"}, "Bole | Card | 1 | 0 | 0 | 1 | 9.00 | 3.00\n- | - | 1 | 0 | 0 | 1 | - | -")
}
