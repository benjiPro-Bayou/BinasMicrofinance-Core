package app

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"binascore.local/backend/core/internal/clients"
)

// loads adds the good rows of a file, as one person asks and another agrees.
func (s tester) loads(f object) object {
	s.t.Helper()
	said := []string{}
	for _, sum := range f["file"].(object)["sums"].([]any) {
		said = append(said, words(sum.(object)["name"]), words(sum.(object)["file"]))
	}
	way := "/load"
	for _, k := range s.items("/import-kinds") {
		if k := k.(object); k["kind"] == f["file"].(object)["kind"] && k["money"] == true {
			way = "/booking"
		}
	}
	s.does("/imports/"+idOf(f)+way, old(said...), "")
	return s.untilState(idOf(f), "done")
}

// withNumber finds the one client who has a number, for example of the old
// system.
func (s tester) withNumber(number string) object {
	s.t.Helper()
	list := s.items("/clients?search=" + number)
	if len(list) != 1 {
		s.t.Fatalf("%s: %v", number, list)
	}
	return s.client(list[0].(object)["id"].(string))
}

func TestImportOfClients(t *testing.T) {
	t.Parallel()
	s, bole := withClients(t, "2026-12-24")
	s.office("Piassa", "PI", "Branch", s.top())
	officer := newID()
	s.put("/employees/"+officer, object{"version": 0, "first_name": "Selam", "last_name": "Officer", "office_id": bole, "loan_officer": true, "joined_on": "2020-01-01", "status": "active", "external_id": "E-7"}, "")
	here := s.registers(person(bole, "Hiwot", "Alemu", "0911000001", nil))
	s.client(here)

	const headings = "Number;Office;First name;Middle name;Last name;Name in own letters;Born on;Gender;Citizenship;Language;Mobile;Region;Kebele;City;Source of the money;ID type;ID number;ID valid until;Officer;Works here;Since;Level;Data checked on;Not the same as\n"
	f := s.uploads("persons", "persons.csv", headings+
		"A-1;bl;Marta;Bekele;Tesfaye;ማርታ በቀለ;1985-02-03;female;ET;Amharic;0911223344;Oromia;Kebele 4;Adama;Salary;Kebele ID;KB 2015/00771;2030-01-01;E-7;;2015-03-01;Full check;2025-06-01;\n"+ // 2
		"A-2;BL;Abel;;Kidane;;2020-06-01;;;;;;;;;Kebele ID;KB-88;2019-01-01;;;2021-01-01;;;\n"+ // 3: a child with a paper that ended, as it was there
		"A-3;BL;Abel;;Kidane;;2020-06-01;;;;;;;;;;;;;;2021-01-01;;;\n"+ // 4: twice in the file
		"A-4;BL;Meron;;Haile;;1990-01-01;;;;;;;;;Kebele ID;kb.201500771;;;;2020-01-01;;;\n"+ // 5: the paper of row 2
		"A-5;XX;Meron;;Haile;;1990-01-01;;;;;;;;;;;;;;2020-01-01;;;\n"+ // 6
		"A-6;BL;ሜሮን;;Haile;;1990-01-01;;;;12;;;;;;;;E-9;;2027-01-01;;;\n"+ // 7: three things at once
		"A-7;BL;Meron;;Haile;;1990-01-01;Robot;;;;;;;;;;;;;2020-01-01;;;\n"+ // 8
		"A-8;BL;Hiwot;;Alemu;;1990-05-14;;;;;;;;;;;;;;2020-01-01;;;\n"+ // 9: here already, by name
		"A-9;PI;Hiwott;;Alemu;;1990-05-14;;;;0911000001;;;;;;;;;;2020-01-01;;;\n"+ // 10: here already, by phone
		"A-10;PI;Hiwot;;Alemayehu;;1990-05-14;;;;0911000001;;;;;;;;;;2020-01-01;;;"+words(s.client(here)["client"].(object)["number"])+"\n"+ // 11
		"A-1;BL;Ruth;;Abate;;1990-01-01;;;;;;;;;;;;;;2020-01-01;;;\n"+ // 12
		"A-13;BL;Oskar;Example;Badman;;1957-03-10;;;;;;;;;;;;;;2012-01-01;;;\n"+ // 13: on a watch list
		"A-14;BL;Bethlehem"+strings.Repeat("x", 60)+";;Tola;;1990-01-01;;Ethiopia;;;;;;;Kebele ID;;;;;2020-01-01;;;\n"+ // 14
		"A-15;BL;Dawit;;Lema;;1999-01-01;;;;;;;;;;;;;;1998-01-01;;;\n"+ // 15
		"A-16;BL;Selam;;Officer;;1991-01-01;;;;;;;;;;;;;E-7;2020-01-01;Phone only;;\n", "")
	s.expect("trial", counts(f), "15 rows, 15 records, 5 good, 10 wrong, 0 added")
	s.expect("wrong rows", wrongs(f), `4 Last name: the same is in row 3
5 ID number: the same is in row 2
6 Office: there is no office with the code XX
7 Officer: there is no member of staff with the code E-9
8 Gender: write one of: Female, Male
9 : this may be Hiwot Alemu, client `+words(s.client(here)["client"].(object)["number"])+`, who is here already
10 : this may be Hiwot Alemu, client `+words(s.client(here)["client"].(object)["number"])+`, who is here already
12 Number: the same is in row 2
14 Citizenship: this does not have the right form; First name: this has more than 60 letters
15 Since: this day is before the client was born`)
	if got := s.items("/clients"); len(got) != 1 {
		t.Errorf("the trial added %v", got)
	}
	f = s.loads(f)
	s.expect("done", counts(f), "15 rows, 15 records, 5 good, 10 wrong, 5 added")
	s.expect("sums", sums(f), "Persons 15 15 5")

	// Everything that the old system knew is there, and what is missing.
	marta := s.withNumber("A-1")
	c := marta["client"].(object)
	if words(c["name"], c["local_name"], c["status"], c["registered_on"], c["born_on"], c["level"], c["staff"].(object)["name"], marta["looked_on"], marta["active_on"], marta["level_until"]) !=
		"Marta Bekele Tesfaye ማርታ በቀለ active 2015-03-01 1985-02-03 3 Selam Officer 2025-06-01 2015-03-01 2027-12-24" || marta["old_numbers"] != nil {
		t.Errorf("Marta: %v", marta)
	}
	s.expect("missing", texts(marta["missing"], "need"), "identity, photo, signature")
	form := marta["details"].(object)
	s.expect("form", words(form["language"], form["addresses"], form["work"], form["external_id"]),
		"am [map[areas:[Oromia   Kebele 4] city:Adama current:true type:home]] map[income_source:Salary] A-1")
	if p := marta["papers"].([]any)[0].(object); words(p["type"], p["number"], p["country"], p["valid_until"], p["files"]) != "Kebele ID •• ••••••0771 ET 2030-01-01 []" {
		t.Errorf("her paper: %v", p)
	}
	if c := s.withNumber("A-2")["client"].(object); words(c["level"], c["paper_until"]) != "0 2019-01-01" {
		t.Errorf("the child: %v", c)
	}
	if n := s.read("/clients/summary")["data_due"]; words(n) != "5" {
		t.Errorf("%v clients miss something", n)
	}
	s.put("/clients/"+marta["client"].(object)["id"].(string), with(form, object{"external_id": "NEW-7"}), "")
	if marta = s.withNumber("A-1"); words(marta["old_numbers"], marta["details"].(object)["external_id"]) != "[A1] NEW-7" {
		t.Errorf("Marta with another number: %v", marta)
	}
	s.expect("who misses something", texts(any(s.items("/clients?due=data")), "name"), "Abel Kidane, Hiwot Alemayehu, Marta Bekele Tesfaye, Oskar Example Badman, Selam Officer")
	hits := s.items("/watch-hits")
	if len(hits) != 1 || hits[0].(object)["name"] != "Oskar Example Badman" || s.withNumber("A13")["client"].(object)["status"] != "active" {
		t.Errorf("watch list: %v", hits)
	}

	// The level of the old system does not count for ever.
	s.moveBusinessDate("2027-12-24")
	s.worksOnClients()
	if c := s.withNumber("A-1"); words(c["client"].(object)["level"], c["level_until"]) != "3 2027-12-24" {
		t.Errorf("on the last day: %v", c)
	}
	s.moveBusinessDate("2027-12-25")
	s.worksOnClients()
	marta = s.withNumber("A-1")
	if words(marta["client"].(object)["level"], marta["level_until"]) != "1 <nil>" {
		t.Errorf("after it: %v", marta)
	}

	// A second file finds the clients of the first one.
	f = s.uploads("persons", "more.csv", headings+
		"A1;BL;Lily;;Abate;;1990-01-01;;;;;;;;;;;;;;2020-01-01;;;\n"+
		"B-2;BL;Lidya;;Abate;;1990-01-01;;;;;;;;;Kebele ID;KB201500771;;;;2020-01-01;;;\n"+
		"B-3;BL;Marta;Bekele;Tesfaye;;1985-02-03;;;;;;;;;;;;;;2020-01-01;;;A-1\n", "")
	s.expect("second file", wrongs(f), "2 Number: this number was given already\n3 ID number: client "+words(marta["client"].(object)["number"])+" has a paper with this number")
}

