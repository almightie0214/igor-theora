package gitops

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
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

func TestHostingRunsGh(t *testing.T) {
	h, path := fakeHosting(t)
	ctx := context.Background()
	body := filepath.Join(h.ProjectPath, "body with spaces.md")
	t.Run("OpenPR", func(t *testing.T) {
		n, link, draft, found, records, err := h.OpenPR(ctx, "main", "core/p2")
		if err != nil || n != 42 || link != "https://github.com/org/repo/pull/42" || !draft || !found || len(records) != 1 {
			t.Fatalf("OpenPR: %d %q %v %v %v", n, link, draft, found, err)
		}
		checkGh(t, h, path, records, "pr", "list", "--base", "main", "--head", "core/p2", "--state", "open", "--json", "number,url,isDraft")
		if records[0].Stdout != `[{"number":42,"url":"https://github.com/org/repo/pull/42","isDraft":true}]` {
			t.Fatal(records)
		}
	})
	t.Run("CreatePR", func(t *testing.T) {
		n, link, records, err := h.CreatePR(ctx, "main", "core/p2", "Goal title", body)
		if err != nil || n != 42 || link != "https://github.com/org/repo/pull/42" || len(records) != 1 {
			t.Fatalf("CreatePR: %d %q %v", n, link, err)
		}
		checkGh(t, h, path, records, "pr", "create", "--draft", "--base", "main", "--head", "core/p2", "--title", "Goal title", "--body-file", body)
	})
	t.Run("CommentPR", func(t *testing.T) {
		records, err := h.CommentPR(ctx, 42, body)
		if err != nil || len(records) != 1 {
			t.Fatal(err, records)
		}
		checkGh(t, h, path, records, "pr", "comment", "42", "--body-file", body)
	})
	t.Run("PRHead", func(t *testing.T) {
		head, records, err := h.PRHead(ctx, 42)
		if err != nil || head != strings.Repeat("a", 40) || len(records) != 1 {
			t.Fatal(head, err, records)
		}
		checkGh(t, h, path, records, "pr", "view", "42", "--json", "headRefOid")
	})
	t.Run("ReadyPR", func(t *testing.T) {
		records, err := h.ReadyPR(ctx, 42)
		if err != nil || len(records) != 1 {
			t.Fatal(err, records)
		}
		checkGh(t, h, path, records, "pr", "ready", "42")
	})
	t.Run("MergePR", func(t *testing.T) {
		merged, records, err := h.MergePR(ctx, 42, strings.Repeat("a", 40))
		if err != nil || merged != strings.Repeat("b", 40) || len(records) != 2 {
			t.Fatal(merged, err, records)
		}
		if !reflect.DeepEqual(records[0].Argv, []string{h.Executable, "pr", "merge", "42", "--merge", "--match-head-commit", strings.Repeat("a", 40)}) || records[0].ExitCode != 0 || records[0].Stderr != "diagnostic" {
			t.Fatal(records)
		}
		checkGh(t, h, path, records, "pr", "view", "42", "--json", "mergeCommit")
	})
}

