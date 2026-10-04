package bridge

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Inspect every platform's production source; a host-only build would miss a
// forbidden import hidden behind another platform's build constraints.
func TestProcessAndSubsystemImportBoundaries(t *testing.T) {
	root := filepath.Join("..", "..", "internal")
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() && entry.Name() == "testdata" {
			return filepath.SkipDir
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		owner := strings.Split(relative, "/")[0]
		if strings.HasPrefix(relative, "maestro/incident/") {
			owner = "maestro/incident"
		}
		return checkOwnerImports(t, path, owner)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func checkOwnerImports(t *testing.T, path, owner string) error {
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
	if err != nil {
		return err
	}
	const prefix = "github.com/almightie0214/igor-theora/internal/"
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return err
		}
		if !strings.HasPrefix(importPath, prefix) {
			continue
		}
		target := strings.Split(strings.TrimPrefix(importPath, prefix), "/")[0]
		if !allowedBootstrapImport(owner, target) {
			t.Errorf("%s: %s must not import %s", path, owner, importPath)
		}
	}
	return nil
}

func allowedBootstrapImport(owner, target string) bool {
	if owner == target {
		return true
	}
	// Budget advice/receipts and checked arithmetic have no lifecycle or store.
	// Owners exchange this domain contract; no owner imports another's storage.
	if target == "budgetplan" {
		return owner == "bridge" || owner == "flow" || owner == "studio"
	}
	// Native child creation and joining carry no subsystem state or database.
	if target == "nativeprocess" {
		return owner == "bridge" || owner == "studio" || owner == "maestro"
	}
	switch owner {
	case "maestro":
		return target == "bridgewire"
	case "maestro/incident":
		// Semantic recovery consumes Flow commands and Crew's proposal contract,
		// separately from the database-free supervisor; no Bridge/Studio access.
		return target == "flow" || target == "crew"
	case "bridge":
		return target == "bridgewire" || target == "flow" || target == "crew" || target == "studio"
	default:
		return false
	}
}

func TestMaestroWatchdogDependencyClosureExcludesDomainAndSQLite(t *testing.T) {
	command := exec.Command("go", "list", "-deps", "../maestro")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("list Maestro production dependencies: %v\n%s", err, output)
	}
	const prefix = "github.com/almightie0214/igor-theora/internal/"
	for _, dependency := range strings.Fields(string(output)) {
		if dependency == "database/sql" || strings.HasPrefix(dependency, "modernc.org/") {
			t.Errorf("Maestro has database dependency %s", dependency)
		}
		if strings.HasPrefix(dependency, prefix) {
			owner := strings.Split(strings.TrimPrefix(dependency, prefix), "/")[0]
			if owner != "maestro" && owner != "bridgewire" && owner != "nativeprocess" {
				t.Errorf("Maestro has domain dependency %s", dependency)
			}
		}
	}
}
