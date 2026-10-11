package gitops

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

const ghProgram = `package main
import("encoding/json"; "fmt"; "os"; "strconv")
func main() {
 cwd, _ := os.Getwd()
 data, _ := json.Marshal(struct { Args []string; Cwd, Prompt, Notifier, Inherited string }{
  os.Args, cwd, os.Getenv("GH_PROMPT_DISABLED"), os.Getenv("GH_NO_UPDATE_NOTIFIER"), os.Getenv("GH_TEST_INHERITED"),
 })
 if err := os.WriteFile(os.Getenv("GH_TEST_RECORD"), data, 0600); err != nil { panic(err) }
 fmt.Fprint(os.Stderr, "diagnostic")
 if out, ok := os.LookupEnv("GH_TEST_OUTPUT"); ok { fmt.Print(out) } else {
 switch os.Args[2] {
 case "list": fmt.Print("[{\"number\":42,\"url\":\"https://github.com/org/repo/pull/42\",\"isDraft\":true}]")
 case "create": fmt.Println("https://github.com/org/repo/pull/42")
 case "view":
  if os.Args[5] == "headRefOid" { fmt.Print("{\"headRefOid\":\"" + "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" + "\"}") } else {
   fmt.Print("{\"mergeCommit\":{\"oid\":\"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\"}}")
  }
 }
 }
 code, _ := strconv.Atoi(os.Getenv("GH_TEST_EXIT"))
 if verb := os.Getenv("GH_TEST_FAIL_VERB"); verb != "" && os.Args[2] != verb { code = 0 }
 os.Exit(code)
}
`

func fakeHosting(t *testing.T) (GitHub, string) {
	dir := t.TempDir()
	source := filepath.Join(dir, "fake.go")
	if err := os.WriteFile(source, []byte(ghProgram), 0600); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "gh.exe")
	cmd := exec.Command("go", "build", "-o", binary, source)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake gh: %v\n%s", err, out)
	}
	record := filepath.Join(dir, "argv.json")
	t.Setenv("GH_TEST_RECORD", record)
	t.Setenv("GH_TEST_INHERITED", "inherited value")
	t.Setenv("GH_PROMPT_DISABLED", "0")
	t.Setenv("GH_NO_UPDATE_NOTIFIER", "0")
	return GitHub{ProjectPath: dir, Executable: binary}, record
}

func checkGh(t *testing.T, h GitHub, path string, records []CommandResult, args ...string) {
	var data struct {
		Args                             []string
		Cwd, Prompt, Notifier, Inherited string
	}
	out, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out, &data); err != nil {
		t.Fatal(err)
	}
	want := append([]string{h.Executable}, args...)
	if !reflect.DeepEqual(data.Args, want) || !samePath(data.Cwd, h.ProjectPath) || data.Prompt != "1" || data.Notifier != "1" || data.Inherited != "inherited value" {
		t.Fatalf("child invocation: %+v, want argv %v cwd %s", data, want, h.ProjectPath)
	}
	r := records[len(records)-1]
	if !reflect.DeepEqual(r.Argv, want) || r.ExitCode != 0 || r.Stderr != "diagnostic" {
		t.Fatalf("command record: %+v, want %v", r, want)
	}
}

func TestHostingCommandFailures(t *testing.T) {
	h, _ := fakeHosting(t)
	ctx := context.Background()
	t.Setenv("GH_TEST_EXIT", "7")
	records, err := h.CommentIssue(ctx, 42, "body")
	var exit *exec.ExitError
	if !errors.As(err, &exit) || len(records) != 1 || records[0].ExitCode != 7 || records[0].Stderr != "diagnostic" {
		t.Fatal(records, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if records, err := h.CloseIssue(canceled, 42, ""); !errors.Is(err, context.Canceled) || records[0].ExitCode != -1 {
		t.Fatal(records, err)
	}
	h.Executable = filepath.Join(h.ProjectPath, "missing.exe")
	if records, err := h.CommentIssue(ctx, 42, "body"); err == nil || records[0].ExitCode != -1 {
		t.Fatal(records, err)
	}
}

func TestHostingDefaultExecutable(t *testing.T) {
	h, _ := fakeHosting(t)
	// Supply both names so PATH lookup works without platform-specific branches.
	data, err := os.ReadFile(h.Executable)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.ProjectPath, "gh"), data, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", h.ProjectPath+string(os.PathListSeparator)+os.Getenv("PATH"))
	h.Executable = ""
	t.Setenv("GH_TEST_OUTPUT", "https://github.com/org/repo/issues/42")
	n, _, records, err := h.CreateIssue(context.Background(), "title", "body")
	if err != nil || n != 42 || records[0].Argv[0] != "gh" {
		t.Fatal(n, records, err)
	}
}