func TestImportOfCompaniesAndGroups(t *testing.T) {
	t.Parallel()
	s, _ := withClients(t, "2026-12-24")
	const people = "Number;Office;First name;Last name;Born on;Since\n1;BL;Marta;One;1980-01-01;2015-01-01\n002;BL;Tigist;Two;1980-01-01;2015-01-01\n003;BL;Hanna;Three;1980-01-01;2015-01-01\n004;BL;Yonas;Four;1980-01-01;2015-01-01\n"
	f := s.uploads("persons", "persons.csv", people, "")
	s.expect("persons", wrongs(f), "")
	s.loads(f)

	f = s.uploads("companies", "companies.csv", "Number;Office;Name;Legal form;Since;ID type;ID number;Level;Owner;Owner born on;Owner share;Owner decides;Owner client\n"+
		"C-1;BL;Abay Trading;Share company;2010-01-01;Tax number;1234;ID checked;Marta One;1980-01-01;60;;1\n"+
		"C-1;;;;;;;;Somebody Else;1970-01-01;20.5;yes;\n"+
		"C-2;BL;Blue Farm;;2010-01-01;;;;;;;;\n"+
		"C-3;BL;Green Farm;;2010-01-01;;;;Marta One;;10;;\n"+
		"C-4;BL;Red Farm;;2010-01-01;;;;Marta One;;60;;\n"+
		"C-4;PI;Red Farm;;2010-01-01;;;;Tigist Two;;60;;009\n"+
		"C-5;BL;;;2010-01-01;;;;;1980-01-01;;;\n", "")
	s.expect("companies", counts(f), "7 rows, 5 records, 3 good, 4 wrong, 0 added")
	s.expect("wrong companies", wrongs(f), `5 Owner: name the people who own 25 percent or more, or who decide
6 : row 7 of the same record is wrong
7 Owner client: there is no person with the number 009; Office: this is not the same as in row 6
8 Owner: write the name of the owner; Name: this field is empty`)
	s.loads(f)
	abay := s.withNumber("C1")
	form := abay["details"].(object)
	owners := form["owners"].([]any)
	if words(texts(form["owners"], "name"), texts(form["owners"], "share"), owners[1].(object)["controls"], owners[0].(object)["client_id"] == s.withNumber("1")["client"].(object)["id"], abay["client"].(object)["level"]) !=
		"Marta One, Somebody Else 60, 20.5 true true 2" {
		t.Errorf("Abay: %v", form)
	}

	// Centers, then their groups, then the members. The old system counted
	// them apart.
	const columns = "Number;Kind;Name;Office;Center;Since;Next meeting;Time;Repeats;Every;Same weekday;Place\n"
	f = s.uploads("groups", "groups.csv", columns+
		"001;center;Bole center;BL;;2016-01-01;2026-12-30;09:00;week;2;;Hall\n"+
		"001;group;Selam;BL;;2016-02-01;2027-01-05;9.30;week;;;\n"+
		"002;group;Abay;BL;007;2016-02-01;;;;;;\n"+
		"003;group;Awash;BL;;2016-02-01;;10:00;;;;\n"+
		"004;group;Omo;ZZ;;2030-02-01;;;;;;\n", "")
	s.expect("groups", wrongs(f), `3 Time: this does not have the right form
4 Center: there is no center with the number 007
5 Next meeting: write the day of the next meeting
6 Office: there is no office with the code ZZ`)
	s.loads(f)
	f = s.uploads("groups", "groups2.csv", columns+"001;group;Selam;BL;001;2016-02-01;;;;;;\n002;group;Abay;BL;;2016-02-01;2027-01-05;14:00;month;1;yes;\n", "")
	s.expect("groups in a center", counts(f), "2 rows, 2 records, 2 good, 0 wrong, 0 added")
	s.loads(f)

	const members = "Group;Client;Since;Role\n"
	f = s.uploads("members", "members.csv", members+
		"001;1;2017-05-01;Leader\n001;002;;\n"+
		"002;003;2030-01-01;\n"+
		"009;004;;\n"+
		"002;1;;\n", "")
	s.expect("members", wrongs(f), `4 : row 6 of the same record is wrong
5 Group: there is no group with the number 009
6 Client: the same is in row 2`)
	f = s.loads(f)
	s.expect("one group", counts(f)+", "+sums(f), "5 rows, 3 records, 2 good, 3 wrong, 2 added, Groups 3 3 1, Members 5 5 2")
	var selam object
	for _, g := range s.items("/groups?kind=group") {
		if g := g.(object); g["name"] == "Selam" {
			selam = s.readGroup(g["id"].(string))
		}
	}
	if g := selam["group"].(object); words(texts(selam["members"], "name"), texts(selam["members"], "since"), texts(selam["members"], "roles"), g["center"].(object)["name"], g["next_meeting"], s.client(g["id"].(string))["client"].(object)["registered_on"]) !=
		"Marta One, Tigist Two 2017-05-01, 2026-12-24 [Leader], [] Bole center 2026-12-30 2016-02-01" {
		t.Errorf("Selam: %v", selam)
	}
	f = s.uploads("members", "again.csv", members+"001;003;;\n001;002;;\n002;C-1;;\n", "")
	s.expect("a member already", wrongs(f), "2 : row 3 of the same record is wrong\n3 Client: Tigist Two is a member already")
	// Another file brings the others. Only its own members are compared.
	f = s.loads(s.uploads("members", "later.csv", members+"001;003;;\n", ""))
	s.expect("one more", sums(f), "Groups 1 1 1, Members 1 1 1")
}

