package policy

import (
	"encoding/json"
	"fmt"
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func moduleEntries(root string) (string, []string, error) {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return "", nil, err
	}
	var module string
	var dependencies []string
	inRequire := false
	for _, line := range strings.Split(string(data), "\n") {
		code, comment, _ := strings.Cut(line, "//")
		fields := strings.Fields(code)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "module":
			if len(fields) == 2 {
				module = strings.Trim(fields[1], `"`)
			}
			continue
		case "require":
			fields = fields[1:]
			if len(fields) == 1 && fields[0] == "(" {
				inRequire = true
				continue
			}
		case ")":
			inRequire = false
			continue
		default:
			if !inRequire {
				continue
			}
		}
		if len(fields) == 2 && strings.TrimSpace(comment) != "indirect" {
			dependencies = append(dependencies, strings.Trim(fields[0], `"`))
		}
	}
	if module == "" {
		return "", nil, fmt.Errorf("go.mod: missing module declaration")
	}
	return module, dependencies, nil
}

func checkModule(root string) error {
	_, dependencies, err := moduleEntries(root)
	if err != nil {
		return err
	}
	for _, dependency := range dependencies {
		if dependency != "modernc.org/sqlite" && dependency != "golang.org/x/sys" && dependency != "github.com/modelcontextprotocol/go-sdk" {
			return fmt.Errorf("forbidden direct module: %s", dependency)
		}
	}
	return nil
}

func checkLines(root string) (int, error) {
	budget, err := ReadBudget(root)
	return checkLinesBudget(root, budget, err)
}

func checkRepositoryLines(root string) (int, error) {
	budget, err := repositoryBudget(root)
	return checkLinesBudget(root, budget, err)
}

func checkLinesBudget(root string, budget Budget, err error) (int, error) {
	if err != nil {
		return 0, err
	}
	measured, err := MeasureBudget(root)
	if err != nil {
		return 0, err
	}
	for dir, count := range measured.PackageLines {
		if count > budget.CorePackageLines {
			return measured.CoreLines, fmt.Errorf("%s: %d logical lines > %d", dir, count, budget.CorePackageLines)
		}
	}
	if measured.CmdTheoraLines > budget.CmdTheoraLines {
		return measured.CoreLines, fmt.Errorf("cmd/theora: %d logical lines > %d", measured.CmdTheoraLines, budget.CmdTheoraLines)
	}
	if measured.CorePackages > budget.CorePackages {
		return measured.CoreLines, fmt.Errorf("core: %d packages > %d", measured.CorePackages, budget.CorePackages)
	}
	if measured.CoreLines > budget.CoreLines {
		return measured.CoreLines, fmt.Errorf("core: %d logical lines > %d", measured.CoreLines, budget.CoreLines)
	}
	return measured.CoreLines, nil
}

func checkTables(root string) error {
	budget, err := ReadBudget(root)
	return checkTablesBudget(root, budget, err)
}

func checkRepositoryTables(root string) error {
	budget, err := repositoryBudget(root)
	return checkTablesBudget(root, budget, err)
}

func checkTablesBudget(root string, budget Budget, err error) error {
	if err != nil {
		return err
	}
	measured, err := MeasureBudget(root)
	if err != nil {
		return err
	}
	if measured.SQLiteTables > budget.SQLiteTables {
		return fmt.Errorf("schema.sql: %d tables > %d", measured.SQLiteTables, budget.SQLiteTables)
	}
	return nil
}

func TestReadBudgetStrict(t *testing.T) {
	valid := `{"core_lines":22267,"core_package_lines":8150,"cmd_theora_lines":7773,"core_packages":12,"sqlite_tables":9}`
	root := fixtureRoot(t, map[string]string{"theora.budget.json": valid})
	got, err := ReadBudget(root)
	if err != nil || got != (Budget{22267, 8150, 7773, 12, 9}) {
		t.Fatalf("got %+v, %v", got, err)
	}
	for _, input := range []string{
		strings.TrimSuffix(valid, "}") + `,"unknown":22267}`,
		strings.Replace(valid, `"core_lines"`, `"CORE_LINES"`, 1),
		strings.Replace(valid, `"core_lines":22267`, `"core_lines":22267,"core_lines":22267`, 1),
		valid + `{}`, `null`, `[]`, `{`,
		strings.TrimSuffix(valid, "}"),
		strings.Replace(valid, "22267", "1.5", 1),
		strings.Replace(valid, "22267", `"22267"`, 1),
		strings.Replace(valid, "22267", "9999999999999999999999999999", 1),
	} {
		writeFixture(t, root, "theora.budget.json", input)
		if _, err := ReadBudget(root); err == nil {
			t.Fatalf("accepted %s", input)
		}
	}
	for _, key := range []string{"core_lines", "core_package_lines", "cmd_theora_lines", "core_packages", "sqlite_tables"} {
		for _, value := range []any{nil, 0, -1, "missing"} {
			var fields map[string]any
			if err := json.Unmarshal([]byte(valid), &fields); err != nil {
				t.Fatal(err)
			}
			fields[key] = value
			if value == "missing" {
				delete(fields, key)
			}
			data, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			writeFixture(t, root, "theora.budget.json", string(data))
			if _, err := ReadBudget(root); err == nil {
				t.Fatalf("accepted %s", data)
			}
		}
	}
	if err := os.Remove(filepath.Join(root, "theora.budget.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadBudget(root); err == nil {
		t.Fatal("accepted missing budget file")
	}
}

func TestMeasureBudgetMatchesPolicyCount(t *testing.T) {
	for _, root := range []string{filepath.Join("..", ".."), fixtureRoot(t, map[string]string{
		"core/a/a.go":            "package a\n// comment\nconst Text = `first\n\nlast`\n",
		"core/a/b.go":            "package a\nvar B = 1\n",
		"core/b/a_test.go":       "package b\nvar Test = 1\n",
		"cmd/theora/main.go":     "package main\n",
		"cmd/theora/nested/a.go": "package nested\nvar A = 1\n",
		"cmd/affected/main.go":   "package main\nvar A = 1\n",
		"core/store/schema.sql":  "-- CREATE TABLE x\nCREATE TABLE a (s TEXT DEFAULT 'CREATE TABLE b');\ncreate TEMP table c (id TEXT);",
	})} {
		got, err := MeasureBudget(root)
		if err != nil {
			t.Fatal(err)
		}
		want := previousCounts(t, root)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: got %+v; want %+v", root, got, want)
		}
		t.Logf("%s: measured %+v", root, got.Budget)
	}
}

