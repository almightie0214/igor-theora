package gate

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func affectedArgs(mode string, args ...string) []string {
	return append([]string{os.Args[0], "-test.run=^TestAffectedProcess$", "--", mode}, args...)
}

func TestAffectedProcess(t *testing.T) {
	for i, arg := range os.Args {
		if arg != "--" {
			continue
		}
		args := os.Args[i+1:]
		switch args[0] {
		case "select":
			data, err := io.ReadAll(os.Stdin)
			if err != nil || os.WriteFile(args[1], data, 0600) != nil {
				os.Exit(9)
			}
			fmt.Print(args[2])
		case "fail":
			fmt.Println("selector failed")
			fmt.Fprintln(os.Stderr, "selector stderr")
			os.Exit(7)
		case "args":
			fmt.Print(strings.Join(args[1:], "\n"))
		case "progress", "large", "stream":
			printPackageLines(args)
		}
		os.Exit(0)
	}
}

func printPackageLines(args []string) {
	if args[0] == "large" {
		fmt.Print("ok m/toolong " + strings.Repeat("x", (1<<20)+1) + "\n")
	}
	fmt.Print("ok  \tm/a\t0.1s\n")
	if args[0] == "stream" {
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			if _, err := os.Stat(args[1]); err == nil {
				break
			}
			<-ticker.C
		}
	}
	fmt.Print("--- FAIL: TestX\nFAIL\tm/b\t0.2s\nFAIL\n?   \tm/c\t[no test files]\n")
	// Duplicate and indented lines do not describe another completed package.
	fmt.Print("ok\tm/a\t0.1s\n    ok m/indented 0.1s\n")
}

func TestGateAffectedExpands(t *testing.T) {
	dir := t.TempDir()
	trace := filepath.Join(dir, "stdin")
	commands := [][]string{affectedArgs("args", "before", "{affected}", "after", "{affected}")}
	original := append([]string(nil), commands[0]...)
	report, err := Run(context.Background(), dir, commands, Options{
		Affected: affectedArgs("select", trace, "./one\r\n\n./two\n"), ChangedFiles: []string{"old.go", "new.go"},
	})
	if err != nil || !report.Passed || !reflect.DeepEqual(report.Affected, []string{"./one", "./two"}) {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	if len(report.Commands) != 2 || string(report.Commands[1].Stdout) != "before\n./one\n./two\nafter\n./one\n./two" {
		t.Fatalf("expanded=%+v", report.Commands)
	}
	data, err := os.ReadFile(trace)
	if err != nil || string(data) != "old.go\nnew.go\n" {
		t.Fatalf("stdin=%q err=%v", data, err)
	}
	if !reflect.DeepEqual(commands[0], original) {
		t.Fatal("mutated definition")
	}
}

func TestGateAffectedEmptySkipsCommand(t *testing.T) {
	dir := t.TempDir()
	report, err := Run(context.Background(), dir, [][]string{
		{filepath.Join(dir, "must-not-start"), "{affected}"}, affectedArgs("args", "other ran"),
	}, Options{Affected: affectedArgs("select", filepath.Join(dir, "stdin"), "\n\r\n")})
	if err != nil || !report.Passed || report.Affected == nil || len(report.Affected) != 0 || len(report.Commands) != 3 {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	if report.Commands[1].Skipped != "no affected packages" || string(report.Commands[2].Stdout) != "other ran" {
		t.Fatalf("commands=%+v", report.Commands)
	}
}

func TestGateAffectedFailureFailsGate(t *testing.T) {
	report, err := Run(context.Background(), t.TempDir(), [][]string{affectedArgs("args", "{affected}")}, Options{Affected: affectedArgs("fail")})
	if err == nil || report.Passed || len(report.Commands) != 1 || report.Commands[0].ExitCode != 7 || string(report.Commands[0].Stdout) != "selector failed\n" || string(report.Commands[0].Stderr) != "selector stderr\n" {
		t.Fatalf("report=%+v err=%v", report, err)
	}
}

func TestGateWithoutAffectedUnchanged(t *testing.T) {
	for _, selector := range [][]string{nil, {"absent-selector"}} {
		report, err := Run(context.Background(), t.TempDir(), [][]string{affectedArgs("args", "plain")}, Options{Affected: selector})
		if err != nil || !report.Passed || report.Affected != nil || len(report.Commands) != 1 || string(report.Commands[0].Stdout) != "plain" {
			t.Fatalf("report=%+v err=%v", report, err)
		}
	}
}

func TestGatePlaceholderWithoutAffectedRejected(t *testing.T) {
	report, err := Run(context.Background(), t.TempDir(), [][]string{affectedArgs("args", "{affected}")}, Options{All: true})
	if err == nil || err.Error() != "gate.json: {affected} without affected" || report.Passed || len(report.Commands) != 0 {
		t.Fatalf("report=%+v err=%v", report, err)
	}
}

func TestGateAffectedTruncatedFails(t *testing.T) {
	report, err := Run(context.Background(), t.TempDir(), [][]string{affectedArgs("args", "{affected}")}, Options{Affected: affectedArgs("select", filepath.Join(t.TempDir(), "stdin"), "./one\n./two\n"), OutputLimit: 8})
	if err == nil || report.Passed || len(report.Commands) != 1 || !report.Commands[0].StdoutTruncated {
		t.Fatalf("report=%+v err=%v", report, err)
	}
}