func TestHostingMergeMatchesHead(t *testing.T) {
	h, path := fakeHosting(t)
	ctx := context.Background()
	head := strings.Repeat("a", 40)
	merged, records, err := h.MergePR(ctx, 42, head)
	if err != nil || merged != strings.Repeat("b", 40) || len(records) != 2 {
		t.Fatal(merged, records, err)
	}
	want := []string{h.Executable, "pr", "merge", "42", "--merge", "--match-head-commit", head}
	if !reflect.DeepEqual(records[0].Argv, want) || records[0].ExitCode != 0 {
		t.Fatal(records)
	}
	checkGh(t, h, path, records, "pr", "view", "42", "--json", "mergeCommit")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	for _, head := range []string{"HEAD", "", strings.Repeat("A", 40), strings.Repeat("g", 40), strings.Repeat("a", 64)} {
		if _, records, err := h.MergePR(ctx, 42, head); err == nil || len(records) != 0 {
			t.Fatalf("accepted %q: %v %v", head, records, err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("gh ran for invalid head %q: %v", head, err)
		}
	}
}

func TestHostingEmptyAndInvalidOutput(t *testing.T) {
	h, _ := fakeHosting(t)
	ctx := context.Background()
	t.Setenv("GH_TEST_OUTPUT", "[]")
	_, _, _, found, records, err := h.OpenPR(ctx, "main", "topic")
	if err != nil || found || len(records) != 1 {
		t.Fatal(found, records, err)
	}
	for _, output := range []string{"not json", "{}", `[{"number":42}]`} {
		t.Setenv("GH_TEST_OUTPUT", output)
		if _, _, _, _, records, err := h.OpenPR(ctx, "main", "topic"); err == nil || len(records) != 1 {
			t.Fatal(output, records, err)
		}
	}
	for _, output := range []string{"bad URL", "https://github.com/org/repo/pull/no-number"} {
		t.Setenv("GH_TEST_OUTPUT", output)
		if _, _, records, err := h.CreatePR(ctx, "main", "topic", "title", "body"); err == nil || len(records) != 1 {
			t.Fatal(output, records, err)
		}
	}
	for _, output := range []string{"not json", "{}", `{"mergeCommit":null}`} {
		t.Setenv("GH_TEST_OUTPUT", output)
		if _, records, err := h.PRHead(ctx, 42); err == nil || len(records) != 1 {
			t.Fatal(output, records, err)
		}
		if _, records, err := h.MergePR(ctx, 42, strings.Repeat("a", 40)); err == nil || len(records) != 2 {
			t.Fatal(output, records, err)
		}
	}
}

func TestHostingCommandFailures(t *testing.T) {
	h, _ := fakeHosting(t)
	ctx := context.Background()
	t.Setenv("GH_TEST_EXIT", "7")
	_, _, _, found, records, err := h.OpenPR(ctx, "main", "topic")
	var exit *exec.ExitError
	if found || !errors.As(err, &exit) || records[0].ExitCode != 7 || records[0].Stderr != "diagnostic" || records[0].Stdout == "" {
		t.Fatal(found, records, err)
	}
	_, records, err = h.MergePR(ctx, 42, strings.Repeat("a", 40))
	if err == nil || len(records) != 1 || records[0].ExitCode != 7 {
		t.Fatal(records, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if records, err := h.ReadyPR(canceled, 42); !errors.Is(err, context.Canceled) || records[0].ExitCode != -1 {
		t.Fatal(records, err)
	}
	h.Executable = filepath.Join(h.ProjectPath, "missing.exe")
	if records, err := h.CommentPR(ctx, 42, "body"); err == nil || records[0].ExitCode != -1 {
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
	n, _, _, found, records, err := h.OpenPR(context.Background(), "main", "topic")
	if err != nil || n != 42 || !found || records[0].Argv[0] != "gh" {
		t.Fatal(n, found, records, err)
	}
}

func TestHostingMergeQueryFailure(t *testing.T) {
	h, _ := fakeHosting(t)
	t.Setenv("GH_TEST_EXIT", "7")
	t.Setenv("GH_TEST_FAIL_VERB", "view")
	merged, records, err := h.MergePR(context.Background(), 42, strings.Repeat("a", 40))
	if err == nil || merged != "" || len(records) != 2 {
		t.Fatal(merged, records, err)
	}
	if records[0].ExitCode != 0 || records[1].ExitCode != 7 || records[1].Stdout == "" || records[1].Stderr != "diagnostic" {
		t.Fatal(records)
	}
}

func TestHostingRejectsInvalidPRNumbers(t *testing.T) {
	t.Parallel()
	h := GitHub{ProjectPath: t.TempDir(), Executable: "must-not-run-gh"}
	ctx := context.Background()
	for _, n := range []int{0, -1} {
		t.Run("Comment", func(t *testing.T) {
			r, err := h.CommentPR(ctx, n, "body")
			if err == nil || r[0].Argv != nil {
				t.Fatal(r, err)
			}
		})
		t.Run("Head", func(t *testing.T) {
			_, r, err := h.PRHead(ctx, n)
			if err == nil || r[0].Argv != nil {
				t.Fatal(r, err)
			}
		})
		t.Run("Ready", func(t *testing.T) {
			r, err := h.ReadyPR(ctx, n)
			if err == nil || r[0].Argv != nil {
				t.Fatal(r, err)
			}
		})
		t.Run("Merge", func(t *testing.T) {
			_, r, err := h.MergePR(ctx, n, strings.Repeat("a", 40))
			if err == nil || r[0].Argv != nil {
				t.Fatal(r, err)
			}
		})
	}
}
