package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/storage"
	"binascore.local/backend/platform/testvault"
)

// keepFiles gives an institution a place for photos and papers.
func keepFiles(t testing.TB, i *config.Institution) {
	t.Helper()
	i.FileStorage = &config.Storage{Endpoint: os.Getenv("TEST_STORAGE"), Bucket: "f" + i.Code, Secret: "core-" + i.Code + "/file-storage", Plain: true}
	testvault.Call(t, "POST", "secret/data/core-"+i.Code+"/file-storage", map[string]any{"data": map[string]string{"access_key": "test", "secret_key": "testtest"}})
}

// watched is the sample for test copies. Its names are made up.
var watched = sync.OnceValue(func() string {
	list, err := os.ReadFile("../../../../deploy/environments/sample-watch-list.csv")
	if err != nil {
		panic(err)
	}
	return string(list)
})

const (
	sanctionsList = "United Nations Security Council list"
	officeList    = "People with a public office"
)

// withClients has a branch where people can become clients: files can be kept
// and the watch list has names.
func withClients(t testing.TB, date string) (s tester, bole string) {
	t.Helper()
	s = signedInWith(t, date, func(c *config.Config) { keepFiles(t, &c.Institutions[0]) })
	return s, s.branchForClients()
}

// withStaff also has messages, so that other people can sign in.
func withStaff(t testing.TB, date string, also ...func(*config.Config)) (s tester, bole string) {
	t.Helper()
	s = withMessages(t, date, true, append(also, func(c *config.Config) { keepFiles(t, &c.Institutions[0]) })...)
	testSenders(s)
	return s, s.branchForClients()
}

func (s tester) branchForClients() string {
	s.t.Helper()
	if err := s.app.makeFilePlaces(ctx, s.in()); err != nil {
		s.t.Fatal(err)
	}
	s.useNames(sanctionsList, watched())
	return s.office("Bole", "BL", "Branch", s.office("East district", "DE", "District", s.top()))
}

func (s tester) watchList(name string) string {
	s.t.Helper()
	for _, l := range s.items("/watch-lists") {
		if l := l.(object); l["name"] == name {
			return l["id"].(string)
		}
	}
	s.t.Fatalf("no list %s", name)
	return ""
}

// useNames reads a file for a watch list and puts it in use.
func (s tester) useNames(list, content string) object {
	s.t.Helper()
	code, body := s.file("POST", "/watch-lists/"+s.watchList(list)+"/files?name=list.csv", content)
	var load object
	if err := json.Unmarshal([]byte(body), &load); err != nil || code != 200 {
		s.t.Fatal(code, body)
	}
	s.does("/watch-loads/"+load["id"].(string)+"/use", nil, "")
	return load
}

var pictures atomic.Int64

