package engine

import (
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
)

type gateDecisionCase struct {
	name, stdout, stderr, module  string
	files, argv, want             []string
	outCut, errCut, passed, empty bool
	exit                          *int
}

func TestMergedGateRerunDecision(t *testing.T) {
	t.Parallel()
	cases := gateDecisionCases()
	if len(cases) < 35 {
		t.Fatalf("decision cases = %d; want at least 35", len(cases))
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			command := goPackageFailure(test.stdout, test.stderr)
			command.StdoutTruncated, command.StderrTruncated = test.outCut, test.errCut
			if test.argv != nil {
				command.Argv = test.argv
			}
			if test.exit != nil {
				command.ExitCode = *test.exit
			}
			report := gate.Report{Passed: test.passed, Commands: []gate.CommandResult{command}}
			if test.empty {
				report.Commands = nil
			}
			got := gateRerunPackages(report, []byte(test.module), test.files)
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("rerun packages = %v; want %v (report=%+v, module=%q, files=%v)", got, test.want, report, test.module, test.files)
			}
		})
	}
}

func gateDecisionCases() []gateDecisionCase {
	const valid = "FAIL\texample.org/project/other\t0.100s\n"
	const module = "module example.org/project\n\ngo 1.26\n"
	cases := []gateDecisionCase{
		// RerunsUntouchedPackage: use both full streams, not capped feedback.
		{name: "untouched full streams", stdout: strings.Repeat("log\n", 20000) + "--- FAIL: TestOther\nFAIL\nFAIL\texample.org/project/other\t0.123s\n", stderr: "FAIL\texample.org/project/second\t1.200s\n", want: []string{"other", "second"}},
		{name: "merged module", module: "module example.org/new\n\ngo 1.26\n", stdout: "FAIL\texample.org/new/other\t0.100s\n", want: []string{"other"}},
		{name: "mixed touched package", stdout: valid, stderr: "FAIL\texample.org/project/changed\t0.100s\n", files: []string{"changed/sub/file.go"}},
		{name: "root only checks root files", stdout: "FAIL\texample.org/project\t0.100s\n", want: []string{"."}},
		// NoRerunForTouchedPackage (all three original cases).
		{name: "touched package", stdout: valid, files: []string{"other/file.go"}},
		{name: "touched descendant", stdout: valid, files: []string{"other/sub/file.go"}},
		{name: "touched root", stdout: "FAIL\texample.org/project\t0.100s\n", files: []string{"root.txt"}},
		// NoRerunForBuildFailure (all fifteen original cases).
		{name: "build", stdout: "FAIL\texample.org/project/other [build failed]\n"},
		{name: "mixed build", stdout: valid, stderr: "FAIL\texample.org/project/bad [build failed]\n"},
		{name: "setup", stdout: valid, stderr: "[setup failed]\n"},
		{name: "bad summary", stdout: valid + "FAIL\texample.org/project/bad\n"},
		{name: "bad time", stdout: valid + "FAIL\texample.org/project/bad\tunknown\n"},
		{name: "no packages", stdout: "--- FAIL: TestOther\nFAIL\n"},
		{name: "not Go", stdout: valid, argv: []string{"other", "test"}},
		{name: "not test", stdout: valid, argv: []string{"go", "build"}},
		{name: "stdout cut", stdout: valid, outCut: true},
		{name: "stderr cut", stdout: valid, errCut: true},
		{name: "module changed", stdout: valid, files: []string{"go.mod"}},
		{name: "sum changed", stdout: valid, files: []string{"go.sum"}},
		{name: "gate changed", stdout: valid, files: []string{"theora.gate.json"}},
		{name: "external module", stdout: valid + "FAIL\texample.net/project/other\t0.100s\n"},
		{name: "module prefix", stdout: "FAIL\texample.org/project-other\t0.100s\n"},
	}
	for _, pkg := range []string{"../project", "example.org/project/../other", "example.org/project//other", "example.org/project\\other", "/example.org/project"} {
		cases = append(cases, gateDecisionCase{name: "ambiguous " + pkg, stdout: "FAIL\t" + pkg + "\t0.100s\n"})
	}
	// Default merged module for the cases above.
	for i := range cases {
		if cases[i].module == "" {
			cases[i].module = module
		}
	}
	// WithoutModuleDoesNotRerun: distinguish missing from malformed module lines.
	for i, content := range []string{"", "go 1.26\n", "module\n", "module example.org/project extra\n", "module ../project\n"} {
		cases = append(cases, gateDecisionCase{name: "invalid module " + string(rune('A'+i)), module: content, stdout: valid})
	}
	zero := 0
	cases = append(cases,
		gateDecisionCase{name: "passed report", module: module, stdout: valid, passed: true},
		gateDecisionCase{name: "empty commands", module: module, empty: true},
		gateDecisionCase{name: "successful command", module: module, stdout: valid, exit: &zero},
		gateDecisionCase{name: "duplicate CRLF streams", module: module, stdout: strings.ReplaceAll(valid, "\n", "\r\n"), stderr: valid, want: []string{"other"}},
		gateDecisionCase{name: "sibling prefix untouched", module: module, stdout: valid, files: []string{"other-name/file.go"}, want: []string{"other"}},
		gateDecisionCase{name: "malformed quoted module", module: "module \"unclosed\n", stdout: valid},
	)
	for i := range cases {
		if cases[i].files == nil {
			cases[i].files = []string{"changed/file.go"}
		}
	}
	return cases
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
