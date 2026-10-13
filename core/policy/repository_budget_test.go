package policy

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPolicyRepositoryBudgetFile(t *testing.T) {
	root := fixtureRoot(t, map[string]string{"core/p/a.go": sourceLines(10), "core/store/schema.sql": "CREATE TABLE a(id INT); CREATE TABLE b(id INT);"})
	file := filepath.Join(t.TempDir(), "cap.json")
	low := `{"core_lines":1,"core_package_lines":1,"cmd_theora_lines":1,"core_packages":1,"sqlite_tables":1}`
	if err := os.WriteFile(file, []byte(low), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("THEORA_BUDGET_FILE", file)
	if _, err := checkRepositoryLines(root); err == nil {
		t.Fatal("repository ignored overridden line cap")
	}
	if err := checkRepositoryTables(root); err == nil {
		t.Fatal("repository ignored overridden table cap")
	}
	if _, err := checkLines(root); err != nil {
		t.Fatal("fixture line check used override", err)
	}
	if err := checkTables(root); err != nil {
		t.Fatal("fixture table check used override", err)
	}
	cap, err := ReadBudget(root)
	if err != nil || cap.CoreLines != 22267 || cap.SQLiteTables != 9 {
		t.Fatal("ReadBudget changed", cap, err)
	}
	if err := os.WriteFile(file, []byte(`{"core_lines":100,"core_package_lines":100,"cmd_theora_lines":100,"core_packages":12,"sqlite_tables":2}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := checkRepositoryLines(root); err != nil {
		t.Fatal(err)
	}
	if err := checkRepositoryTables(root); err != nil {
		t.Fatal(err)
	}
	t.Setenv("THEORA_BUDGET_FILE", filepath.Join(t.TempDir(), "missing"))
	if _, err := repositoryBudget(root); err == nil {
		t.Fatal("missing override fell back")
	}
	t.Setenv("THEORA_BUDGET_FILE", "")
	if got, err := repositoryBudget(root); err != nil || got != cap {
		t.Fatal(got, err)
	}
}