// The database can refuse a row that all checks let through. Then only this
// one is wrong, and the others of the same go come in.
func TestOneBadRowOfMany(t *testing.T) {
	t.Parallel()
	s, _ := withClients(t, "2026-12-24")
	s.copy.db.Exec(t, `ALTER TABLE clients.client ADD CONSTRAINT not_him CHECK (name <> 'Bad Row')`)
	rows := "Number;Office;First name;Last name;Born on;Since\n"
	for n := range 30 {
		first, last := "Good"+string(rune('a'+n)), "Row"
		if n == 17 {
			first = "Bad"
		}
		rows += fmt.Sprintf("N%03d;BL;%s;%s;1980-01-%02d;2015-01-01\n", n, first, last, n+1)
	}
	f := s.uploads("persons", "persons.csv", rows, "")
	s.expect("trial", counts(f), "30 rows, 30 records, 30 good, 0 wrong, 0 added")
	f = s.loads(f)
	s.expect("done", counts(f), "30 rows, 30 records, 29 good, 1 wrong, 29 added")
	s.expect("the bad one", wrongs(f), "19 : the database refuses this (not_him)")
	if n, err := clients.Count(ctx, s.in().Pool, []uuid.UUID{uuid.MustParse(s.withNumber("N029")["client"].(object)["id"].(string))}); n != 1 || err != nil {
		t.Error(n, err)
	}
}

