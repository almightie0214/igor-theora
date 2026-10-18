package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const modulePath = "github.com/almightie0214/igor-theora"

func TestGateTestGroups(t *testing.T) {
	for _, tc := range []struct {
		name             string
		input, rest, cmd []string
	}{
		{"both", []string{"./cmd/theora", "./alpha", "./beta"}, []string{"alpha", "beta"}, []string{"cmd/theora"}},
		{"cmd", []string{"./cmd/theora"}, nil, []string{"cmd/theora"}},
		{"rest", []string{"./alpha", "./other/cmd/theora"}, []string{"alpha", "other/cmd/theora"}, nil},
		{"duplicates and pattern", []string{"./cmd/theora", "./...", "./alpha", "./..."}, []string{"alpha", "beta", "other/cmd/theora"}, []string{"cmd/theora"}},
		{"all", []string{"--all"}, []string{"alpha", "beta", "other/cmd/theora"}, []string{"cmd/theora"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := newModule(t, "")
			var output bytes.Buffer
			var calls [][]string
			command := func(args []string, stdout, stderr io.Writer) error {
				calls = append(calls, append([]string(nil), args...))
				return inModule(dir, args, stdout, stderr)
			}
			code := execute(append([]string{"-timeout=2m"}, tc.input...), &output, &output, command)
			if code != 0 {
				t.Fatalf("exit=%d\n%s", code, &output)
			}
			var want [][]string
			for _, group := range [][]string{tc.rest, tc.cmd} {
				if len(group) > 0 {
					want = append(want, testArgs(group))
				}
			}
			if !reflect.DeepEqual(calls[1:], want) {
				t.Fatalf("commands=%q, want=%q\n%s", calls, want, &output)
			}
			assertTrace(t, dir, tc.rest, tc.cmd)
			if strings.Count(output.String(), " start argv=") != len(want) || strings.Count(output.String(), " end exit=0 argv=") != len(want) {
				t.Fatalf("missing command boundaries:\n%s", &output)
			}
		})
	}
}

func TestGateTestStopsOnFailure(t *testing.T) {
	for _, failed := range []string{"alpha", "cmd/theora"} {
		t.Run(failed, func(t *testing.T) {
			dir := newModule(t, failed)
			var output bytes.Buffer
			var tests int
			command := func(args []string, stdout, stderr io.Writer) error {
				if args[0] == "test" {
					tests++
				}
				return inModule(dir, args, stdout, stderr)
			}
			code := execute([]string{"-timeout=2m", "./cmd/theora", "./alpha"}, &output, &output, command)
			wantTests := 2
			var wantCmd []string = []string{"cmd/theora"}
			if failed == "alpha" {
				wantTests, wantCmd = 1, nil
			}
			if code == 0 || tests != wantTests || !strings.Contains(output.String(), " end exit=1 argv=") || !strings.Contains(output.String(), "fixture failure") {
				t.Fatalf("exit=%d tests=%d\n%s", code, tests, &output)
			}
			assertTrace(t, dir, []string{"alpha"}, wantCmd)
		})
	}
}

func TestGateTestListFailure(t *testing.T) {
	for _, pattern := range []string{"./absent", "./absent/..."} {
		t.Run(pattern, func(t *testing.T) {
			dir := newModule(t, "")
			var output bytes.Buffer
			calls := 0
			command := func(args []string, stdout, stderr io.Writer) error {
				calls++
				if args[0] != "list" {
					t.Fatalf("tests ran after list failure: %q", args)
				}
				return inModule(dir, args, stdout, stderr)
			}
			code := execute([]string{"-timeout=2m", pattern}, &output, &output, command)
			if code == 0 || calls != 1 {
				t.Fatalf("exit=%d calls=%d output=%s", code, calls, &output)
			}
			if _, err := os.Stat(filepath.Join(dir, "trace")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("tests ran: %v", err)
			}
		})
	}
	for _, mode := range []string{"failed", "empty", "partial failure"} {
		t.Run(mode, func(t *testing.T) {
			var output bytes.Buffer
			calls := 0
			command := func(args []string, stdout, stderr io.Writer) error {
				calls++
				if !reflect.DeepEqual(args, []string{"list", "--", "./missing/..."}) {
					t.Fatalf("unexpected command: %q", args)
				}
				if mode == "partial failure" {
					fmt.Fprintln(stdout, modulePath+"/alpha")
				}
				if mode != "empty" {
					return errors.New("list fixture failed")
				}
				return nil
			}
			code := execute([]string{"-timeout=2m", "./missing/..."}, &output, &output, command)
			if code == 0 || calls != 1 || strings.Contains(output.String(), "start argv=") {
				t.Fatalf("exit=%d calls=%d output=%s", code, calls, &output)
			}
		})
	}
}

func TestGateTestArgs(t *testing.T) {
	for _, args := range [][]string{
		nil, {"-timeout=2m"}, {"./alpha"}, {"-timeout=0", "./alpha"},
		{"-timeout=-1s", "./alpha"}, {"-timeout=bad", "./alpha"},
		{"-timeout=2m", ""}, {"-timeout=2m", "./alpha", "-run=none"},
	} {
		var output bytes.Buffer
		code := execute(args, &output, &output, func([]string, io.Writer, io.Writer) error {
			t.Fatalf("invalid args invoked go: %q", args)
			return nil
		})
		if code == 0 || output.Len() == 0 {
			t.Fatalf("args=%q exit=%d output=%s", args, code, &output)
		}
	}
}

func newModule(t *testing.T, failed string) string {
	dir := t.TempDir()
	writeText(t, filepath.Join(dir, "go.mod"), "module "+modulePath+"\n\ngo 1.26\n")
	for _, pkg := range []string{"alpha", "beta", "cmd/theora", "other/cmd/theora"} {
		source := fmt.Sprintf(`package fixture
import ("flag"; "os"; "testing")
func TestFixture(t *testing.T) {
 if got := flag.Lookup("test.timeout").Value.String(); got != "2m0s" { t.Fatalf("timeout=%%s", got) }
 file, err := os.OpenFile(%s, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
 if err != nil { t.Fatal(err) }
 _, err = file.WriteString(%s)
 closeErr := file.Close()
 if err != nil || closeErr != nil { t.Fatalf("write=%%v close=%%v", err, closeErr) }
 if %t { t.Fatal("fixture failure") }
}
`, strconv.Quote(filepath.Join(dir, "trace")), strconv.Quote(pkg+"\n"), pkg == failed)
		writeText(t, filepath.Join(dir, filepath.FromSlash(pkg), "fixture_test.go"), source)
	}
	return dir
}

func writeText(t *testing.T, path, text string) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func inModule(dir string, args []string, stdout, stderr io.Writer) error {
	cmd := exec.Command("go", args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, stdout, stderr
	return cmd.Run()
}

func testArgs(packages []string) []string {
	args := []string{"test"}
	for _, pkg := range packages {
		args = append(args, modulePath+"/"+pkg)
	}
	return append(args, "-count=1", "-timeout=2m0s")
}

func assertTrace(t *testing.T, dir string, rest, cmd []string) {
	data, err := os.ReadFile(filepath.Join(dir, "trace"))
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Fields(string(data))
	if len(got) != len(rest)+len(cmd) {
		t.Fatalf("executed=%q, want rest=%q then cmd=%q", got, rest, cmd)
	}
	// Other packages retain go test's parallelism; only the group order is fixed.
	sort.Strings(got[:len(rest)])
	want := append(append([]string(nil), rest...), cmd...)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("execution order=%q, want=%q", got, want)
	}
}