// previousCounts retains the pre-move calculation as an independent comparison.
func previousCounts(t *testing.T, root string) Measured {
	files, err := sourceFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	totals := make(map[string]int)
	for path := range files {
		dir := filepath.ToSlash(filepath.Dir(path))
		totals[dir] += 0
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		totals[dir] += previousLines(t, data)
	}
	want := Measured{PackageLines: make(map[string]int)}
	for dir, count := range totals {
		if strings.HasPrefix(dir, "cmd/theora") {
			want.CmdTheoraLines += count
			continue
		}
		want.PackageLines[dir] = count
		want.CorePackages++
		want.CoreLines += count
		if count > want.CorePackageLines {
			want.CorePackageLines = count
		}
	}
	data, err := os.ReadFile(filepath.Join(root, "core/store/schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	quoted := regexp.MustCompile("(?s)--[^\n]*|/\\*.*?\\*/|'(?:''|[^'])*'|\"(?:\"\"|[^\"])*\"|`(?:``|[^`])*`|\\[[^]]*\\]")
	sql := quoted.ReplaceAllString(string(data), " ")
	statements := regexp.MustCompile(`(?i)\bCREATE\s+(?:(?:TEMP|TEMPORARY|VIRTUAL)\s+)?TABLE\b`)
	want.SQLiteTables = len(statements.FindAllString(sql, -1))
	return want
}

func previousLines(t *testing.T, data []byte) int {
	positions := token.NewFileSet().AddFile("source.go", -1, len(data))
	var lexer scanner.Scanner
	lexer.Init(positions, data, func(position token.Position, message string) {
		t.Fatalf("%s: %s", position, message)
	}, 0)
	lines := make(map[int]bool)
	for {
		pos, kind, literal := lexer.Scan()
		if kind == token.EOF {
			break
		}
		line := positions.PositionFor(pos, false).Line
		lines[line] = true
		if kind == token.STRING {
			for covered := 1; covered <= strings.Count(literal, "\n"); covered++ {
				lines[line+covered] = true
			}
		}
	}
	return len(lines)
}

func TestPolicyUsesBudgetFile(t *testing.T) {
	for _, test := range []struct {
		key, want string
		check     func(string) error
	}{
		{"core_lines", "core: 4 logical lines > 1", func(root string) error { _, err := checkLines(root); return err }},
		{"core_package_lines", "logical lines > 1", func(root string) error { _, err := checkLines(root); return err }},
		{"cmd_theora_lines", "cmd/theora: 2 logical lines > 1", func(root string) error { _, err := checkLines(root); return err }},
		{"core_packages", "core: 2 packages > 1", func(root string) error { _, err := checkLines(root); return err }},
		{"sqlite_tables", "schema.sql: 2 tables > 1", checkTables},
	} {
		t.Run(test.key, func(t *testing.T) {
			root := fixtureRoot(t, map[string]string{
				"core/a/a.go": sourceLines(2), "core/b/b.go": sourceLines(2),
				"cmd/theora/a.go":       sourceLines(2),
				"core/store/schema.sql": strings.Repeat("CREATE TABLE t (id TEXT);", 2),
			})
			if err := test.check(root); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(root, "theora.budget.json"))
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]int
			if err := json.Unmarshal(data, &fields); err != nil {
				t.Fatal(err)
			}
			fields[test.key] = 1
			data, err = json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			writeFixture(t, root, "theora.budget.json", string(data))
			if err := test.check(root); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v; want %s", err, test.want)
			}
			writeFixture(t, root, "theora.budget.json", `{}`)
			if err := test.check(root); err == nil {
				t.Fatal("policy accepted invalid budget")
			}
		})
	}
}

func TestMeasureBudgetErrors(t *testing.T) {
	for _, files := range []map[string]string{
		{"core/a/a.go": "package"},
		{"core/a/a_test.go": "package"},
		{"cmd/theora/a.go": "package main\nvar A = \"unterminated"},
		{"cmd/theora/a_test.go": "package"},
		{"core/store/schema.sql/child": "not a schema file"},
	} {
		if _, err := MeasureBudget(fixtureRoot(t, files)); err == nil {
			t.Fatalf("accepted invalid measurement inputs: %v", files)
		}
	}
	got, err := MeasureBudget(t.TempDir())
	if err != nil || got.Budget != (Budget{}) || len(got.PackageLines) != 0 {
		t.Fatalf("empty root: %+v, %v", got, err)
	}
}