// TestManyOldClients measures how fast clients come in from an old system. Ten
// million of them must fit into a weekend, so a server must bring in at least
// 100 in a second. TEST_CLIENTS says how many.
func TestManyOldClients(t *testing.T) {
	t.Parallel()
	count := 2_000
	if n, err := strconv.Atoi(os.Getenv("TEST_CLIENTS")); err == nil {
		count = n
	}
	s, _ := withClients(t, "2026-12-24")
	const branches = 20
	var offices, rows strings.Builder
	offices.WriteString("Code,Name,Level,Belongs to,Opened on\n")
	for n := range branches {
		fmt.Fprintf(&offices, "B%d,Branch %d,Branch,DE,2020-01-01\n", n, n)
	}
	s.loads(s.uploads("offices", "offices.csv", offices.String(), ""))
	names := []string{"Abebe", "Marta", "Tigist", "Yonas", "Hanna", "Dawit", "Ruth", "Kidane", "Selam", "Bekele", "Almaz", "Tesfaye", "Hiwot", "Girma", "Meron", "Alemu", "Lemlem", "Getachew", "Saba", "Mulugeta",
		"Genet", "Haile", "Aster", "Solomon", "Eden", "Desta", "Liya", "Tadesse", "Rahel", "Worku", "Senait"}
	rows.WriteString("Number,Office,First name,Middle name,Last name,Name in own letters,Born on,Gender,Mobile,Region,Kebele,City,Source of the money,Monthly income,ID type,ID number,ID issued on,Since,Level,Not the same as\n")
	for n := range count {
		fmt.Fprintf(&rows, "%07d,B%d,%s,%s,%s,አበበ በቀለ,%d-%02d-%02d,Female,09%08d,Oromia,Kebele %d,Adama,Salary,%d,Kebele ID,KB-%08d,2020-02-02,2015-03-%02d,ID checked,none\n", n, n/500%branches, names[n%31], names[n/31%31], names[n/7%31],
			1950+n%50, 1+n/50%12, 1+n/600%28, n, n%20, 1000+n%5000, n, 1+n%28)
	}
	at := time.Now()
	took := func(what string) {
		d := time.Since(at)
		t.Logf("%s: %v, %d in a second", what, d.Round(time.Millisecond), int64(count)*1000/max(1, d.Milliseconds()))
		at = time.Now()
	}
	code, body := s.file("POST", "/import-kinds/persons/files?name=old.csv", rows.String())
	if code != 200 {
		t.Fatal(code, body)
	}
	took("read")
	f := s.untilState(s.items("/imports")[0].(object)["id"].(string), "tried")
	took("tried")
	s.expect("tried", counts(f), fmt.Sprintf("%d rows, %d records, %d good, 0 wrong, 0 added", count, count, count))
	s.does("/imports/"+idOf(f)+"/load", old("Persons", strconv.Itoa(count)), "")
	at = time.Now()
	f = s.untilState(idOf(f), "done")
	took("added")
	s.expect("added", counts(f), fmt.Sprintf("%d rows, %d records, %d good, 0 wrong, %d added", count, count, count, count))
}
