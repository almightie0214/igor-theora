package policy

import (
	"fmt"
	"go/parser"
	"go/scanner"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type SourceLines struct {
	CoreLines        int            `json:"core_lines"`
	CorePackageLines int            `json:"core_package_lines"`
	CmdTheoraLines   int            `json:"cmd_theora_lines"`
	CorePackages     int            `json:"core_packages"`
	SQLiteTables     int            `json:"sqlite_tables"`
	PackageLines     map[string]int `json:"-"`
}

func MeasureSource(root string) (SourceLines, error) {
	counts, err := lineTotals(root)
	if err != nil {
		return SourceLines{}, err
	}
	measured := SourceLines{PackageLines: make(map[string]int)}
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
		return SourceLines{}, err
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
	// Include test-only packages in package counts, but not production lines.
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
