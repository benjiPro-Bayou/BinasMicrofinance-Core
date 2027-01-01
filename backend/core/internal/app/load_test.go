package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/jobs"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/config"
)

// A large institution for the load tests. One client with one account is made
// the way staff do it, and SQL makes many of them:
//
//	BINAS_LOAD=1000000 go test ./core/internal/app -run 'TestLoad$' -v -timeout 3h
//
// BINAS_LOAD_OFFICES is the number of branches (100), BINAS_LOAD_PAYMENTS how
// many old payments each client has (5), BINAS_LOAD_AT_ONCE how many people
// pay at the same time (32), BINAS_LOAD_SECONDS for how long (30).
//
// The server of tests/servers.sh keeps everything in memory and saves nothing
// to a disk. For figures that mean something, use one with a disk.
type crowd struct {
	limited
	clients  int
	accounts []uuid.UUID
}

func fromEnvironment(name string, otherwise int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil {
		return n
	}
	return otherwise
}

func withCrowd(t *testing.T) crowd {
	t.Helper()
	clients := fromEnvironment("BINAS_LOAD", 0)
	if clients == 0 {
		t.Skip("set BINAS_LOAD")
	}
	began := time.Now()
	s := crowd{limited: withLimits(t, func(c *config.Config) { c.MaxConnections = 40 }), clients: clients}
	places := []string{s.bole, s.piassa, s.merkato}
	for n := len(places); n < fromEnvironment("BINAS_LOAD_OFFICES", 100); n++ {
		places = append(places, s.office(fmt.Sprint("Branch ", n), fmt.Sprint("L", n), "Branch", s.east))
	}
	client, _ := s.saver(s.bole, "Marta", "1000")
	t.Logf("%d branches after %s", len(places), time.Since(began).Round(time.Second))
	sql := func(text string, args ...any) {
		t.Helper()
		if _, err := s.copy.db.Owner.Exec(ctx, text, args...); err != nil {
			t.Fatalf("%s: %v", text, err)
		}
	}
	// No triggers and no checks of other tables: the rows are copies of good ones.
	sql(`SET session_replication_role = replica`)
	sql(`SET work_mem = '256MB'`)
	sql(`SET maintenance_work_mem = '1GB'`)
	sql(`CREATE SCHEMA load`)
	sql(`CREATE TABLE load.person AS SELECT n, uuidv7() AS client, uuidv7() AS account, ($2::uuid[])[1 + n % cardinality($2::uuid[])] AS office,
			first || ' ' || father || ' ' || grandfather AS name
		FROM (SELECT n, load[1 + floor(random() * 60)::int] AS first, load[1 + floor(random() * 60)::int] AS father, load[1 + floor(random() * 60)::int] AS grandfather
			FROM generate_series(1, $1::integer) n, (SELECT $3::text[] AS load) l) x`, clients, places, givenNames)
	copyRows := func(table, from, where string, other map[string]string) {
		t.Helper()
		var columns, values []string
		rows, err := s.copy.db.Owner.Query(ctx, `SELECT column_name FROM information_schema.columns WHERE table_schema || '.' || table_name = $1 AND is_generated = 'NEVER' ORDER BY ordinal_position`, table)
		if err != nil {
			t.Fatal(err)
		}
		all, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range all {
			columns, values = append(columns, `"`+c+`"`), append(values, first(other[c], `o."`+c+`"`))
		}
		start := time.Now()
		sql(`INSERT INTO ` + table + ` (` + strings.Join(columns, ", ") + `) OVERRIDING SYSTEM VALUE SELECT ` + strings.Join(values, ", ") + ` FROM (SELECT * FROM ` + table + ` WHERE ` + where + `) o, ` + from)
		t.Logf("%s filled in %s", table, time.Since(start).Round(time.Second))
	}
	is, of := `id = '`+client+`'`, `client_id = '`+client+`'`
	account := `(SELECT id FROM accounts.account WHERE ` + of + `)`
	copyRows("clients.client", "load.person p", is, map[string]string{"id": "p.client", "number": "lpad((p.n + 1000)::text, 9, '0')", "office_id": "p.office", "name": "p.name", "normal": "lower(p.name)",
		"born_on": "date '1950-01-01' + p.n % 20000", "mobile": "NULL", "mobile_search": "NULL",
		"details": `jsonb_set(o.details, '{person,first_name}', to_jsonb(split_part(p.name, ' ', 1)))`})
	copyRows("clients.period", "load.person p", of, map[string]string{"client_id": "p.client", "value_id": "CASE WHEN o.what = 'office' THEN p.office ELSE o.value_id END"})
	copyRows("accounts.account", "load.person p", of, map[string]string{"id": "p.account", "client_id": "p.client", "number": "'9' || lpad(p.n::text, 12, '0')", "office_id": "p.office"})
	copyRows("accounts.interest", "load.person p", `account_id = `+account, map[string]string{"account_id": "p.account"})
	copyRows("numbers.given", "load.person p", `record_id = '`+client+`'`, map[string]string{"record_id": "p.client", "number": "lpad((p.n + 1000)::text, 9, '0')"})
	copyRows("numbers.given", "load.person p", `record_id = `+account, map[string]string{"record_id": "p.account", "number": "'9' || lpad(p.n::text, 12, '0')"})
	payments := fromEnvironment("BINAS_LOAD_PAYMENTS", 5)
	copyRows("ledger.customer_account", "load.person p", `id = `+account, map[string]string{"id": "p.account", "office_id": "p.office",
		"balance": fmt.Sprint(1000 * payments), "previous_close": fmt.Sprint(1000 * payments)})
	// The old payments lie in the 30 days before.
	sql(`CREATE TABLE load.payment AS SELECT uuidv7(- (interval '4 days' + (k * 4321 + p.n % 4321) % (30 * 24 * 60) * interval '1 minute')) AS entry, p.account, p.office, k
		FROM load.person p, generate_series(1, $1::integer) k`, payments)
	entry := `id = (SELECT entry_id FROM accounts.movement WHERE account_id = ` + account + `)`
	day := `least(uuid_extract_timestamp(m.entry)::date, o.business_date)`
	copyRows("ledger.entry", "load.payment m", entry, map[string]string{"id": "m.entry", "number": "100000 + row_number() OVER ()", "business_date": day, "office_id": "m.office", "source_id": "m.account"})
	copyRows("ledger.line", "load.payment m", `entry_`+entry, map[string]string{"entry_id": "m.entry", "business_date": day, "office_id": "m.office", "customer_id": "CASE WHEN o.customer_id IS NOT NULL THEN m.account END"})
	copyRows("accounts.movement", "load.payment m", `account_id = `+account, map[string]string{"id": "m.entry", "account_id": "m.account", "entry_id": "m.entry", "business_date": day, "value_on": day,
		"balance": "1000 * m.k", "receipt": "'R' || m.k"})
	sql(`UPDATE clients.total t SET clients = n FROM (SELECT office_id, kind, status, count(*) AS n FROM clients.client GROUP BY 1, 2, 3) x WHERE (t.office_id, t.kind, t.status) = (x.office_id, x.kind, x.status)`)
	sql(`INSERT INTO clients.total SELECT office_id, kind, status, count(*) FROM clients.client GROUP BY 1, 2, 3 ON CONFLICT DO NOTHING`)
	sql(`SET session_replication_role = origin`)
	start := time.Now()
	sql(`VACUUM ANALYZE`)
	sql(`CHECKPOINT`)
	t.Logf("cleaned up in %s", time.Since(start).Round(time.Second))
	start = time.Now()
	sql(`SELECT ledger.count_totals()`)
	t.Logf("%d entries counted for the totals in %s", clients*payments, time.Since(start).Round(time.Millisecond))
	rows, err := s.copy.db.Owner.Query(ctx, `SELECT account FROM load.person ORDER BY n`)
	if err == nil {
		s.accounts, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d clients are there after %s", clients, time.Since(began).Round(time.Second))
	return s
}

func first(list ...string) string {
	for _, s := range list {
		if s != "" {
			return s
		}
	}
	return ""
}

// givenNames are ordinary names; each person gets three of them.
var givenNames = strings.Fields(`Abebe Almaz Aster Bekele Berhanu Birtukan Biruk Chala Dawit Demeke Desta Elias Emebet Endale Eyob Fasika Feven Fikru Genet Getachew
	Girma Habtamu Hanna Hirut Ibrahim Jemal Kebede Kidist Lemma Liya Lulit Mahlet Mekdes Melaku Meron Mesfin Mulu Nardos Negash Rahel Robel Samuel Sara Selam Semira Senait
	Sisay Solomon Tadesse Taye Tesfaye Tigist Tsegaye Wondimu Worku Yared Yohannes Yonas Zenebe Zewdu`)

// paid is what came out of paying for a while.
type paid struct {
	done         int
	second       int
	half, worst  time.Duration // half of them, and 99 of 100, took at most this long
	longest      time.Duration
	asked, fault int64
}

func (p paid) String() string {
	return fmt.Sprintf("%d payments, %d a second; half within %s, 99 of 100 within %s, the slowest %s; %d not possible", p.done, p.second,
		p.half.Round(100*time.Microsecond), p.worst.Round(100*time.Microsecond), p.longest.Round(time.Millisecond), p.fault)
}

// pays sends money between clients for as long as until says, with everything
// that a payment does: request, limits, rules, books, audit trail and receipt.
func (s crowd) pays(atOnce int, until func() bool) paid {
	s.t.Helper()
	in := s.in()
	keys, err := in.Keys(ctx)
	if err != nil {
		s.t.Fatal(err)
	}
	runner := change.Runner{BusinessDate: organisation.HoldBusinessDate, Fingerprint: keys.Fingerprint, MoneyAllowed: in.Vault.MoneyAllowed}
	var mu sync.Mutex
	var took []time.Duration
	var fault atomic.Int64
	var all sync.WaitGroup
	began := time.Now()
	for range atOnce {
		all.Go(func() {
			var own []time.Duration
			for until() {
				from, to := s.accounts[rand.IntN(len(s.accounts))], s.accounts[rand.IntN(len(s.accounts))]
				if from == to {
					continue
				}
				start := time.Now()
				_, _, err := runner.Do(ctx, in.Pool, change.Request{Number: uuid.Must(uuid.NewV7()), Action: "accounts.transfer.make", Kind: action.Money,
					Actor: change.Actor{Kind: change.User, ID: s.user}, Approval: change.Approval{NoReason: change.ServerWork}, Content: from[:]},
					func(ctx context.Context, tx pgx.Tx, c change.Record) (change.Answer, error) {
						done, err := s.app.accounts.Transfer(ctx, tx, c, from, coreapi.TransferInput{ToId: to, Amount: "1.00"})
						if err != nil {
							return change.Answer{}, err
						}
						return answerOf(done)
					})
				switch {
				case errors.Is(err, ledger.ErrNotEnough):
					fault.Add(1)
				case err != nil:
					s.t.Errorf("a payment: %v", err)
					return
				default:
					own = append(own, time.Since(start))
				}
			}
			mu.Lock()
			took = append(took, own...)
			mu.Unlock()
		})
	}
	all.Wait()
	if len(took) == 0 {
		return paid{}
	}
	lasted := time.Since(began)
	slices.Sort(took)
	return paid{done: len(took), second: int(time.Duration(len(took)) * time.Second / lasted), half: took[len(took)/2], worst: took[len(took)*99/100], longest: took[len(took)-1], fault: fault.Load()}
}

func forSome(d time.Duration) func() bool {
	end := time.Now().Add(d)
	return func() bool { return time.Now().Before(end) }
}

// holding switches on the rules that stop a payment, with amounts that no
// payment of the test reaches: the questions to the database are asked anyway.
func (s crowd) holding() {
	s.t.Helper()
	for _, r := range s.items("/monitoring/rules") {
		form := maps.Clone(r.(object))
		name := form["rule"].(string)
		for _, field := range []string{"rule", "found", "currency"} {
			delete(form, field)
		}
		form["active"] = true
		s.put("/monitoring/rules/"+name, form, "")
	}
}

// asks reads an address some times and says how long the middle one took.
func (s crowd) asks(path string) {
	s.t.Helper()
	var took []time.Duration
	for range 5 {
		start := time.Now()
		code, a := s.send("GET", path, nil, uuid.Nil)
		took = append(took, time.Since(start))
		if code != 200 {
			s.t.Errorf("%s: %d %v after %s", path, code, a["code"], took[len(took)-1])
			return
		}
	}
	first := took[0]
	slices.Sort(took)
	s.t.Logf("%8s, the first time %8s: %s", took[2].Round(100*time.Microsecond), first.Round(100*time.Microsecond), path)
}

func TestLoad(t *testing.T) {
	s := withCrowd(t)
	atOnce, lasts := fromEnvironment("BINAS_LOAD_AT_ONCE", 32), time.Duration(fromEnvironment("BINAS_LOAD_SECONDS", 30))*time.Second
	s.holding()
	s.looks()

	s.statements(0)
	alone := s.pays(atOnce, forSome(lasts))
	t.Logf("payments alone: %s", alone)
	s.statements(alone.done)
	s.looks()

	var over atomic.Bool
	began := time.Now()
	go func() {
		defer over.Store(true)
		e := jobs.Engine{Jobs: regularJobs(&s.app.accounts, &s.app.shares, &s.app.loans, &s.app.phoneLoans), Log: quiet,
			Now: func() time.Time { return time.Date(2026, 12, 22, 21, 31, 0, 0, time.UTC) }}
		if err := e.Work(ctx, s.in().Pool); err != nil {
			t.Error(err)
		}
	}()
	p := s.pays(atOnce, func() bool { return !over.Load() })
	t.Logf("beside the day end of %d accounts in %s: %s", s.clients, time.Since(began).Round(time.Second), p)
	if s.businessDate() != "2026-12-23" {
		t.Error("the day did not end")
	}
	s.steps()
	s.looks()
	s.troubles(0)
	s.lists()
	s.booksFit()
}

// looks lets the rules look at all payments that they have not seen.
func (s crowd) looks() {
	s.t.Helper()
	const rest = `SELECT count(*) FROM accounts.movement WHERE id > (SELECT after_id FROM monitoring.reader)`
	began, n := time.Now(), s.copy.db.Count(s.t, rest)
	for left := n; left > 0; left = s.copy.db.Count(s.t, rest) {
		if err := s.app.lookAtPayments(ctx, s.in(), time.Now().Add(time.Hour)); err != nil {
			s.t.Fatal(err)
		}
	}
	s.t.Logf("the rules looked at %d movements in %s and made %d alerts", n, time.Since(began).Round(time.Millisecond), s.copy.db.Count(s.t, `SELECT count(*) FROM monitoring.alert`))
}

// steps says how long the steps of the day end took that took a while.
func (s crowd) steps() {
	s.t.Helper()
	rows, err := s.copy.db.Owner.Query(ctx, `SELECT s.name, s.ended_at - s.started_at, coalesce((SELECT sum(records) FROM jobs.part p WHERE (p.run_id, p.step) = (s.run_id, s.name)), 0)::bigint
		FROM jobs.step s WHERE s.ended_at - s.started_at > '1 second' ORDER BY s.started_at`)
	if err != nil {
		s.t.Fatal(err)
	}
	var name string
	var took time.Duration
	var records int64
	if _, err := pgx.ForEachRow(rows, []any{&name, &took, &records}, func() error {
		s.t.Logf("%s: %s, %d records", name, took.Round(100*time.Millisecond), records)
		return nil
	}); err != nil {
		s.t.Fatal(err)
	}
}

// statements shows which questions to the database cost most since the last
// call, when the server has the extension pg_stat_statements.
func (s crowd) statements(payments int) {
	s.t.Helper()
	if _, err := s.copy.db.Owner.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS pg_stat_statements`); err != nil {
		return
	}
	if payments > 0 {
		rows, err := s.copy.db.Owner.Query(ctx, `SELECT to_char(calls::numeric / $1, 'FM99990.00'), to_char(total_exec_time::numeric / $1, 'FM99990.000'), to_char(mean_exec_time::numeric, 'FM99990.000'), left(CASE WHEN toplevel THEN '' ELSE '   in: ' END || regexp_replace(query, '\s+', ' ', 'g'), 160) FROM pg_stat_statements
			WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database()) ORDER BY total_exec_time DESC LIMIT 60`, payments)
		if err != nil {
			s.t.Fatal(err)
		}
		var calls, all, one, text string
		if _, err := pgx.ForEachRow(rows, []any{&calls, &all, &one, &text}, func() error {
			s.t.Logf("for one payment %s times, %s ms together, %s ms each: %s", calls, all, one, text)
			return nil
		}); err != nil {
			s.t.Fatal(err)
		}
	}
	s.copy.db.Exec(s.t, `SELECT pg_stat_statements_reset()`)
}

// lists asks what people ask most.
func (s crowd) lists() {
	s.t.Helper()
	for _, path := range []string{"/clients", "/clients?search=abebe", "/clients?search=abebe+kebede", "/clients?search=abebe+kebede+tadesse", "/clients?search=000500000", "/clients?office=" + s.bole + "&search=sara",
		"/clients/summary", "/accounts", "/accounts?search=9000000500000", "/accounts?office=" + s.bole, "/ledger/entries", "/ledger/accounts", "/reports", "/requests?list=to_check", "/audit-trail"} {
		s.asks(path)
	}
}
