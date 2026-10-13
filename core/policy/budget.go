package policy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/scanner"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Budget holds the repository limits recorded in theora.budget.json.
type Budget struct {
	CoreLines        int `json:"core_lines"`
	CorePackageLines int `json:"core_package_lines"`
	CmdTheoraLines   int `json:"cmd_theora_lines"`
	CorePackages     int `json:"core_packages"`
	SQLiteTables     int `json:"sqlite_tables"`
}

// Measured holds current counts; CorePackageLines is the largest core package.
type Measured struct {
	Budget
	PackageLines map[string]int `json:"-"`
}

// ReadBudget reads all five positive integer limits, rejecting unknown keys.
func ReadBudget(root string) (Budget, error) {
	data, err := os.ReadFile(filepath.Join(root, "theora.budget.json"))
	if err != nil {
		return Budget{}, err
	}
	return ParseBudget(data)
}

// ParseBudget reads the strict five-key limits from bytes.
func ParseBudget(data []byte) (Budget, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('{') {
		return Budget{}, fmt.Errorf("theora.budget.json: expected a JSON object")
	}
	var budget Budget
	fields := map[string]*int{
		"core_lines": &budget.CoreLines, "core_package_lines": &budget.CorePackageLines,
		"cmd_theora_lines": &budget.CmdTheoraLines, "core_packages": &budget.CorePackages,
		"sqlite_tables": &budget.SQLiteTables,
	}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return Budget{}, fmt.Errorf("theora.budget.json: %w", err)
		}
		name, _ := key.(string)
		target, exists := fields[name]
		if !exists {
			return Budget{}, fmt.Errorf("theora.budget.json: unknown or duplicate key %q", name)
		}
		var value int
		if err := decoder.Decode(&value); err != nil {
			return Budget{}, fmt.Errorf("theora.budget.json: %s: %w", name, err)
		}
		if value <= 0 {
			return Budget{}, fmt.Errorf("theora.budget.json: %s must be a positive integer", name)
		}
		*target = value
		delete(fields, name)
	}
	if _, err := decoder.Token(); err != nil {
		return Budget{}, fmt.Errorf("theora.budget.json: %w", err)
	}
	if len(fields) != 0 {
		return Budget{}, fmt.Errorf("theora.budget.json: missing required keys")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return Budget{}, fmt.Errorf("theora.budget.json: expected one JSON object")
	}
	return budget, nil
}

// MeasureBudget uses token lines, counts test-only packages, and excludes test lines.
func MeasureBudget(root string) (Measured, error) {
	counts, err := lineTotals(root)
	if err != nil {
		return Measured{}, err
	}
	measured := Measured{PackageLines: make(map[string]int)}
	for dir, count := range counts {
		if strings.HasPrefix(dir, "cmd/theora") {
			measured.CmdTheoraLines += count
			continue
		}
		measured.PackageLines[dir] = count
		measured.CorePackages++
		measured.CoreLines += count
		if count > measured.CorePackageLines {
			measured.CorePackageLines = count
		}
	}
	measured.SQLiteTables, err = tableCount(root)
	if err != nil {
		return Measured{}, err
	}
	return measured, nil
}

func logicalLines(data []byte) (int, error) {
	positions := token.NewFileSet().AddFile("source.go", -1, len(data))
	var lexer scanner.Scanner
	var scanErr error
	lexer.Init(positions, data, func(position token.Position, message string) {
		scanErr = fmt.Errorf("%s: %s", position, message)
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
			newlines := strings.Count(literal, "\n")
			for covered := 1; covered <= newlines; covered++ {
				lines[line+covered] = true
			}
		}
	}
	return len(lines), scanErr
}

func lineTotals(root string) (map[string]int, error) {
	totals := make(map[string]int)
	for _, dir := range []string{"core", "cmd/theora"} {
		base := filepath.Join(root, dir)
		if _, err := os.Stat(base); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(base, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") {
				return nil
			}
			return addSourceLines(root, path, totals)
		})
		if err != nil {
			return nil, err
		}
	}
	return totals, nil
}

func addSourceLines(root, path string, totals map[string]int) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	// Match policy's source parsing, including files excluded by build tags.
	if _, err := parser.ParseFile(token.NewFileSet(), path, data, parser.ParseComments); err != nil {
		return err
	}
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return err
	}
	dir := filepath.ToSlash(filepath.Dir(relative))
	// Test-only packages still consume a package slot, but not production lines.
	totals[dir] += 0
	if strings.HasSuffix(path, "_test.go") {
		return nil
	}
	count, err := logicalLines(data)
	if err != nil {
		return err
	}
	totals[dir] += count
	return nil
}

func tableCount(root string) (int, error) {
	data, err := os.ReadFile(filepath.Join(root, "core/store/schema.sql"))
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	// Quoted values and comments cannot introduce a CREATE TABLE statement.
	quoted := regexp.MustCompile("(?s)--[^\n]*|/\\*.*?\\*/|'(?:''|[^'])*'|\"(?:\"\"|[^\"])*\"|`(?:``|[^`])*`|\\[[^]]*\\]")
	sql := quoted.ReplaceAllString(string(data), " ")
	statements := regexp.MustCompile(`(?i)\bCREATE\s+(?:(?:TEMP|TEMPORARY|VIRTUAL)\s+)?TABLE\b`)
	return len(statements.FindAllString(sql, -1)), nil
}
