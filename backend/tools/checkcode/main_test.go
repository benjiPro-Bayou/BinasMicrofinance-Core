package main

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestCheck(t *testing.T) {
	base := map[string]string{
		"core/modules.yaml":               "ledger: []\nloans: [ledger]\n",
		"message/modules.yaml":            "inbox: []\n",
		"core/internal/ledger/ledger.go":  "package ledger\nconst q = `SELECT 1 FROM ledger.entry JOIN platform.change USING (id)`\n",
		"core/internal/loans/loans.go":    "package loans\nimport _ \"binascore.local/backend/core/internal/ledger\"\nconst action = \"ledger.entry.create\"\n",
		"core/internal/app/app.go":        "package app\nimport _ \"binascore.local/backend/core/internal/loans\"\n",
		"core/migrations/0001_ledger.sql": "CREATE SCHEMA ledger; -- real numbers\nCREATE TABLE ledger.entry (x platform.amount);",
		"core/migrations/0002_loans.sql":  "CREATE TABLE loans.loan (entry uuid REFERENCES ledger.entry);",
	}
	cases := map[string]struct{ file, text, want string }{
		"all rules kept":          {"", "", ""},
		"ledger calls loans":      {"core/internal/ledger/x.go", "package ledger\nimport _ \"binascore.local/backend/core/internal/loans\"", "may not call loans"},
		"unknown module":          {"core/internal/extra/x.go", "package extra", "missing in core/modules.yaml"},
		"another program":         {"message/internal/inbox/x.go", "package inbox\nimport _ \"binascore.local/backend/core/internal/ledger\"", "may not use the code of core"},
		"platform uses a program": {"platform/x/x.go", "package x\nimport _ \"binascore.local/backend/core/migrations\"", "may not use the code of core"},
		"reads another's table":   {"core/internal/loans/x.go", "package loans\nconst q = `SELECT amount FROM ledger.entry`", "ledger.entry belongs to module ledger"},
		"writes another's table":  {"core/internal/loans/x.go", "package loans\nconst q = \"INSERT INTO ledger.entry VALUES (1)\"", "belongs to module ledger"},
		"float type":              {"core/internal/loans/x.go", "package loans\nvar rate float64", "floating point"},
		"float number":            {"platform/x/x.go", "package x\nvar rate = 0.1", "floating point"},
		"float column":            {"core/migrations/0003_loans_rate.sql", "ALTER TABLE loans.loan ADD rate double precision;", "is not exact"},
		"money column":            {"core/migrations/0003_loans_rate.sql", "ALTER TABLE loans.loan ADD paid money;", "is not exact"},
		"money as a value":        {"core/migrations/0003_loans_kind.sql", "ALTER TABLE loans.loan ADD kind text CHECK (kind IN ('money', 'goods'));", ""},
		"file reads another":      {"core/migrations/0003_loans_x.sql", "CREATE VIEW loans.v AS SELECT * FROM ledger.entry;", "belongs to module ledger"},
		"file without module":     {"core/migrations/0003_other.sql", "SELECT 1;", "not a module"},
	}
	for name, c := range cases {
		root := fstest.MapFS{}
		for file, text := range base {
			root[file] = &fstest.MapFile{Data: []byte(text)}
		}
		if c.file != "" {
			root[c.file] = &fstest.MapFile{Data: []byte(c.text)}
		}
		problems, _, err := check(root)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		all := strings.Join(problems, "\n")
		if c.want == "" && all != "" || !strings.Contains(all, c.want) {
			t.Errorf("%s: got %q, want %q", name, all, c.want)
		}
	}
}