// picture gives a small photo, each time another one.
func picture() string {
	n := pictures.Add(1)
	p := image.NewRGBA(image.Rect(0, 0, 4, 4))
	p.Set(1, 1, color.RGBA{uint8(n), uint8(n >> 8), 7, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, p); err != nil {
		panic(err)
	}
	return b.String()
}

func (s tester) upload(name, content, expected string) string {
	s.t.Helper()
	code, body := s.file("POST", "/files?name="+name, content)
	var f object
	if err := json.Unmarshal([]byte(body), &f); err != nil {
		s.t.Fatal(code, body)
	}
	if got, _ := f["code"].(string); got != expected || (expected == "") != (code == 200) {
		s.t.Fatalf("%s: %d %v, expected %q", name, code, f, expected)
	}
	id, _ := f["id"].(string)
	return id
}

func (s tester) paper(kind string, more object) object {
	s.t.Helper()
	return with(object{"version": 0, "kind": kind, "files": []any{s.upload(kind+".png", picture(), "")}, "status": "active"}, more)
}

func (s tester) idCard(number string) object {
	s.t.Helper()
	return s.paper("identity", object{"type": "Kebele ID", "number": number, "issued_on": "2024-01-01"})
}

func attached(papers ...object) []any {
	list := []any{}
	for _, p := range papers {
		list = append(list, object{"id": newID(), "paper": p})
	}
	return list
}

// person is a form with a phone, which is enough for the first level.
func person(office, first, last, phone string, more object) object {
	return object{"client": with(object{"version": 0, "office_id": office, "mobile": phone,
		"person": object{"first_name": first, "last_name": last, "born_on": "1990-05-14", "gender": "Female"}}, more), "papers": []any{}}
}

// registers brings somebody all the way to a client.
func (s tester) registers(form object) string {
	s.t.Helper()
	id := newID()
	s.does("/clients/"+id+"/registration", form, "")
	return id
}

func (s tester) client(id string) object { s.t.Helper(); return s.read("/clients/" + id) }

func (s tester) version(id string) any { s.t.Helper(); return s.client(id)["version"] }

// words puts values next to each other, to compare many at once.
func words(list ...any) string { return strings.TrimSpace(fmt.Sprintln(list...)) }

func texts(list any, name string) string {
	var out []string
	for _, x := range list.([]any) {
		out = append(out, words(x.(object)[name]))
	}
	return strings.Join(out, ", ")
}

// staffOf has a loan officer whose work the branch manager checks.
func (s tester) staffOf(office, code string) (officer, manager tester, employee string) {
	s.t.Helper()
	employee = newID()
	s.put("/employees/"+employee, object{"version": 0, "first_name": "Selam", "last_name": "Of " + code, "office_id": office, "loan_officer": true, "joined_on": "2020-01-01", "status": "active"}, "")
	_, first := s.newUser("officer."+code, object{"office_id": office, "employee_id": employee, "roles": []any{s.as("Loan officer", object{"office_id": office})}})
	_, second := s.newUser("manager."+code, object{"office_id": office, "roles": []any{s.as("Branch manager", object{"office_id": office})}})
	officer, manager = s.begin("officer."+code, first), s.begin("manager."+code, second)
	officer.second, manager.second = &manager, nil
	return officer, manager, employee
}

func TestFilesAndSavedForms(t *testing.T) {
	t.Parallel()
	s := signedInWith(t, "2026-12-24", func(c *config.Config) { keepFiles(t, &c.Institutions[0]) })
	if err := s.app.makeFilePlaces(ctx, s.in()); err != nil {
		t.Fatal(err)
	}
	photo := picture()
	id := s.upload("C%3A%5Cphotos%5Cmarta.png", photo, "")
	s.upload("paper.pdf", "%PDF-1.7 sample", "")
	s.upload("letter.docx", "PK\x03\x04", "file_type")
	s.upload("photo.png", photo[:20], "file_wrong")
	s.upload("large.pdf", "%PDF-"+strings.Repeat("x", 10<<20), "file_too_large")

	if code, got := s.file("GET", "/files/"+id, ""); code != 200 || got != photo {
		t.Errorf("the own file: %d, %d of %d bytes", code, len(got), len(photo))
	}
	if code, _ := s.second.file("GET", "/files/"+id, ""); code != 404 {
		t.Errorf("somebody else opened a loose file: %d", code)
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM files.file WHERE name = 'marta.png' AND type = 'image/png'`); n != 1 {
		t.Error("the name of the file still has a folder")
	}
	// Whoever gets the storage alone cannot read anything.
	f := s.app.institutions.List[0].Config.FileStorage
	b, err := storage.Open(storage.Config{Endpoint: f.Endpoint, Bucket: f.Bucket, AccessKey: "test", SecretKey: "testtest", Plain: true})
	if err != nil {
		t.Fatal(err)
	}
	key := uuid.MustParse(id)
	sealed, err := b.Load(ctx, fmt.Sprintf("%x/%x/%s", key[14], key[15], id))
	if err != nil || len(sealed) < len(photo) || bytes.Contains(sealed, []byte("PNG")) {
		t.Errorf("the stored file: %d bytes, %v", len(sealed), err)
	}
	// Nobody uses it in time.
	s.copy.db.Exec(t, `UPDATE files.file SET uploaded_at = uploaded_at - interval '101 days' WHERE id = $1`, id)
	if err := s.app.files.Forget(ctx, s.in()); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Load(ctx, fmt.Sprintf("%x/%x/%s", key[14], key[15], id)); err == nil {
		t.Error("a forgotten file is still in the storage")
	}
	if code, _ := s.file("GET", "/files/"+id, ""); code != 404 {
		t.Errorf("a forgotten file: %d", code)
	}

	// A form that somebody goes on with later.
	draft := newID()
	form := object{"version": 0, "kind": "client", "title": "Marta Ayele", "content": object{"person": object{"first_name": "Marta"}, "step": 2}}
	s.ask("PUT", "/drafts/"+draft, form, "")
	s.ask("PUT", "/drafts/"+draft, form, "changed_meanwhile")
	s.ask("PUT", "/drafts/"+draft, with(form, object{"version": 1, "title": "Marta Ayele Bekele"}), "")
	if d := s.read("/drafts/" + draft); d["draft"].(object)["title"] != "Marta Ayele Bekele" || d["content"].(object)["person"].(object)["first_name"] != "Marta" {
		t.Errorf("the saved form: %v", d)
	}
	if got := texts(s.items("/drafts?kind=client"), "title"); got != "Marta Ayele Bekele" {
		t.Errorf("saved forms: %s", got)
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM approvals.draft WHERE position('Marta'::bytea IN content) = 0`); n != 1 {
		t.Error("a saved form lies open in the database")
	}
	hana := *s.second
	if len(hana.items("/drafts")) != 0 {
		t.Error("somebody else sees the saved form")
	}
	hana.ask("GET", "/drafts/"+draft, nil, "not_found")
	hana.ask("DELETE", "/drafts/"+draft, nil, "not_found")
	s.ask("DELETE", "/drafts/"+draft, nil, "")
	s.ask("GET", "/drafts/"+draft, nil, "not_found")
}

// A photo or a paper must outlive a lost storage, as the money does.
func TestPapersLieAtTwoPlaces(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	open := func(endpoint, name string) *storage.Bucket {
		b, err := storage.Open(storage.Config{Endpoint: endpoint, Bucket: name, AccessKey: "test", SecretKey: "testtest", Plain: true, Tries: 1})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	made := func(name string) *storage.Bucket {
		b := open(os.Getenv("TEST_STORAGE"), "t"+uuid.NewString()+name)
		// Again, because a repeated setup must not stop here.
		if err := errors.Join(b.Make(ctx), b.Make(ctx)); err != nil {
			t.Fatal(err)
		}
		return b
	}
	near, far, dead := made("-near"), made("-far"), open("127.0.0.1:1", "nobody")
	var at files.Places
	s.app.files = files.Module{Storage: func(context.Context, *program.Institution) (files.Places, error) { return at, nil }}
	where := func(id string) string {
		key := uuid.MustParse(id)
		name := fmt.Sprintf("%x/%x/%s", key[14], key[15], id)
		_, one := near.Load(ctx, name)
		_, two := far.Load(ctx, name)
		return words(one == nil, two == nil)
	}
	copies := func(wrong string) {
		t.Helper()
		s.copy.db.Exec(t, `UPDATE files.file SET uploaded_at = uploaded_at - interval '2 minutes' WHERE copied_at IS NULL`)
		if err := s.app.files.Copy(ctx, s.in(), time.Now().Add(time.Minute)); (err == nil) != (wrong == "") || err != nil && !strings.Contains(err.Error(), wrong) {
			t.Errorf("the copies: %v, expected %q", err, wrong)
		}
	}
	sees := func(id, content string) {
		t.Helper()
		if code, got := s.file("GET", "/files/"+id, ""); code != 200 || got != content {
			t.Errorf("the photo: %d with %d of %d bytes", code, len(got), len(content))
		}
	}

	at = files.Places{Near: near}
	first := picture()
	one := s.upload("one.png", first, "")
	copies("")
	if got := where(one); got != "true false" {
		t.Errorf("with one place: %s", got)
	}
	at.Far = far
	copies("")
	if got := where(one); got != "true true" {
		t.Errorf("after the copy: %s", got)
	}
	// The near storage is lost. Work goes on with the other one.
	at.Near = dead
	sees(one, first)
	second := picture()
	two := s.upload("two.png", second, "")
	sees(two, second)
	copies("no second copy")
	// An empty storage stands in its place.
	near = made("-new")
	at.Near = near
	sees(one, first)
	if n, err := s.app.CopyFiles(ctx, s.in().Code); err != nil || n != 2 {
		t.Errorf("%d files to look at again: %v", n, err)
	}
	copies("")
	if got := where(one) + ", " + where(two); got != "true true, true true" {
		t.Errorf("with the new storage: %s", got)
	}
	if _, err := s.app.CopyFiles(ctx, s.in().Code); err != nil {
		t.Fatal(err)
	}
	copies("") // all are there already
	if n := s.copy.db.Count(t, `SELECT count(*) FROM files.file WHERE copied_at IS NULL`); n != 0 {
		t.Errorf("%d files have no second copy", n)
	}
	at = files.Places{Near: made("-empty"), Far: made("-empty-too")}
	if code, body := s.file("GET", "/files/"+one, ""); code != 404 || !strings.Contains(body, "file_lost") {
		t.Errorf("a file that both have lost: %d %s", code, body)
	}
	at = files.Places{Near: near, Far: far}
	// Nobody used them, so they go away at both places.
	s.copy.db.Exec(t, `UPDATE files.file SET uploaded_at = uploaded_at - interval '101 days'`)
	if err := s.app.files.Forget(ctx, s.in()); err != nil {
		t.Fatal(err)
	}
	if got := where(one) + ", " + where(two); got != "false false, false false" {
		t.Errorf("forgotten files: %s", got)
	}
}

func TestNoPlaceForFiles(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	s.upload("photo.png", picture(), "no_file_storage")
}

func TestBecomeAClient(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true, func(c *config.Config) { keepFiles(t, &c.Institutions[0]) })
	testSenders(s)
	if err := s.app.makeFilePlaces(ctx, s.in()); err != nil {
		t.Fatal(err)
	}
	east := s.office("East district", "DE", "District", s.top())
	bole, piassa := s.office("Bole", "BL", "Branch", east), s.office("Piassa", "PI", "Branch", east)
	officer, manager, employee := s.staffOf(bole, "bole")
	other, _, stranger := s.staffOf(piassa, "piassa")

	form := officer.read("/client-form?office=" + bole)
	if form["today"] != "2026-12-24" || form["country"] != "ET" || form["phone_code"] != "251" || words(form["address_levels"]) != "[Region Zone Woreda Kebele]" ||
		words(form["lists"].(object)["marital_status"]) != "[Single Married Divorced Widowed]" || len(form["lists"].(object)) != 14 || len(form["languages"].([]any)) != 7 {
		t.Errorf("the form: %v", form)
	}
	officer.ask("GET", "/client-form?office="+piassa, nil, "outside_office")
	officer.ask("GET", "/client-form?office="+east, nil, "outside_office")
	s.ask("GET", "/client-form?office="+east, nil, "office_without_clients")

	// Everything that is wrong or missing comes at once, and nothing is sent.
	card := officer.idCard("AA-0012345")
	marta := person(bole, " Marta ", "Ayele", "0911 22 33 44", object{"staff_id": employee, "email": "marta@example.com", "language": "am"})
	marta["papers"] = attached(card, officer.paper("photo", nil), officer.paper("signature", nil))
	bad := person(bole, "ማርታ", "Ayele", "12", object{"staff_id": stranger, "email": "marta", "language": "xx", "work": object{"income_source": "Magic"},
		"person":    object{"first_name": "ማርታ", "last_name": "Ayele", "born_on": "2010-01-01", "marital_status": "Happy"},
		"family":    []any{object{"name": "Tesfaye Alemu", "relationship": "Boss", "dependent": false}},
		"owners":    []any{object{"id": newID(), "name": "Somebody", "controls": true}},
		"addresses": []any{object{"type": "home", "current": true}, object{"type": "home", "current": true, "city": "Addis Ababa", "latitude": "99.1", "longitude": "38.7"}}})
	bad["papers"] = attached(with(officer.idCard("AA-9"), object{"valid_until": "2026-01-01"}), officer.paper("photo", object{"files": []any{}}), officer.paper("identity", object{"type": "Library card", "number": "1"}))
	said := officer.ask("POST", "/clients/check", bad, "")
	if got := texts(said["wrong"], "field"); got != "client.staff_id, client.language, client.person.first_name, client.person.marital_status, client.person.born_on, client.owners, client.family.0.relationship, "+
		"client.addresses.0.city, client.addresses.1.latitude, client.work.income_source, client.mobile, client.email, papers.0.paper.valid_until, papers.1.paper.files, papers.2.paper.type, client" {
		t.Errorf("wrong fields: %s", got)
	}
	if got := texts(said["missing"], "text"); got != "Gender, Mobile number" {
		t.Errorf("missing: %s", got)
	}
	officer.does("/clients/"+newID()+"/registration", bad, "other_office")

	// No list, no client (A15.2).
	first := newID()
	officer.does("/clients/"+first+"/registration", marta, "watch_list_missing")
	s.useNames(sanctionsList, watched())
	short := with(marta, object{"client": with(marta["client"].(object), object{"mobile": ""})})
	if a := officer.does("/clients/"+first+"/registration", short, "client_incomplete"); a["message"] != "something is still missing: Mobile number" {
		t.Errorf("incomplete: %v", a)
	}
	said = officer.ask("POST", "/clients/check", marta, "")
	if len(said["wrong"].([]any))+len(said["missing"].([]any))+len(said["alike"].([]any)) != 0 || words(said["age"], said["level"], said["risk"], said["reasons"], said["review"]) != "36 2 low [New client (5)] false" ||
		texts(said["next_level"], "text") != "Address, Source of the money" {
		t.Errorf("the check of the form: %v", said)
	}

	// One person sends it, another one says yes. No number is used before.
	alone := officer.alone()
	request := alone.waits("POST", "/clients/"+first+"/registration", marta)
	officer.ask("GET", "/clients/"+first, nil, "not_found")
	officer.says(request, "approve", "", 409, "own_request")
	seen := manager.read("/requests/" + request)
	if got := texts(seen["files"], "name"); got != "identity.png, photo.png, signature.png" {
		t.Errorf("the papers of the request: %s", got)
	}
	file := seen["files"].([]any)[0].(object)["id"].(string)
	if code, _ := manager.file("GET", "/requests/"+request+"/files/"+file, ""); code != 200 {
		t.Errorf("the checker cannot see the paper: %d", code)
	}
	if code, _ := manager.file("GET", "/requests/"+request+"/files/"+newID(), ""); code != 404 {
		t.Errorf("another file: %d", code)
	}
	if text := string(jsonOf(t, seen)); strings.Contains(text, "911223344") || strings.Contains(text, "0012345") || !strings.Contains(text, "Marta Ayele") {
		t.Errorf("the request shows too much or too little: %s", text)
	}
	manager.says(request, "approve", "", 200, "approved")
	c := officer.client(first)
	full := c["client"].(object)
	if words(full["number"], full["name"], full["status"], full["level"], full["risk"], full["mobile"], full["check_on"]) != "000000001 Marta Ayele active 2 low +••••••••3344 2029-12-24" || full["staff"].(object)["id"] != employee {
		t.Errorf("the new client: %v", full)
	}
	if c["email"] != "m•••@example.com" || texts(c["papers"], "status") != "active, active, active" || c["active_on"] != "2026-12-24" {
		t.Errorf("the page of the client: %v", c)
	}
	photo := c["papers"].([]any)[1].(object)["files"].([]any)[0].(object)["id"].(string)
	looks := func() int {
		return s.copy.db.Count(t, `SELECT count(*) FROM platform.audit_line WHERE kind = 'look' AND actor_id = $1`, officer.user)
	}
	before := looks()
	officer.file("GET", "/clients/"+first+"/files/"+photo, "")
	if n := looks() - before; n != 0 {
		t.Errorf("a photo was noted %d times", n)
	}
	officer.file("GET", "/clients/"+first+"/files/"+file, "")
	if numbers := officer.read("/clients/" + first + "/full-numbers"); numbers["mobile"] != "+251911223344" || numbers["email"] != "marta@example.com" || texts(numbers["papers"], "number") != "AA-0012345" {
		t.Errorf("all digits: %v", numbers)
	}
	if n := looks() - before; n != 2 {
		t.Errorf("a paper and the numbers were noted %d times", n)
	}

	// The same person comes back (A1.18): with the same paper never, with the
	// same phone or name only after a look.
	again := person(piassa, "Martha", "Ayele", "+251911223344", nil)
	again["papers"] = attached(other.idCard("aa 0012345"))
	alike := other.ask("POST", "/clients/check", again, "")["alike"].([]any)[0].(object)
	if words(alike["same"], alike["number"], alike["office"]) != "[paper phone birth_and_name] 000000001 Bole" {
		t.Errorf("the same person: %v", alike)
	}
	other.does("/clients/"+newID()+"/registration", with(again, object{"seen": []any{first}}), "paper_used")
	again["papers"] = attached(other.idCard("PI-5005"))
	other.does("/clients/"+newID()+"/registration", again, "likely_duplicate")
	twin := other.registers(with(again, object{"seen": []any{first}}))
	if n := other.client(twin)["client"].(object)["number"]; n != "000000002" {
		t.Errorf("the second client got number %v", n)
	}

	// Each branch sees only its own clients, also when it knows the number.
	other.ask("GET", "/clients/"+first, nil, "outside_office")
	other.ask("GET", "/clients/"+first+"/full-numbers", nil, "outside_office")
	other.ask("GET", "/clients/"+first+"/notes", nil, "outside_office")
	other.ask("GET", "/clients/"+first+"/history", nil, "outside_office")
	if code, _ := other.file("GET", "/clients/"+first+"/files/"+photo, ""); code != 403 {
		t.Errorf("a photo of another branch: %d", code)
	}
	other.does("/clients/"+first+"/notes", object{"text": "Hello"}, "outside_office")
	for search, want := range map[string]string{"marta": "", "Marth": "000000002", "0911223344": "000000002", "000000001": "", "pi5005": "000000002", "AA-0012345": ""} {
		if got := texts(other.items("/search?search="+strings.ReplaceAll(search, " ", "+")), "number"); got != want {
			t.Errorf("another branch finds %q with %s", got, search)
		}
	}
	if got := texts(s.items("/search?search=0911223344"), "number"); got != "000000001, 000000002" {
		t.Errorf("the head office finds %s", got)
	}
	// A file of somebody else, or of another client, cannot be taken.
	stolen := person(piassa, "Hana", "Girma", "0911000001", nil)
	stolen["papers"] = attached(with(other.idCard("PI-6006"), object{"files": []any{photo}}))
	other.does("/clients/"+newID()+"/registration", stolen, "file_missing")
	stolen["papers"] = attached(with(other.idCard("PI-6006"), object{"files": []any{officer.upload("own.png", picture(), "")}}))
	other.does("/clients/"+newID()+"/registration", stolen, "file_missing")

	if n := s.copy.db.Count(t, `SELECT count(*) FROM platform.audit_line WHERE action = 'clients.client.register' AND record_type = 'clients.client'`); n != 2 {
		t.Errorf("%d lines about new clients", n)
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM clients.client WHERE position('911223344'::bytea IN mobile) > 0`); n != 0 {
		t.Error("a phone number lies open in the database")
	}
	if n := s.read("/clients/summary"); words(n["active"], n["joined"], n["pending"], n["check_due"], n["paper_due"]) != "2 2 0 0 0" {
		t.Errorf("the numbers: %v", n)
	}
}

func TestChangeAClient(t *testing.T) {
	t.Parallel()
	s, bole := withStaff(t, "2026-12-24")
	piassa := s.office("Piassa", "PI", "Branch", s.top())
	s.app.clients.Holds = append(s.app.clients.Holds, holdsMoney)
	form := person(bole, "Marta", "Ayele", "0911223344", nil)
	form["papers"] = attached(s.idCard("AA-1"), s.paper("photo", nil))
	id := s.registers(form)
	path := "/clients/" + id
	details := func(more object) object {
		d := s.client(id)["details"].(object)
		return with(d, more)
	}

	// The phone stays when the form does not name it.
	s.put(path, details(object{"addresses": []any{object{"type": "home", "current": true, "areas": []any{"Addis Ababa", "", "Woreda 3", "Kebele 14"}, "street": "Bole road"}},
		"work":   object{"income_source": "Trade", "business": "Spices", "monthly_income": "42000.00", "much_cash": true},
		"family": []any{object{"name": "Tesfaye Alemu", "relationship": "Husband", "dependent": false, "born_on": "1982-01-01"}}, "classification": "Low income"}), "")
	c := s.client(id)
	if words(c["version"], c["client"].(object)["level"], c["client"].(object)["mobile"], c["risk_reasons"], texts(c["next_level"], "need")) != "2 2 +••••••••3344 [Much cash (15) New client (5)] signature" {
		t.Errorf("after the change: %v", c)
	}
	s.put(path, with(details(nil), object{"version": 1}), "changed_meanwhile")
	s.put(path, details(object{"mobile": ""}), "client_incomplete")
	s.put(path, details(object{"office_id": piassa}), "office_stays")
	s.put(path, details(object{"company": object{"name": "Ayele Trading"}}), "person_or_company")
	s.put("/clients/"+newID(), with(details(nil), object{"version": 0}), "not_found")

	// A new photo takes the place of the old one; an old paper stays to see.
	photo := newID()
	s.put(path+"/papers/"+photo, s.paper("photo", nil), "")
	s.put(path+"/papers/"+newID(), s.paper("signature", object{"files": []any{s.upload("s.pdf", "%PDF-1.7", "")}}), "one_picture")
	s.put(path+"/papers/"+newID(), s.paper("signature", nil), "")
	card := c["papers"].([]any)[0].(object)["id"].(string)
	files := []any{c["papers"].([]any)[0].(object)["files"].([]any)[0].(object)["id"]}
	s.put(path+"/papers/"+card, object{"version": 1, "kind": "identity", "type": "Kebele ID", "files": files, "status": "active", "valid_until": "2027-01-10"}, "")
	if c = s.client(id); texts(c["papers"], "status") != "active, active, active, old" || c["client"].(object)["level"] != number(3) || c["client"].(object)["paper_until"] != "2027-01-10" {
		t.Errorf("papers: %v", c["papers"])
	}
	if got := s.read(path + "/full-numbers"); texts(got["papers"], "number") != "AA-1" {
		t.Errorf("the number of the paper: %v", got)
	}
	if got := s.read("/clients/summary")["paper_due"]; got != number(1) {
		t.Errorf("papers that end: %v", got)
	}
	if got := texts(s.items("/clients?due=paper"), "name"); got != "Marta Ayele" {
		t.Errorf("papers that end: %s", got)
	}
	s.put(path+"/papers/"+card, object{"version": 2, "kind": "identity", "type": "Kebele ID", "files": files, "status": "old"}, "")
	if c = s.client(id); c["client"].(object)["level"] != number(1) || c["client"].(object)["paper_until"] != nil {
		t.Errorf("without the ID: %v", c["client"])
	}

	// Notes and history.
	s.does(path+"/notes", object{"text": "Comes on Mondays.\nSpeaks French."}, "")
	if n := s.items(path + "/notes")[0].(object); n["text"] != "Comes on Mondays.\nSpeaks French." || n["by"] != "abel desta" {
		t.Errorf("the note: %v", n)
	}
	if got := texts(s.items(path+"/history"), "action_text"); !strings.HasPrefix(got, "Write a note about a client, Add or replace papers, photo and signature of a client") || !strings.HasSuffix(got, "Register a new client") {
		t.Errorf("the history: %s", got)
	}

	// Who looks after the client.
	sara, kidist := s.employee("Sara", bole), s.employee("Kidist", piassa)
	s.does(path+"/staff", object{"version": s.version(id), "staff_id": kidist}, "other_office")
	s.does(path+"/staff", object{"version": s.version(id), "staff_id": sara}, "")
	s.does(path+"/staff", object{"version": s.version(id), "staff_id": sara}, "same")
	if got := names(s.items("/clients?staff=" + sara)); got != "Marta Ayele" {
		t.Errorf("clients of Sara: %s", got)
	}

	// The office that gets the client says yes (A1.3).
	_, manager, _ := s.staffOf(piassa, "piassa")
	officer, near, _ := s.staffOf(bole, "bole")
	alone := officer.alone()
	if got := names(officer.items("/office-names?with_clients=true")); got != "Bole, Piassa" {
		t.Errorf("offices to choose: %s", got)
	}
	move := object{"version": s.version(id), "office_id": piassa, "reason": "Lives there now"}
	officer.does(path+"/office", with(move, object{"office_id": bole}), "same")
	officer.does(path+"/office", with(move, object{"office_id": s.top()}), "office_without_clients")
	request := alone.waits("POST", path+"/office", move)
	near.says(request, "approve", "", 403, "not_allowed")
	manager.says(request, "approve", "", 200, "approved")
	officer.ask("GET", path, nil, "outside_office")
	c = manager.client(id)
	if c["client"].(object)["office"].(object)["name"] != "Piassa" || c["client"].(object)["staff"] != nil || texts(c["staff_history"], "name") != "Piassa, Sara Test, Bole" {
		t.Errorf("after the move: %v", c)
	}

	// Closing: nothing may be left.
	status := func(status, reason string) object {
		return object{"version": s.version(id), "status": status, "reason": reason}
	}
	s.copy.db.Exec(t, `CREATE TABLE public.holds (client uuid)`)
	s.copy.db.Exec(t, `GRANT SELECT ON public.holds TO PUBLIC`)
	s.copy.db.Exec(t, `INSERT INTO public.holds VALUES ($1)`, id)
	if a := s.does(path+"/status", status("closed", "Moved away"), "client_holds"); !strings.Contains(words(a["message"]), "savings account 000000812 has 100.00") {
		t.Errorf("why not: %v", a)
	}
	s.copy.db.Exec(t, `DELETE FROM public.holds`)
	s.does(path+"/status", status("closed", "No reason"), "not_in_list")
	s.does(path+"/status", status("rejected", "Wrong data"), "status_wrong")
	s.does(path+"/status", status("closed", "Moved away"), "")
	s.put(path, details(nil), "client_over")
	if got := s.items("/clients"); len(got) != 0 {
		t.Errorf("a closed client is in the list: %v", got)
	}
	if got := names(s.items("/clients?status=closed")); got != "Marta Ayele" {
		t.Errorf("closed clients: %s", got)
	}
	s.does(path+"/status", status("active", "Came back"), "")
	if c = s.client(id); c["client"].(object)["status"] != "active" || c["closed_on"] != nil {
		t.Errorf("opened again: %v", c)
	}
}

// holdsMoney stands for the savings accounts, which come later.
func holdsMoney(ctx context.Context, q database.Querier, client uuid.UUID) (list []string, err error) {
	var there bool
	err = q.QueryRow(ctx, `SELECT to_regclass('public.holds') IS NOT NULL`).Scan(&there)
	if err == nil && there {
		err = q.QueryRow(ctx, `SELECT coalesce(array_agg('savings account 000000812 has 100.00'::text), '{}') FROM public.holds WHERE client = $1`, client).Scan(&list)
	}
	return list, err
}

func (s tester) employee(first, office string) string {
	s.t.Helper()
	id := newID()
	s.put("/employees/"+id, object{"version": 0, "first_name": first, "last_name": "Test", "office_id": office, "loan_officer": true, "joined_on": "2020-01-01", "status": "active"}, "")
	return id
}

func TestJoinTwoRecords(t *testing.T) {
	t.Parallel()
	s, bole := withClients(t, "2026-12-24")
	first := person(bole, "Marta", "Ayele", "0911223344", nil)
	first["papers"] = attached(s.idCard("AA-1"), s.paper("photo", nil))
	stays := s.registers(first)
	second := person(bole, "Martha", "Ayele", "0911223355", nil)
	second["papers"] = attached(s.paper("identity", object{"type": "National ID", "number": "N-1001"}), s.paper("photo", nil), s.paper("address", nil))
	goes := s.registers(with(second, object{"seen": []any{stays}}))
	s.does("/clients/"+goes+"/notes", object{"text": "About the second record"}, "")
	company := object{"client": object{"version": 0, "office_id": bole, "mobile": "0911223366", "company": object{"name": "Ayele Trading", "legal_form": "Partnership", "business_line": "Trade"},
		"addresses": []any{object{"type": "business", "current": true, "city": "Addis Ababa"}}, "owners": []any{object{"id": newID(), "name": "Marta Ayele", "share": "100", "controls": true, "client_id": stays}}},
		"papers": attached(s.paper("identity", object{"type": "Tax number", "number": "T-1"}))}
	firm := s.registers(company)
	if n := s.client(firm)["client"].(object); n["number"] != "CO00000001" || n["level"] != number(2) {
		t.Errorf("the company: %v", n)
	}

	join := func(into string) object {
		return object{"version": s.version(goes), "into": into, "reason": "Registered twice"}
	}
	s.does("/clients/"+goes+"/merge", join(goes), "same")
	s.does("/clients/"+goes+"/merge", join(firm), "other_kind")
	s.does("/clients/"+goes+"/merge", join(newID()), "not_found")
	s.does("/clients/"+goes+"/merge", join(stays), "")
	old, now := s.client(goes), s.client(stays)
	if old["client"].(object)["status"] != "merged" || old["merged_into"].(object)["id"] != stays || old["may_decide"] != false {
		t.Errorf("the record that went: %v", old)
	}
	if texts(now["merged_from"], "name") != "Martha Ayele, 000000002" || texts(now["papers"], "status") != "active, active, active, active, old" || texts(s.items("/clients/"+stays+"/notes"), "text") != "About the second record" {
		t.Errorf("the record that stays: %v", now)
	}
	photo := now["papers"].([]any)[4].(object)["files"].([]any)[0].(object)["id"].(string)
	if code, _ := s.file("GET", "/clients/"+stays+"/files/"+photo, ""); code != 200 {
		t.Errorf("a photo of the other record: %d", code)
	}
	// The old number, phone and paper lead to the record that stays.
	for _, search := range []string{"000000002", "0911223355", "N-1002", "n1001"} {
		want := "000000001"
		if search == "N-1002" {
			want = ""
		}
		if got := texts(s.items("/search?search="+search), "number"); got != want {
			t.Errorf("%s leads to %q", search, got)
		}
	}
	s.does("/clients/"+goes+"/notes", object{"text": "More"}, "client_merged")
	s.does("/clients/"+goes+"/status", object{"version": old["version"], "status": "active", "reason": "Again"}, "client_merged")
}

func TestWatchLists(t *testing.T) {
	t.Parallel()
	s, bole := withStaff(t, "2026-12-24")
	lists := s.read("/watch-lists")
	if words(lists["rules"], lists["open"]) != "map[least:85 version:0] 0" || texts(lists["items"], "names") != "0, 3" {
		t.Errorf("the lists: %v", lists)
	}
	officer, manager, _ := s.staffOf(bole, "bole")
	_, code := s.newUser("rahel.watch", object{"roles": []any{s.as("Compliance officer")}})
	rahel := s.begin("rahel.watch", code)
	_, code = s.newUser("dawit.watch", object{"roles": []any{s.as("Compliance officer")}})
	dawit := s.begin("dawit.watch", code)
	rahel.second = &dawit
	officer.refused("/watch-hits", "not_allowed")

	// A name like one on the list: the branch only learns that it is under
	// review, and the client waits.
	form := person(bole, "Oscar", "Badman", "0911000001", object{"person": object{"first_name": "Oscar", "middle_name": "Example", "last_name": "Badman", "born_on": "1958-01-01", "gender": "Male"}})
	if said := officer.ask("POST", "/clients/check", form, ""); said["review"] != true {
		t.Errorf("the check: %v", said)
	}
	oscar := officer.registers(form)
	if c := officer.client(oscar); c["client"].(object)["status"] != "pending" || c["active_on"] != nil {
		t.Errorf("the client: %v", c)
	}
	open := rahel.items("/watch-hits")
	if len(open) != 1 {
		t.Fatalf("open questions: %v", open)
	}
	hit := open[0].(object)
	alike := hit["alike"].(object)
	if words(hit["name"], hit["client_number"], alike["percent"], alike["differs"], alike["list_kind"]) != "Oscar Example Badman 000000001 100 [country] sanctions" {
		t.Errorf("what was found: %v", hit)
	}
	path := "/watch-hits/" + hit["id"].(string)
	request := rahel.alone().waits("POST", path+"/decision", object{"decision": "cleared", "reason": "Another year and town of birth"})
	rahel.says(request, "approve", "", 409, "own_request")
	manager.says(request, "approve", "", 403, "not_allowed")
	if w := rahel.read(path)["hit"].(object)["waits"]; w == nil {
		t.Error("the question does not show that a decision waits")
	}
	dawit.says(request, "approve", "", 200, "approved")
	c := officer.client(oscar)
	if c["client"].(object)["status"] != "active" || words(c["risk_reasons"]) != "[New client (5)]" {
		t.Errorf("after the decision: %v", c)
	}
	for _, who := range []tester{officer, s} {
		if text := string(jsonOf(t, who.items("/clients/"+oscar+"/history"))); strings.Contains(text, "watch") || strings.Contains(text, "rahel") || !strings.Contains(text, "Check by the compliance office") {
			t.Errorf("the history says too much: %s", text)
		}
	}
	if d := rahel.read(path); d["decided_by"] != "rahel watch" || d["reason"] != "Another year and town of birth" {
		t.Errorf("the decision: %v", d)
	}
	rahel.does(path+"/decision", object{"decision": "cleared", "reason": "Again"}, "decided_already")
	// The same answer counts on.
	officer.put("/clients/"+oscar, with(officer.client(oscar)["details"].(object), object{"classification": "Regular"}), "")
	if len(rahel.items("/watch-hits")) != 0 {
		t.Error("the same question came twice")
	}

	// It is that person: no client.
	form = person(bole, "Bekele", "Sample", "0911000002", object{"person": object{"first_name": "Bekele", "middle_name": "Danger", "last_name": "Sample", "born_on": "1980-02-02", "gender": "Male"}})
	bekele := officer.registers(form)
	hit = rahel.items("/watch-hits?search=danger")[0].(object)
	rahel.does("/watch-hits/"+hit["id"].(string)+"/decision", object{"decision": "confirmed", "reason": "Same day of birth"}, "")
	if c := officer.client(bekele); c["client"].(object)["status"] != "rejected" || c["reason"] != "Compliance office" {
		t.Errorf("a confirmed client: %v", c["client"])
	}
	again := func() object { return object{"version": s.version(bekele), "status": "active", "reason": "Please"} }
	s.does("/clients/"+bekele+"/status", again(), "client_refused")
	rahel.does("/watch-hits/"+hit["id"].(string)+"/decision", object{"decision": "cleared", "reason": "The passport shows somebody else"}, "")
	s.does("/clients/"+bekele+"/status", again(), "")

	// A changed list: only what changed is shown, and everybody is compared.
	marta := officer.registers(person(bole, "Marta", "Ayele", "0911000003", nil))
	list := s.watchList(sanctionsList)
	xml := `<?xml version="1.0"?><CONSOLIDATED_LIST><INDIVIDUALS><INDIVIDUAL><DATAID>1</DATAID><REFERENCE_NUMBER>S-1</REFERENCE_NUMBER><FIRST_NAME>Oskar</FIRST_NAME><SECOND_NAME>Example</SECOND_NAME><THIRD_NAME>Badman</THIRD_NAME>` +
		`<COMMENTS1>Another note.</COMMENTS1><INDIVIDUAL_ALIAS><ALIAS_NAME>Oscar Exampel Badman</ALIAS_NAME></INDIVIDUAL_ALIAS><NATIONALITY><VALUE>Syrian Arab Republic</VALUE></NATIONALITY><INDIVIDUAL_DATE_OF_BIRTH><DATE>1957-03-10</DATE></INDIVIDUAL_DATE_OF_BIRTH></INDIVIDUAL>` +
		`<INDIVIDUAL><DATAID>4</DATAID><REFERENCE_NUMBER>S-4</REFERENCE_NUMBER><FIRST_NAME>Marta</FIRST_NAME><SECOND_NAME>Ayele</SECOND_NAME></INDIVIDUAL></INDIVIDUALS>` +
		`<ENTITIES><ENTITY><DATAID>2</DATAID><REFERENCE_NUMBER>S-2</REFERENCE_NUMBER><FIRST_NAME>Evil Trading Company</FIRST_NAME></ENTITY></ENTITIES></CONSOLIDATED_LIST>`
	status, body := rahel.file("POST", "/watch-lists/"+list+"/files?name=un.xml", xml)
	var load object
	if err := json.Unmarshal([]byte(body), &load); err != nil || status != 200 || words(load["names"], load["added"], load["changed"], load["removed"], load["state"]) != "3 1 2 1 ready" {
		t.Fatalf("the new file: %d %s", status, body)
	}
	if status, body := rahel.file("POST", "/watch-lists/"+list+"/files?name=x.xml", "<html></html>"); status != 422 || !strings.Contains(body, "not the list of the United Nations") {
		t.Errorf("another XML file: %d %s", status, body)
	}
	if status, body := rahel.file("POST", "/watch-lists/"+list+"/files?name=x.csv", "City;Country\nBole;ET\n"); status != 422 || !strings.Contains(body, "at least Name") {
		t.Errorf("a table without names: %d %s", status, body)
	}
	if d := rahel.read("/watch-loads/" + load["id"].(string)); texts(d["some"], "what") != "added, changed, changed, removed" {
		t.Errorf("the differences: %v", d["some"])
	}
	if got := rahel.ask("POST", "/watch-names/check", object{"name": "Marta Ayele"}, "")["items"].([]any); len(got) != 0 {
		t.Errorf("a file counts before anybody agreed: %v", got)
	}
	file := "/watch-loads/" + load["id"].(string)
	request = rahel.alone().waits("POST", file+"/use", nil)
	if rahel.read(file)["load"].(object)["waits"] == nil {
		t.Error("the file does not show that somebody asked to use it")
	}
	dawit.says(request, "approve", "", 200, "approved")
	rahel.does(file+"/use", nil, "load_old")
	if got := rahel.ask("POST", "/watch-names/check", object{"name": "marta ayyele"}, "")["items"].([]any); len(got) != 1 {
		t.Errorf("the name is not found: %v", got)
	}
	if got := texts(rahel.items("/watch-lists/"+list+"/loads"), "state"); got != "in_use, replaced" {
		t.Errorf("the files: %s", got)
	}
	s.worksOnClients()
	if round := s.read("/watch-lists")["round"].(object); round["checked"] != number(3) || round["ended_at"] == nil {
		t.Errorf("the comparison of all: %v", round)
	}
	if c := officer.client(marta); c["client"].(object)["status"] != "active" {
		t.Errorf("an active client goes on until somebody decides: %v", c["client"])
	}
	if got := rahel.items("/watch-hits"); len(got) != 1 || got[0].(object)["client_id"] != marta {
		t.Fatalf("open questions after the change: %v", got)
	}
	if got := rahel.notices(); !strings.Contains(got, "Names on a watch list") {
		t.Errorf("the compliance office heard nothing: %s", got)
	}

	// Somebody who has accounts already stays a client, with a high risk that
	// nobody can lower by hand.
	path = "/watch-hits/" + rahel.items("/watch-hits")[0].(object)["id"].(string)
	rahel.does(path+"/decision", object{"decision": "confirmed", "reason": "Same phone"}, "")
	c = officer.client(marta)
	if words(c["client"].(object)["status"], c["client"].(object)["risk"], c["risk_reasons"]) != "active high [New client (5) Compliance office]" {
		t.Errorf("an active client on the list: %v", c)
	}
	s.does("/clients/"+marta+"/risk", object{"version": s.version(marta), "risk": "low", "reason": "A good client"}, "client_refused")
	rahel.does(path+"/decision", object{"decision": "cleared", "reason": "A mistake, the phone is another one"}, "")
	if c := officer.client(marta); c["client"].(object)["risk"] != "low" || words(c["risk_reasons"]) != "[New client (5)]" {
		t.Errorf("after the mistake: %v", c)
	}

	// People with a public office may come, with a closer look.
	rahel.useNames(officeList, "Name;Position\nHana Girma Minister;Minister of samples\n")
	s.worksOnClients()
	hana := officer.registers(person(bole, "Hana", "Minister", "0911000004", object{"person": object{"first_name": "Hana", "middle_name": "Girma", "last_name": "Minister", "born_on": "1970-02-02", "gender": "Female"}}))
	hit = rahel.items("/watch-hits?search=hana")[0].(object)
	rahel.does("/watch-hits/"+hit["id"].(string)+"/decision", object{"decision": "confirmed", "reason": "It is the minister"}, "")
	if c := officer.client(hana); c["client"].(object)["status"] != "active" || c["public_office"] != true || c["client"].(object)["risk"] != "medium" || c["client"].(object)["check_on"] != "2028-12-24" {
		t.Errorf("somebody with a public office: %v", c)
	}

	// Another border, a list of one's own, and a list that is closed.
	rahel.put("/watch-rules", object{"version": 0, "least": 75}, "")
	rahel.put("/watch-rules", object{"version": 0, "least": 80}, "changed_meanwhile")
	own := newID()
	mine := object{"version": 0, "name": "Our own list", "kind": "own", "needed": false, "status": "active"}
	waiting := rahel.alone().waits("PUT", "/watch-lists/"+own, mine)
	dawit.says(waiting, "approve", "", 200, "approved")
	rahel.put("/watch-lists/"+newID(), mine, "name_used")
	rahel.useNames("Our own list", "Full name\nAbebe Fraud\n")
	version := func() any {
		for _, l := range s.items("/watch-lists") {
			if l.(object)["id"] == own {
				return l.(object)["version"]
			}
		}
		return nil
	}
	rahel.put("/watch-lists/"+own, with(mine, object{"version": version(), "status": "closed"}), "")
	if got := rahel.ask("POST", "/watch-names/check", object{"name": "Abebe Fraud"}, "")["items"].([]any); len(got) != 0 {
		t.Errorf("a closed list still counts: %v", got)
	}
	abebe := officer.registers(person(bole, "Abebe", "Fraud", "0911000005", nil))
	rahel.put("/watch-lists/"+own, with(mine, object{"version": version()}), "")
	s.worksOnClients()
	if got := rahel.items("/watch-hits?search=abebe"); len(got) != 1 || got[0].(object)["client_id"] != abebe {
		t.Errorf("open again: %v", got)
	}
}

// worksOnClients does the background work of a server until nothing is left.
func (s tester) worksOnClients() {
	s.t.Helper()
	for range 3 {
		if err := s.app.workOnClients(ctx, s.in(), time.Now().Add(20*time.Second)); err != nil {
			s.t.Fatal(err)
		}
	}
}

func TestLevelsAndRisk(t *testing.T) {
	t.Parallel()
	s, bole := withClients(t, "2026-12-24")
	rules, risk := s.read("/client-rules"), s.read("/client-risk-rules")
	if texts(rules["levels"], "name") != "Phone only, ID checked, Full check" || risk["high_from"] != number(60) {
		t.Errorf("the first rules: %v %v", rules, risk)
	}
	marta := s.registers(person(bole, "Marta", "Ayele", "0911000001", nil))

	// A company without its real owners is no client (A15.1).
	firm := func(owners ...any) object {
		return object{"client": object{"version": 0, "office_id": bole, "mobile": "0911000009", "company": object{"name": "Addis Spices", "legal_form": "Share company", "business_line": "Trade"},
			"addresses": []any{object{"type": "business", "current": true, "city": "Addis Ababa"}}, "owners": append([]any{}, owners...)},
			"papers": attached(s.paper("identity", object{"type": "Tax number", "number": "T-77"}))}
	}
	owner := object{"id": newID(), "name": "Tesfaye Alemu", "share": "20", "controls": false, "country": "ET"}
	s.does("/clients/"+newID()+"/registration", firm(), "client_incomplete")
	s.does("/clients/"+newID()+"/registration", firm(owner), "real_owner_missing")
	s.does("/clients/"+newID()+"/registration", firm(with(owner, object{"share": "70"}), object{"id": newID(), "name": "Hana Girma", "share": "40", "controls": false}), "share_wrong")
	s.does("/clients/"+newID()+"/registration", firm(with(owner, object{"client_id": newID(), "controls": true})), "not_found")
	addis := s.registers(firm(with(owner, object{"share": "60", "country": "KE"})))
	if c := s.client(addis); words(c["client"].(object)["level"], c["risk_reasons"], c["client"].(object)["risk"]) != "2 [From abroad (20) Company (10) New client (5)] medium" {
		t.Errorf("the company: %v", c)
	}

	// Somebody from abroad needs a paper that counts abroad.
	john := person(bole, "John", "Smith", "0911000002", object{"person": object{"first_name": "John", "last_name": "Smith", "born_on": "1980-01-01", "gender": "Male", "citizenship": "GB"}})
	john["papers"] = attached(s.idCard("AB-1"), s.paper("photo", nil))
	if said := s.ask("POST", "/clients/check", john, ""); said["level"] != number(1) || texts(said["next_level"], "text") != "Identity: Passport" {
		t.Errorf("from abroad: %v", said)
	}
	john["papers"] = attached(s.paper("identity", object{"type": "Passport", "number": "123456789", "country": "GB"}), s.paper("photo", nil))
	if said := s.ask("POST", "/clients/check", john, ""); said["level"] != number(2) {
		t.Errorf("with a passport: %v", said)
	}

	// The level of risk by hand, and back to the rules.
	path := "/clients/" + marta
	s.does(path+"/risk", object{"version": s.version(marta), "risk": "high", "reason": "Large sums without a source"}, "")
	if c := s.client(marta); c["client"].(object)["risk"] != "high" || c["risk_by_hand"] != true || c["client"].(object)["check_on"] != "2027-12-24" {
		t.Errorf("by hand: %v", c)
	}
	if got := names(s.items("/clients?risk=high")); got != "Marta Ayele" {
		t.Errorf("high risk: %s", got)
	}
	s.does(path+"/risk", object{"version": s.version(marta), "reason": "The papers are here"}, "")
	if c := s.client(marta); c["client"].(object)["risk"] != "low" || c["risk_by_hand"] != false {
		t.Errorf("by the rules again: %v", c)
	}

	// The next check of the data.
	s.moveBusinessDate("2029-12-24")
	if got := names(s.items("/clients?due=check")); got != "Addis Spices, Marta Ayele" {
		t.Errorf("due for a check: %s", got)
	}
	if n := s.read("/clients/summary"); words(n["check_due"], n["joined"], n["active"]) != "2 0 2" {
		t.Errorf("the numbers: %v", n)
	}
	s.does(path+"/look", object{"version": s.version(marta), "note": "Came with all papers"}, "")
	if c := s.client(marta); c["looked_on"] != "2029-12-24" || c["client"].(object)["check_on"] != "2032-12-24" || len(c["risk_reasons"].([]any)) != 0 {
		t.Errorf("looked at again: %v", c)
	}

	// New rules count for everybody who is there already.
	levels := rules["levels"].([]any)
	change := func(more object) object { return with(s.read("/client-rules"), more) }
	third := func(more object) []any { return []any{levels[0], levels[1], with(levels[2].(object), more)} }
	s.put("/client-rules", change(object{"levels": []any{with(levels[0].(object), object{"person": []any{"phone", "owners"}}), levels[1], levels[2]}}), "need_wrong")
	s.put("/client-rules", change(object{"levels": []any{levels[0], with(levels[1].(object), object{"company": []any{"phone", "gender"}}), levels[2]}}), "need_wrong")
	s.put("/client-rules", change(object{"levels": third(object{"most": "5"})}), "amount_wrong")
	s.put("/client-rules", change(object{"levels": third(object{"person": []any{"phone"}})}), "need_wrong")
	s.put("/client-rules", change(object{"least_company": 1}), "need_wrong")
	s.put("/client-rules", change(object{"levels": []any{levels[0], with(levels[1].(object), object{"person": []any{"phone"}}), with(levels[2].(object), object{"person": []any{"phone", "address"}})}}), "")
	s.put("/client-risk-rules", with(risk, object{"high_from": 20}), "order_wrong")
	s.put("/client-risk-rules", with(risk, object{"months_high": 30}), "order_wrong")
	s.put("/client-risk-rules", with(risk, object{"medium_from": 10, "high_from": 30}), "")
	if c := s.client(marta)["client"].(object); c["level"] != number(1) {
		t.Errorf("before the work: %v", c)
	}
	s.worksOnClients()
	if c := s.client(marta)["client"].(object); c["level"] != number(2) {
		t.Errorf("the new level: %v", c)
	}
	if c := s.client(addis)["client"].(object); c["risk"] != "high" {
		t.Errorf("the new risk: %v", c)
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM platform.audit_line WHERE action = 'clients.rule.apply'`); n != 2 {
		t.Errorf("%d clients changed by the rules", n)
	}
	// What everybody needs from now on stops only new clients.
	s.put("/client-rules", change(object{"person": []any{"gender", "marital_status"}}), "")
	s.does("/clients/"+newID()+"/registration", person(bole, "Hana", "Girma", "0911000003", nil), "client_incomplete")
	s.put(path, with(s.client(marta)["details"].(object), object{"classification": "Regular"}), "")
}

func TestFindClients(t *testing.T) {
	t.Parallel()
	s, bole := withClients(t, "2026-12-24")
	piassa := s.office("Piassa", "PI", "Branch", s.top())
	add := func(office, first, last, local string) string {
		return s.registers(person(office, first, last, nextPhone(), object{"person": object{"first_name": first, "last_name": last, "local_name": local, "born_on": fmt.Sprintf("19%02d-01-02", 40+pictures.Add(1)%50), "gender": "Female"}}))
	}
	add(bole, "Marta", "Ayele", "ማርታ አየለ")
	add(bole, "Tesfaye", "Alemu", "ተስፋዬ ዓለሙ")
	add(bole, "Hiwot", "Tadesse", "")
	add(piassa, "Tsegaye", "Marta", "")
	for search, want := range map[string]string{"marta": "Marta Ayele, Tsegaye Marta", "ayele+mar": "Marta Ayele", "ma": "", "ma+ayele": "Marta Ayele", "nobody": "", "%E1%8A%A0%E1%8B%A8%E1%88%88": "Marta Ayele",
		"%E1%8B%93%E1%88%88%E1%88%99": "Tesfaye Alemu", "%25%25%25": "", "000000003": "Hiwot Tadesse", "tad'esse": "Hiwot Tadesse"} {
		if got := names(s.items("/search?search=" + search)); got != want {
			t.Errorf("%s finds %q, not %q", search, got, want)
		}
	}
	if s.read("/search?search=ma")["more"] != true {
		t.Error("a short word does not say that more letters are needed")
	}
	page := s.read("/clients?limit=2&below=" + bole)
	if names(page["items"].([]any)) != "Hiwot Tadesse, Marta Ayele" || page["count"] != number(3) {
		t.Errorf("the first page: %v", page)
	}
	if got := names(s.items("/clients?limit=2&below=" + bole + "&cursor=" + page["next"].(string))); got != "Tesfaye Alemu" {
		t.Errorf("the second page: %s", got)
	}
	for choice, want := range map[string]string{"search=tes": "Tesfaye Alemu", "search=al": "Tesfaye Alemu", "search=al+te": "Tesfaye Alemu", "search=le": "", "staff=nobody&search=marta": "Marta Ayele, Tsegaye Marta", "kind=company": "", "status=pending": "", "public_office=true": ""} {
		if got := names(s.items("/clients?" + choice)); got != want {
			t.Errorf("%s: %q, not %q", choice, got, want)
		}
	}
	s.ask("GET", "/clients?staff=x", nil, "field_wrong")

	// Extra fields, also one that must be there from the start.
	shoes := s.add("/forms/data_table", "Uniform", object{"belongs_to": "client", "client_kind": "person", "columns": []object{{"name": "Shoe size", "type": "number", "required": true, "in_list": true}}}, nil)
	visits := s.add("/forms/data_table", "Visit", object{"belongs_to": "client", "client_kind": "all", "many": true, "columns": []object{{"name": "Seen", "type": "text", "length": 40}}}, nil)
	s.add("/forms/data_table", "Licence", object{"belongs_to": "client", "client_kind": "company", "columns": []object{{"name": "Ends", "type": "date", "required": true}}}, nil)
	form := person(bole, "Hana", "Girma", nextPhone(), nil)
	if got := texts(s.read("/client-form?office=" + bole)["tables"], "kind"); got != "company, person, all" {
		t.Errorf("tables of the form: %s", got)
	}
	id := newID()
	s.does("/clients/"+id+"/registration", form, "field_missing")
	extra := func(content object) object {
		return with(form, object{"extra": []any{object{"table": shoes, "row": id, "content": content}, object{"table": visits, "row": newID(), "content": object{"c1": "At the market"}}}})
	}
	s.does("/clients/"+id+"/registration", extra(object{"c1": "large"}), "number_wrong")
	s.does("/clients/"+id+"/registration", extra(object{"c1": 38}), "")
	path := "/clients/" + id + "/extra-fields"
	if got := texts(s.items(path), "name"); got != "Uniform, Visit" {
		t.Errorf("extra fields: %s", got)
	}
	s.put(path+"/"+shoes+"/"+id, object{"version": 1, "content": object{"c1": 39}}, "")
	s.put(path+"/"+visits+"/"+newID(), object{"version": 0, "content": object{"c1": "At home"}}, "")
	s.put(path+"/"+shoes+"/"+newID(), object{"version": 0, "content": object{"c1": 40}}, "not_found")
	if page := s.read("/clients?search=hana"); texts(page["extra_columns"], "name") != "Shoe size" || page["items"].([]any)[0].(object)["extra"].(object)[shoes+".c1"] != "39" {
		t.Errorf("the column in the list: %v", page)
	}
}

// An office with clients keeps them.
func TestOfficesWithClients(t *testing.T) {
	t.Parallel()
	s, bole := withClients(t, "2026-12-24")
	s.put("/offices/"+bole+"/closing", object{"version": 1}, "")
	bole = s.office("Bole two", "B2", "Branch", s.top())
	id := s.registers(person(bole, "Marta", "Ayele", "0911000001", nil))
	s.put("/levels/"+s.level("Branch"), object{"version": 1, "name": "Branch", "position": 3, "holds_clients": false}, "clients_left")
	s.put("/offices/"+bole+"/closing", object{"version": 1}, "office_in_use")
	s.does("/clients/"+id+"/status", object{"version": 1, "status": "closed", "reason": "Moved away"}, "")
	s.put("/offices/"+bole+"/closing", object{"version": 1}, "")
}

// Names that are common in Ethiopia, the most common ones first.
const common = "Abebe Tesfaye Almaz Bekele Tigist Kebede Mohammed Getachew Hana Dawit Mulugeta Haile Girma Alemu Meseret Tadesse Selam Yonas Ahmed Solomon Genet Assefa Daniel Marta Ayele Fatuma Worku Desta " +
	"Sara Birhanu Aster Negash Lemma Hiwot Samuel Tsegaye Rahel Bogale Zewdu Ali Eden Shiferaw Senait Belay Kidist Demissie Ibrahim Yohannes Bethlehem Mengistu Hussen Liya Teshome Aida Fikadu Chaltu " +
	"Dereje Lemlem Gebre Amina Wondimu Sosina Tolera Kalkidan Negussie Zahra Eshetu Mahlet Gemechu Saba Tilahun Hawa Regassa Netsanet Fikre Meron Abdi Weynshet Zeleke Yordanos Kassa Firehiwot Mekonnen Nardos " +
	"Ayana Zinash Tariku Mihret Asfaw Bezawit Endale Seble Jemal Tizita Gizaw Birtukan Melaku Helen Nigussie Roman Berhe Kokeb Hagos Winta Tekle Semira Gebremariam Lidya Woldemichael Feven Kiros Mimi Araya Konjit"

// checkAbout gives the name of the check of clients that speaks of a column.
func (s tester) checkAbout(column string) (name string) {
	s.t.Helper()
	if err := s.copy.db.Owner.QueryRow(ctx, `SELECT conname FROM pg_constraint WHERE conrelid = 'clients.client'::regclass AND contype = 'c' AND position($1 IN pg_get_constraintdef(oid)) > 0`, column).Scan(&name); err != nil {
		s.t.Fatal(err)
	}
	return name
}

// TestManyClients measures the search. With TEST_CLIENTS=10000000 it is the
// size that the system is built for; the answers must come within 2 seconds
// (A1.1), and a new watch list must reach everybody within a day (A15.2).
func TestManyClients(t *testing.T) {
	t.Parallel()
	count := 20_000
	if n, err := strconv.Atoi(os.Getenv("TEST_CLIENTS")); err == nil {
		count = n
	}
	s, bole := withStaff(t, "2026-12-24")
	form := person(bole, "Marta", "Ayele", "0911223344", nil)
	form["papers"] = attached(s.idCard("AA-0012345"), s.paper("photo", nil))
	s.registers(form)
	officer, _, _ := s.staffOf(bole, "bole")
	var offices strings.Builder
	offices.WriteString("Code,Name,Level,Belongs to,Opened on\n")
	for n := range min(799, count/1000) {
		fmt.Fprintf(&offices, "B%d,Branch %d,Branch,DE,2020-01-01\n", n, n)
	}
	f := s.uploads("offices", "offices.csv", offices.String(), "")
	s.does("/imports/"+idOf(f)+"/load", old("Records", words(f["file"].(object)["records"])), "")
	s.untilState(idOf(f), "done")

	at := time.Now()
	took := func(what string) time.Duration {
		d := time.Since(at)
		t.Logf("%s: %v", what, d.Round(time.Millisecond))
		at = time.Now()
		return d
	}
	conn := s.copy.db.Owner
	run := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(ctx, sql, args...); err != nil {
			t.Fatal(sql, err)
		}
	}
	var dropped, indexes []string
	if err := conn.QueryRow(ctx, `SELECT array_agg(indexname::text), array_agg(indexdef) FROM pg_indexes WHERE schemaname = 'clients' AND tablename = 'client' AND indexname <> 'client_pkey'`).Scan(&dropped, &indexes); err != nil {
		t.Fatal(err)
	}
	run(`SET statement_timeout = 0; SET maintenance_work_mem = '1GB'; SET synchronous_commit = off; ALTER TABLE clients.client DISABLE TRIGGER count_total`)
	// Only the program can seal a phone number, so these have only what the
	// search needs. The other sealed field makes them as large as real ones.
	run(`ALTER TABLE clients.client DROP CONSTRAINT ` + s.checkAbout("mobile_search"))
	run(`DROP INDEX clients.` + strings.Join(dropped, ", clients."))
	run(`
		INSERT INTO clients.client (id, kind, number, office_id, status, name, normal, born_on, email, mobile_search, details, level, risk, risk_reasons, looked_on, check_on, registered_on, active_on, version, change_id)
		SELECT uuidv7(), 'person', lpad((n + 1000)::text, 9, '0'), o[1 + n % cardinality(o)], 'active', first || ' ' || father || ' ' || grandfather, lower(first || ' ' || father || ' ' || grandfather), born,
			decode(md5(n::text) || md5('a' || n) || md5('b' || n), 'hex'), sha256(('+2519' || lpad(n::text, 8, '0'))::bytea),
			jsonb_build_object('person', jsonb_build_object('first_name', first, 'middle_name', father, 'last_name', grandfather, 'born_on', born, 'gender', 'Female'), 'language', 'am',
				'addresses', jsonb_build_array(jsonb_build_object('type', 'home', 'current', true, 'areas', jsonb_build_array('Addis Ababa', 'Bole', 'Woreda 3', 'Kebele 14'), 'street', 'Street ' || n))),
			1, 'low', '{New client (5)}', '2026-01-01', date '2027-01-01' + n % 1000, '2026-01-01', '2026-01-01', 1, (SELECT id FROM platform.change LIMIT 1)
		FROM (SELECT n, date '1945-01-01' + (random() * 22000)::integer AS born, w[1 + floor(power(random(), 2) * cardinality(w))::integer] AS first,
			w[1 + floor(power(random(), 2) * cardinality(w))::integer] AS father, w[1 + floor(power(random(), 2) * cardinality(w))::integer] AS grandfather
			FROM generate_series(1, $1) n, (SELECT string_to_array($2, ' ') AS w) x) x,
			(SELECT array_agg(id) AS o FROM organisation.office WHERE external_id LIKE 'B%') y`, count, common)
	took(fmt.Sprint(count, " clients"))
	for _, index := range indexes {
		run(index)
	}
	run(`ALTER TABLE clients.client ENABLE TRIGGER count_total`)
	run(`DELETE FROM clients.total`)
	run(`INSERT INTO clients.total (office_id, kind, status, clients) SELECT office_id, kind, status, count(*) FROM clients.client GROUP BY 1, 2, 3`)
	run(`VACUUM ANALYZE clients.client`)
	took("indexes")

	fresh := person(bole, "Quxbert", "Zypherson", "0911999999", nil)
	for _, who := range []struct {
		name string
		tester
	}{{"head office", s}, {"branch", officer}} {
		for _, path := range []string{"/search?search=marta+ayele", "/search?search=abebe", "/search?search=abe", "/search?search=tesfaye+bekele+alm", "/search?search=nobody", "/search?search=0911223344",
			"/search?search=000000001", "/search?search=AA0012345", "/clients", "/clients?search=tigist", "/clients?search=abebe+tesf&limit=100", "/clients?search=ab", "/clients?search=zq", "/clients?due=check", "/clients?due=paper", "/clients?risk=high",
			"/clients?staff=nobody", "/clients?status=pending", "/clients?status=closed", "/clients?public_office=true", "/clients/summary"} {
			at = time.Now()
			who.read(path)
			if d := took(who.name + " " + path); d > 2*time.Second {
				t.Errorf("%s %s took %v", who.name, path, d)
			}
		}
	}
	// A report about one branch does not read the clients of all others.
	run(`INSERT INTO reports.run (key, name, user_id, what, user_office_id, offices, choices) SELECT $1, 'Sample', $1, 'seen', id, ARRAY[id], '{}' FROM organisation.office WHERE external_id = 'B1'`, bole)
	run(`SELECT set_config('binas.report_key', $1, false)`, bole)
	for _, query := range []string{`status = 'active' AND active_on BETWEEN '2026-01-01' AND '2026-12-31'`, `data_missing OR risk = 'high'`, `client_id IN (SELECT member_id FROM report.groups_members)`} {
		var n int
		at = time.Now()
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM report.clients_clients WHERE `+query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if d := took(fmt.Sprint("a report, ", n, " clients: ", query)); d > time.Second {
			t.Errorf("a report about one branch took %v: %s", d, query)
		}
	}
	officer.ask("POST", "/clients/check", fresh, "")
	if d := took("the check of a new client"); d > 2*time.Second {
		t.Errorf("the check of a new client took %v", d)
	}
	s.registers(fresh)
	took("a new client, with maker and checker")

	// A list as long as the one of the United Nations.
	var names strings.Builder
	names.WriteString("Number;Name;Kind;Born\n")
	all := strings.Fields(common)
	for n := range 1000 {
		fmt.Fprintf(&names, "N-%d;Xa%s Zu%s Qo%s;person;%d\n", n, all[n%len(all)], all[n*7%len(all)], all[n*13%len(all)], 1940+n%60)
	}
	s.useNames(officeList, names.String())
	at = time.Now()
	if err := s.app.workOnClients(ctx, s.in(), time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	spent := time.Since(at)
	checked := s.copy.db.Count(t, `SELECT max(checked) FROM watch.round WHERE complete`)
	if checked < count {
		t.Fatalf("only %d clients were compared", checked)
	}
	all10 := spent * time.Duration(10_000_000/checked)
	t.Logf("%d clients compared with a new list in %v: %v for 10 million", checked, spent.Round(time.Millisecond), all10.Round(time.Second))
	if all10 > 24*time.Hour {
		t.Error("that is too slow for 10 million clients in one day")
	}
}
