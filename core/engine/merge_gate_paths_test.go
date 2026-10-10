package engine

import (
	"context"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestMergedGateUsesMergedModule(t *testing.T) {
	t.Parallel()
	command := goPackageFailure("FAIL\texample.org/new/other\t0.100s\n", "")
	f, _ := newMergedCheck(t, command, "changed/file.go")
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		f.write("go.mod", "module example.org/new\n\ngo 1.26\n")
		f.gitCmd("add", "go.mod")
		f.gitCmd("commit", "-qm", "Change module in integration")
		f.gitCmd("update-ref", "refs/heads/goal/g1", "HEAD")
		return passReview(), nil
	})
	f.done()
	gates := runsAt(f.runs("t1"), "gate")
	if len(gates) != 3 || gates[2].Status != "succeeded" {
		t.Fatalf("did not read merged module: %+v", gates)
	}
}

func TestMergedGateWithoutModuleDoesNotRerun(t *testing.T) {
	t.Parallel()
	for _, content := range []string{"", "go 1.26\n", "module\n", "module example.org/project extra\n", "module ../project\n"} {
		t.Run(content, func(t *testing.T) {
			t.Parallel()
			f, g := newMergedCheck(t, goPackageFailure("FAIL\texample.org/project/other\t0.100s\n", ""), "changed/file.go")
			f.write("go.mod", content)
			f.gitCmd("add", "go.mod")
			f.gitCmd("commit", "-qm", "Invalid module for package mapping")
			assertNoMergedRerun(t, f, g)
		})
	}
}

func TestMergedGateRootPackageOnlyChecksRootFiles(t *testing.T) {
	t.Parallel()
	f, _ := newMergedCheck(t, goPackageFailure("FAIL\texample.org/project\t0.100s\n", ""), "changed/file.go")
	f.done()
	merges := runsAt(f.runs("t1"), "merge")
	notes := mergedNotes(t, f, merges[0])
	if len(notes) != 1 || !reflect.DeepEqual(notes[0].Packages, []string{"."}) {
		t.Fatalf("root package mapping: %+v", notes)
	}
}

func TestMergedGateMixedTouchedPackageDoesNotRerun(t *testing.T) {
	t.Parallel()
	command := goPackageFailure("FAIL\texample.org/project/other\t0.100s\n", "FAIL\texample.org/project/changed\t0.100s\n")
	f, g := newMergedCheck(t, command, "changed/sub/file.go")
	assertNoMergedRerun(t, f, g)
}

func TestGateModuleLine(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ input, want string }{
		{"// module fake\n\n module example.org/project // comment\n", "example.org/project"},
		{"module \"example.org/project\"\n", "example.org/project"},
		{"module example.org/first\nmodule example.org/second\n", "example.org/first"},
		{"module \"unclosed\n", ""},
	} {
		if got := gateModule([]byte(test.input)); got != test.want {
			t.Errorf("gateModule(%q) = %q, want %q", test.input, got, test.want)
		}
	}
}

func TestFailedGoPackagesRejectsAmbiguousPaths(t *testing.T) {
	t.Parallel()
	for _, pkg := range []string{"../project", "example.org/project/../other", "example.org/project//other", "example.org/project\\other", "/example.org/project"} {
		command := goPackageFailure("FAIL\t"+pkg+"\t0.100s\n", "")
		f, g := newMergedCheck(t, command, "changed/file.go")
		assertNoMergedRerun(t, f, g)
	}
}
