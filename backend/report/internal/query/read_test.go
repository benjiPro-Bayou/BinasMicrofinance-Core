package query

import (
	"slices"
	"strings"
	"testing"
)

func TestReadTakesReports(t *testing.T) {
	sql, names, err := Read(`SELECT code AS "Code", sum(debit)::numeric AS "Debit", 'it''s: :day' AS x
		FROM report.ledger_days d WHERE d.date BETWEEN :from AND :to AND currency = :currency AND d.business_date < :from
		AND code IN ('a') AND EXISTS (SELECT 1) GROUP BY code ORDER BY 1 LIMIT 10;`)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names, []string{"from", "to", "currency"}) || !strings.Contains(sql, "BETWEEN $1::date AND $2::date") || !strings.Contains(sql, "< $1::date") ||
		!strings.Contains(sql, "$3::text") || !strings.Contains(sql, "'it''s: :day'") || strings.Contains(sql, ";") {
		t.Errorf("%v %s", names, sql)
	}
	for _, good := range []string{
		`with a as (select 1 as n) select count(*) filter (where n > 0) over () from a`,
		`SELECT date '2026-01-01', coalesce(NULL, 1), CASE WHEN (1 = 1) THEN (2) END`,
		`SELECT l.comment, l.show, "My name" FROM report.x l`,
		`SELECT cast('1' AS numeric(10, 2)), '1'::numeric(10,2)`,
	} {
		if _, _, err := Read(good); err != nil {
			t.Errorf("%s: %v", good, err)
		}
	}
}

func TestReadRefuses(t *testing.T) {
	for _, bad := range []string{
		"", "UPDATE x SET a = 1", "DELETE FROM x", "SELECT 1; DROP TABLE x", "WITH a AS (DELETE FROM x RETURNING *) SELECT * FROM a",
		"SELECT * INTO y FROM x", "SELECT set_config('binas.report_key', 'x', true)", "SELECT current_setting('x')", "SELECT pg_sleep(100)", "SELECT pg_catalog.lower('x')",
		`SELECT "pg_sleep"(100)`, `SELECT "set_config"('a', 'b', true)`, `SELECT "set_config" ('a', 'b', true)`, "SELECT set_config\n('a', 'b', true)",
		"SELECT * FROM pg_roles", `SELECT * FROM "pg_roles"`, "SELECT * FROM information_schema.tables", "SELECT 1 -- note", "SELECT 1 /* note */",
		"SELECT $$x$$", "SELECT $1", "SELECT E'\\047'", `SELECT U&"\0070g_roles"`, `SELECT U&'\0070'`, "SELECT 'open", `SELECT "open`, "SELECT :other",
		"SELECT query_to_xml('select 1', true, true, '')", "SELECT repeat('x', 1000000000)", "SELECT 'x'::regclass", "SELECT report.offices()", "SELECT lo_import('/etc/passwd')",
		"SELECT * FROM x FOR UPDATE", "TABLE x", "VALUES (1)", "SELECT dblink('x')", "SELECT 1 \\gexec",
	} {
		if sql, _, err := Read(bad); err == nil {
			t.Errorf("%s was taken: %s", bad, sql)
		}
	}
}
