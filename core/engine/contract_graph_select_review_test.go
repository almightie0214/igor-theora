package engine

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/almightie0214/igor-theora/core/codegraph"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

// TestGraphSelectFailFastRerun verifies that an incomplete All run (such as go -failfast or pytest -x
// where Completed=false with Failed non-empty) preserves unrun cases in the next round while skipping
// cases already confirmed as Passed.
func TestGraphSelectFailFastRerun(t *testing.T) {
	synctestRun := fixtureBubble(func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		files := selectFiles(`{"tests":[{"runner":"go","args":["-failfast"],"config":["cfg.txt"]}]}`)
		files["c.go"] = "package project\n\nfunc C() int { return 3 }\n"
		files["c_test.go"] = "package project\n\nimport \"testing\"\n\nfunc TestC(t *testing.T) {\n\tif C() != 3 {\n\t\tt.Fatal(\"C\")\n\t}\n}\n"
		f.base = f.commit(files)
		f.moveMain(f.base)
		edits := []graphEdit{
			{"cfg.txt", "v2\n"},
			{"a.go", "package project\n\nfunc A() int { return 1 + 0 }\n"},
		}
		f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
			edit := edits[min(n, len(edits)-1)]
			return writeSubmit(edit.path, edit.body), nil
		})
		f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			return passPacketReview(req), nil
		})
		g := &graphGate{entered: make(chan struct{}), outcome: func(call int, opt gate.TestOption) (gate.TestReport, bool) {
			if call == 1 {
				// Fail-fast after TestC passed and TestA failed: TestB never ran -> Completed=false.
				return gate.TestReport{
					Runner:    "go",
					Passed:    []string{".::TestC"},
					Failed:    []gate.TestFailure{{ID: ".::TestA", Test: "TestA", Excerpt: "boom"}},
					Completed: false,
				}, false
			}
			return passingTests(call, opt)
		}}
		f.e.deps.Gate = g
		clearSelection(t, f)
		selectExecution(t, f, "task", "start", "G-1/T-1")
		f.done()
		if task := f.task("T-1"); task.Status != graph.Done {
			t.Fatalf("task = %+v; %s", task, f.runSummary())
		}
		want := [][]string{{"all"}, {".::TestA,.::TestB"}}
		if len(g.calls) != len(want) {
			t.Fatalf("gate calls = %d, want %d", len(g.calls), len(want))
		}
		for i, w := range want {
			if got := selection(g.calls[i].Tests); !reflect.DeepEqual(got, w) {
				t.Errorf("call %d tests = %q, want %q", i+1, got, w)
			}
		}
	})
	synctestRun(t)
}

func goExecutableFixtureFiles(otherOS string) map[string]string {
	return map[string]string{
		"go.mod": "module example.org/goexec\n\ngo 1.26\n",
		"a.go":   "package goexec\n\nfunc A() int { return 1 }\nfunc B() int { return 2 }\n",
		"a_test.go": `package goexec
import (
	"fmt"
	"testing"
)
func TestReal(t *testing.T) {
	if A() != 1 { t.Fatal("A") }
}
func ExampleDoc() {
	fmt.Println(B())
}
func ExampleRun() {
	fmt.Println(B())
	// Output: 2
}
func ExampleEmpty() {
	_ = B()
	// Output:
}`,
		"ignored_test.go":   "//go:build ignore\n\npackage goexec\nimport \"testing\"\nfunc TestIgnored(t *testing.T) { _ = A() }\n",
		"other_test.go":     "//go:build " + otherOS + "\n\npackage goexec\nimport \"testing\"\nfunc TestOtherOS(t *testing.T) { _ = A() }\n",
		"tagged_test.go":    "//go:build customtag\n\npackage goexec\nimport \"testing\"\nfunc TestTagged(t *testing.T) { _ = A() }\n",
		"not_race_test.go":  "//go:build !race\n\npackage goexec\nimport \"testing\"\nfunc TestNotRace(t *testing.T) { _ = A() }\n",
		"integ_test.go":     "//go:build integration\n\npackage goexec\nimport \"testing\"\nfunc TestInteg(t *testing.T) { _ = A() }\n",
		"not_integ_test.go": "//go:build !integration\n\npackage goexec\nimport \"testing\"\nfunc TestNotInteg(t *testing.T) { _ = A() }\n",
	}
}

func writeGoFixtureDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		designOK(t, os.MkdirAll(filepath.Dir(full), 0o755))
		designOK(t, os.WriteFile(full, []byte(body), 0o600))
	}
	return dir
}

// TestGraphSelectGoExecutableCases verifies that both initial selection and unverifiedCases rerun
// exclude doc-only Go Example functions (no Output comment) and build-constrained Go test files
// inactive on the current host, while respecting -tags in gate.tests.args.
func TestGraphSelectGoExecutableCases(t *testing.T) {
	otherOS := "linux"
	if runtime.GOOS == "linux" {
		otherOS = "windows"
	}
	baseFiles := goExecutableFixtureFiles(otherOS)
	baseDir := writeGoFixtureDir(t, baseFiles)
	baseGraph, err := codegraph.Build(t.Context(), baseDir, "", codegraph.SourceSpec{}, codegraph.BuildOptions{})
	designOK(t, err)

	selectFor := func(edits map[string]string, changed []string, testCfg config.GateTest, env map[string]string) []string {
		candFiles := make(map[string]string, len(baseFiles))
		for k, v := range baseFiles {
			candFiles[k] = v
		}
		for k, v := range edits {
			candFiles[k] = v
		}
		candDir := writeGoFixtureDir(t, candFiles)
		opts, err := SelectTests(t.Context(), TestSelection{
			Root:       candDir,
			Definition: config.Gate{Tests: []config.GateTest{testCfg}},
			Env:        env,
			Changes:    changed,
			BaseGraph:  func(context.Context) (*codegraph.Graph, error) { return baseGraph, nil },
		})
		designOK(t, err)
		return selection(opts)
	}

	docEdit := map[string]string{"a_test.go": "package goexec\nimport (\"fmt\"; \"testing\")\nfunc TestReal(t *testing.T) { if A() != 1 { t.Fatal(\"A\") } }\nfunc ExampleDoc() { fmt.Println(B() + 0) }\nfunc ExampleRun() { fmt.Println(B())\n// Output: 2\n}\nfunc ExampleEmpty() { _ = B()\n// Output:\n}\n"}
	editA := map[string]string{"a.go": "package goexec\n\nfunc A() int { return 1 + 0 }\nfunc B() int { return 2 }\n"}
	editB := map[string]string{"a.go": "package goexec\n\nfunc A() int { return 1 }\nfunc B() int { return 2 + 0 }\n"}
	badBuild := map[string]string{"a_test.go": "//go:build (\n\n" + baseFiles["a_test.go"] + "\n// edit\n"}
	badBuild["a_test.go"] = "//go:build (\n\npackage goexec\nimport (\n\t\"fmt\"\n\t\"testing\"\n)\nfunc TestReal(t *testing.T) {\n\tif A() != 1 + 0 { t.Fatal(\"A\") }\n}\nfunc ExampleDoc() {\n\tfmt.Println(B())\n}\nfunc ExampleRun() {\n\tfmt.Println(B())\n\t// Output: 2\n}\nfunc ExampleEmpty() {\n\t_ = B()\n\t// Output:\n}"
	goflags := map[string]string{"GOFLAGS": "-tags=integration"}
	for _, tc := range []struct {
		name    string
		edits   map[string]string
		changed []string
		cfg     config.GateTest
		env     map[string]string
		want    []string
	}{
		{"doc_only_example", docEdit, []string{"a_test.go"}, config.GateTest{Runner: "go"}, nil, []string{noAffectedTests}},
		{"ignored_tag", map[string]string{"ignored_test.go": "//go:build ignore\n\npackage goexec\nimport \"testing\"\nfunc TestIgnored(t *testing.T) { _ = A() + 1 }\n"}, []string{"ignored_test.go"}, config.GateTest{Runner: "go"}, nil, []string{noAffectedTests}},
		{"other_os_tag", map[string]string{"other_test.go": "//go:build " + otherOS + "\n\npackage goexec\nimport \"testing\"\nfunc TestOtherOS(t *testing.T) { _ = A() + 1 }\n"}, []string{"other_test.go"}, config.GateTest{Runner: "go"}, nil, []string{noAffectedTests}},
		{"not_race_under_race", map[string]string{"not_race_test.go": "//go:build !race\n\npackage goexec\nimport \"testing\"\nfunc TestNotRace(t *testing.T) { _ = A() + 1 }\n"}, []string{"not_race_test.go"}, config.GateTest{Runner: "go", Args: []string{"-race"}}, nil, []string{noAffectedTests}},
		{"not_integ_under_goflags", map[string]string{"not_integ_test.go": "//go:build !integration\n\npackage goexec\nimport \"testing\"\nfunc TestNotInteg(t *testing.T) { _ = A() + 1 }\n"}, []string{"not_integ_test.go"}, config.GateTest{Runner: "go"}, goflags, []string{noAffectedTests}},
		{"edit_a_default", editA, []string{"a.go"}, config.GateTest{Runner: "go"}, nil, []string{".::TestNotInteg,.::TestNotRace,.::TestReal"}},
		{"edit_a_customtag", editA, []string{"a.go"}, config.GateTest{Runner: "go", Args: []string{"-tags=customtag"}}, nil, []string{".::TestNotInteg,.::TestNotRace,.::TestReal,.::TestTagged"}},
		{"edit_a_race", editA, []string{"a.go"}, config.GateTest{Runner: "go", Args: []string{"-race"}}, nil, []string{".::TestNotInteg,.::TestReal"}},
		{"edit_a_goflags", editA, []string{"a.go"}, config.GateTest{Runner: "go"}, goflags, []string{".::TestInteg,.::TestNotRace,.::TestReal"}},
		{"edit_a_skip", editA, []string{"a.go"}, config.GateTest{Runner: "go", Args: []string{"-skip", "^TestReal$"}}, nil, []string{".::TestNotInteg,.::TestNotRace"}},
		{"edit_a_skip_alt_mixed_depth", editA, []string{"a.go"}, config.GateTest{Runner: "go", Args: []string{"-skip", "^TestReal$|^TestNotRace$/^sub$"}}, nil, []string{".::TestNotInteg,.::TestNotRace"}},
		{"edit_a_run", editA, []string{"a.go"}, config.GateTest{Runner: "go", Args: []string{"-run", "^TestReal$"}}, nil, []string{".::TestReal"}},
		{"edit_a_run_alt_mixed_depth", editA, []string{"a.go"}, config.GateTest{Runner: "go", Args: []string{"-run", "^TestReal$/^sub$|^TestNotRace$"}}, nil, []string{".::TestNotRace,.::TestReal"}},
		{"malformed_build_tag", badBuild, []string{"a_test.go"}, config.GateTest{Runner: "go"}, nil, []string{".::TestReal"}},
		{"edit_b_examples", editB, []string{"a.go"}, config.GateTest{Runner: "go"}, nil, []string{".::ExampleEmpty,.::ExampleRun"}},
	} {
		if got := selectFor(tc.edits, tc.changed, tc.cfg, tc.env); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s selection = %q; want %q", tc.name, got, tc.want)
		}
	}

	// unverifiedCases after an incomplete All run shares the same executable filter including GOFLAGS/-race/-skip.
	unverified, err := unverifiedCases(t.Context(), baseDir, goflags, &selectRange{
		from: func(context.Context) (*codegraph.Graph, error) { return baseGraph, nil },
	}, config.GateTest{Runner: "go", Args: []string{"-race", "-skip", "^ExampleEmpty$"}}, []string{".::TestReal"})
	designOK(t, err)
	if want := []string{".::ExampleRun", ".::TestInteg"}; !reflect.DeepEqual(unverified, want) {
		t.Fatalf("unverifiedCases = %q; want %q", unverified, want)
	}
}
