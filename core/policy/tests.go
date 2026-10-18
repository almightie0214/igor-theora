package policy

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// MeasureTests counts test and production token lines separately by directory
// under core/** and cmd/**, including files excluded by build constraints.
func MeasureTests(root string) (tests, production map[string]int, err error) {
	tests, production = make(map[string]int), make(map[string]int)
	for _, dir := range []string{"core", "cmd"} {
		base := filepath.Join(root, dir)
		if _, err := os.Stat(base); os.IsNotExist(err) {
			continue
		}
		err = filepath.WalkDir(base, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if _, err := parser.ParseFile(token.NewFileSet(), path, data, parser.SkipObjectResolution); err != nil {
				return err
			}
			count, err := logicalLines(data)
			if err != nil {
				return err
			}
			relative, err := filepath.Rel(root, filepath.Dir(path))
			if err != nil {
				return err
			}
			target := production
			if strings.HasSuffix(path, "_test.go") {
				target = tests
			}
			target[filepath.ToSlash(relative)] += count
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}
	return tests, production, nil
}
