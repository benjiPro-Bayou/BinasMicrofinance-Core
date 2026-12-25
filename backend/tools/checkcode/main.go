// Checkcode refuses code that breaks the rules of the architecture:
//
//   - a program uses only its own code, platform and gen;
//   - a module calls only the modules that <program>/modules.yaml allows;
//   - a module reads and writes only its own tables;
//   - there are no floating point numbers, in Go or in the database.
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"
)

const modulePath = "binascore.local/backend/"

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	problems, files, err := check(os.DirFS(root))
	if err != nil {
		fmt.Fprintln(os.Stderr, "checkcode:", err)
		os.Exit(2)
	}
	for _, p := range problems {
		fmt.Println(p)
	}
	if len(problems) > 0 {
		os.Exit(1)
	}
	fmt.Printf("checkcode: %d files follow the rules\n", files)
}

type program struct {
	calls   map[string][]string // module -> modules it may call
	schemas *regexp.Regexp      // tables of its modules
}

var (
	looksLikeSQL = regexp.MustCompile(`(?i)\b(select|insert\s+into|update|delete\s+from|from|join|references|truncate)\s`)
	comment      = regexp.MustCompile(`--[^\n]*`)
	floatSQL     = regexp.MustCompile(`(?i)(\bdouble\s+precision\b|\bfloat[48]?\b|\breal\b|\bmoney\b)`)
	foreignKey   = regexp.MustCompile(`(?i)\breferences\s+[a-z_]+\.[a-z_]+`)
	sqlFile      = regexp.MustCompile(`^[0-9]{4}_([a-z]+)(_[a-z0-9_]+)?\.sql$`)
)

func check(root fs.FS) (problems []string, files int, err error) {
	programs := map[string]program{}
	lists, err := fs.Glob(root, "*/modules.yaml")
	if err != nil {
		return nil, 0, err
	}
	for _, list := range lists {
		text, err := fs.ReadFile(root, list)
		if err != nil {
			return nil, 0, err
		}
		p := program{}
		if err := yaml.Unmarshal(text, &p.calls); err != nil {
			return nil, 0, fmt.Errorf("%s: %w", list, err)
		}
		names := []string{"no_module"}
		for module, calls := range p.calls {
			names = append(names, module)
			for _, c := range calls {
				if _, known := p.calls[c]; !known {
					problems = append(problems, fmt.Sprintf("%s: %s may call %s, which is not in the list", list, module, c))
				}
			}
		}
		p.schemas = regexp.MustCompile(`\b(` + strings.Join(names, "|") + `)\.[a-z_]+`)
		programs[path.Dir(list)] = p
	}

	err = fs.WalkDir(root, ".", func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		add := func(line int, format string, a ...any) {
			problems = append(problems, fmt.Sprintf("%s:%d: ", file, line)+fmt.Sprintf(format, a...))
		}
		switch {
		case strings.HasSuffix(file, ".go"):
			files++
			return checkGo(root, file, programs, add)
		case strings.HasSuffix(file, ".sql"):
			files++
			text, err := fs.ReadFile(root, file)
			if err != nil {
				return err
			}
			checkSQLFile(file, string(text), programs, add)
		}
		return nil
	})
	slices.Sort(problems)
	return problems, files, err
}

// place gives the program and module of a file: core/internal/ledger/x.go.
func place(file string) (prog, module string) {
	parts := strings.Split(filepath.ToSlash(file), "/")
	prog = parts[0]
	if len(parts) > 3 && parts[1] == "internal" {
		module = parts[2]
	}
	return prog, module
}

func checkGo(root fs.FS, file string, programs map[string]program, add func(int, string, ...any)) error {
	text, err := fs.ReadFile(root, file)
	if err != nil {
		return err
	}
	set := token.NewFileSet()
	tree, err := parser.ParseFile(set, file, text, 0)
	if err != nil {
		return err
	}
	line := func(n ast.Node) int { return set.Position(n.Pos()).Line }
	prog, module := place(file)
	p, isProgram := programs[prog]
	// "app" puts the modules together, so it may use all of them.
	inModule := isProgram && module != "" && module != "app"
	if inModule {
		if _, known := p.calls[module]; !known {
			add(1, "module %s is missing in %s/modules.yaml", module, prog)
		}
	}
	for _, i := range tree.Imports {
		target, _ := strconv.Unquote(i.Path.Value)
		target, ours := strings.CutPrefix(target, modulePath)
		if !ours {
			continue
		}
		toProgram, toModule := place(target + "/x.go")
		switch {
		case toProgram == "platform" || toProgram == "gen" && isProgram:
		case toProgram != prog:
			add(line(i), "%s may not use the code of %s", prog, toProgram)
		case inModule && toModule != "" && toModule != module && !slices.Contains(p.calls[module], toModule):
			add(line(i), "module %s may not call %s", module, toModule)
		}
	}
	ast.Inspect(tree, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.Ident:
			if v.Name == "float64" || v.Name == "float32" {
				add(line(v), "floating point number; use the package money")
			}
		case *ast.BasicLit:
			if v.Kind == token.FLOAT {
				add(line(v), "floating point number; write it as text and use the package money")
			}
			if v.Kind != token.STRING || !isProgram {
				return true
			}
			value, _ := strconv.Unquote(v.Value)
			if !looksLikeSQL.MatchString(value) || strings.HasSuffix(file, "_test.go") {
				return true
			}
			for _, m := range p.schemas.FindAllStringSubmatch(value, -1) {
				if m[1] != module {
					add(line(v), "%s belongs to module %s", m[0], m[1])
				}
			}
		}
		return true
	})
	return nil
}

func checkSQLFile(file, text string, programs map[string]program, add func(int, string, ...any)) {
	text = comment.ReplaceAllString(text, "")
	lineOf := func(at int) int { return strings.Count(text[:at], "\n") + 1 }
	// The word 'money' alone in quotes is a value, not the type.
	for _, at := range floatSQL.FindAllStringIndex(strings.ReplaceAll(text, "'money'", "'     '"), -1) {
		add(lineOf(at[0]), "%s is not exact; use platform.amount or numeric", text[at[0]:at[1]])
	}
	p, isProgram := programs[strings.Split(file, "/")[0]]
	if !isProgram {
		return
	}
	name := sqlFile.FindStringSubmatch(path.Base(file))
	if name == nil {
		add(1, "the name must be 0001_module.sql or 0001_module_what.sql")
		return
	}
	if _, known := p.calls[name[1]]; !known {
		add(1, "%s is not a module in modules.yaml", name[1])
	}
	// Pointing at a record of another module is allowed; reading it is not.
	text = foreignKey.ReplaceAllString(text, "")
	for _, m := range p.schemas.FindAllStringSubmatchIndex(text, -1) {
		if owner := text[m[2]:m[3]]; owner != name[1] {
			add(lineOf(m[0]), "%s belongs to module %s", text[m[0]:m[1]], owner)
		}
	}
}
