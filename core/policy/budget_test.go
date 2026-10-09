package policy

import (
	"fmt"
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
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
		if dependency != "modernc.org/sqlite" && dependency != "golang.org/x/sys" {
			return fmt.Errorf("forbidden direct module: %s", dependency)
		}
	}
	return nil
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
	files, err := sourceFiles(root)
	if err != nil {
		return nil, err
	}
	totals := make(map[string]int)
	for path := range files {
		dir := filepath.ToSlash(filepath.Dir(path))
		// Test-only packages still consume a package slot, but not production lines.
		totals[dir] += 0
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			return nil, err
		}
		count, err := logicalLines(data)
		if err != nil {
			return nil, err
		}
		totals[dir] += count
	}
	return totals, nil
}

func checkLines(root string) (int, error) {
	totals, err := lineTotals(root)
	if err != nil {
		return 0, err
	}
	var total, packages, command int
	for dir, count := range totals {
		if strings.HasPrefix(dir, "cmd/theora") {
			command += count
			continue
		}
		packages++
		total += count
		if count > 6100 {
			return total, fmt.Errorf("%s: %d logical lines > 6100", dir, count)
		}
	}
	if command > 5848 {
		return total, fmt.Errorf("cmd/theora: %d logical lines > 5848", command)
	}
	if packages > 10 {
		return total, fmt.Errorf("core: %d packages > 10", packages)
	}
	if total > 16400 {
		return total, fmt.Errorf("core: %d logical lines > 16400", total)
	}
	return total, nil
}

func checkTables(root string) error {
	data, err := os.ReadFile(filepath.Join(root, "core/store/schema.sql"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	// Quoted values and comments cannot introduce a CREATE TABLE statement.
	quoted := regexp.MustCompile("(?s)--[^\n]*|/\\*.*?\\*/|'(?:''|[^'])*'|\"(?:\"\"|[^\"])*\"|`(?:``|[^`])*`|\\[[^]]*\\]")
	sql := quoted.ReplaceAllString(string(data), " ")
	statements := regexp.MustCompile(`(?i)\bCREATE\s+(?:(?:TEMP|TEMPORARY|VIRTUAL)\s+)?TABLE\b`)
	count := len(statements.FindAllString(sql, -1))
	if count > 8 {
		return fmt.Errorf("schema.sql: %d tables > 8", count)
	}
	return nil
}
