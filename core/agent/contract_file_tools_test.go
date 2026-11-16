package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFileTools(t *testing.T) {
	t.Run("text operations", checkTextFiles)
	t.Run("authorized git reads and errors", checkGitReads)
	t.Run("search follows the worktree", checkSearchWorktreeList)
	t.Run("search read failure names the file", checkSearchReadFailure)
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"FileToolRejectsBinaryAndBadArguments", checkFileToolRejectsBinaryAndBadArguments},
		{"EditFileRequiresExactlyOneMatch", checkEditFileRequiresExactlyOneMatch},
		{"whole files and byte pages", checkFilePages},
		{"multiple files", checkFileBatch},
		{"batch byte budget", checkFileBatchBudget},
		{"edit context", checkEditContext},
		{"sequential edits", checkEditBatch},
		{"edit arguments", checkEditArguments},
		{"edit batch failures", checkEditBatchFailures},
		{"edit batch byte budget", checkEditBatchBudget},
		{"lane path syntax", checkLanePathSyntax},
		{"lane write locks", checkLaneWriteLocks},
		{"missing paths", checkMissingPaths},
		{"outside files and names", checkOutsideFiles},
		{"outside Git search", checkOutsideSearch},
		{"outside search failures", checkOutsideSearchFailures},
		{"outside read records", checkOutsideReadRecords},
		{"secret reads", checkSecretReads},
		{"secret path identities", checkSecretPathIdentities},
		{"secret search roots", checkSecretSearchRoots},
		{"secret search candidates", checkSecretSearchCandidates},
		{"outside reads disabled", checkOutsideReadOff},
		{"secret denial limit", checkSecretDenialLimit},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkOutsideFiles(t *testing.T) {
	s := Spec{Role: "implementer", Worktree: t.TempDir()}
	outside := t.TempDir()
	putSkillText(t, filepath.Join(s.Worktree, "local"), "inside")
	for _, base := range []string{s.Worktree, outside} {
		for _, dir := range []string{".git", ".theora"} {
			putSkillText(t, filepath.Join(base, dir, "page"), "outside text")
		}
	}
	for _, dir := range []string{".git", ".theora"} {
		path := filepath.Join(outside, dir, "page")
		out, denied := invokeTool(t, s, "read_file", map[string]any{"path": path})
		if denied || out != path+": 1 lines, showing 1-1\n1: outside text\n" {
			t.Fatalf("reserved outside read: %q denied=%v", out, denied)
		}
		base := filepath.Dir(path)
		out, denied = invokeTool(t, s, "list_dir", map[string]any{"path": base})
		if denied || !strings.Contains(out, base) || !strings.Contains(out, "page") {
			t.Fatalf("reserved outside list: %q denied=%v", out, denied)
		}
	}
	out, denied := invokeTool(t, s, "list_dir", map[string]any{"path": outside})
	if denied || !strings.Contains(out, outside) || !strings.Contains(out, ".git/") || !strings.Contains(out, ".theora/") {
		t.Fatalf("outside names: %q denied=%v", out, denied)
	}
	out, denied = invokeTool(t, s, "list_dir", map[string]any{"path": "."})
	if denied || out != "local" {
		t.Fatalf("relative names: %q denied=%v", out, denied)
	}
	checkOutsideBatch(t, s, outside)
}

func checkOutsideBatch(t *testing.T, s Spec, outside string) {
	missing := filepath.Join(outside, "missing", "page")
	out, denied := invokeTool(t, s, "read_file", map[string]any{"paths": []string{"local", filepath.Join(outside, ".git", "page"), missing}})
	parts := strings.Split(out, "\n\n")
	if denied || len(parts) != 3 {
		t.Fatalf("mixed paths: %q denied=%v", out, denied)
	}
	filePage(t, "local", parts[0], 1, 1)
	filePage(t, filepath.Join(outside, ".git", "page"), parts[1], 1, 1)
	if !strings.HasPrefix(parts[2], "tool_error: not found: "+jsonString(missing)) ||
		!strings.Contains(parts[2], strings.TrimSuffix(jsonString(outside), `"`)) || !strings.Contains(parts[2], `has [".git/",".theora/"]`) {
		t.Fatalf("outside missing parent: %q", parts[2])
	}
}

func checkOutsideSearch(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s := Spec{Role: "reviewer", Worktree: t.TempDir()}
	outside := t.TempDir()
	repo := Spec{Worktree: outside}
	for name, text := range map[string]string{
		"a.txt": "needle tracked\n", "deleted.txt": "needle deleted\n", "ignored.txt": "needle ignored\n",
		"sub/b.txt": "needle nested\n", "sibling/target.txt": "needle sibling\n", "binary.txt": "needle\x00binary",
	} {
		putSkillText(t, filepath.Join(outside, name), text)
	}
	searchGit(t, repo, "init", "-q")
	searchGit(t, repo, "add", "-A")
	putSkillText(t, filepath.Join(outside, ".gitignore"), "ignored*.txt\n")
	putSkillText(t, filepath.Join(outside, "ignored-untracked.txt"), "needle ignored untracked\n")
	putSkillText(t, filepath.Join(outside, "untracked.txt"), "needle untracked\n")
	if err := os.Remove(filepath.Join(outside, "deleted.txt")); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, path, glob string
		max              int
		files            []string
	}{
		{"all", outside, "", 0, []string{"a.txt", "sibling/target.txt", "sub/b.txt", "untracked.txt"}},
		{"glob", outside, "sub/*.txt", 0, []string{"sub/b.txt"}},
		{"max", outside, "", 1, []string{"a.txt"}},
		{"subdirectory", filepath.Join(outside, "sub"), "", 0, []string{"sub/b.txt"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, denied := invokeTool(t, s, "search", map[string]any{"path": tc.path, "pattern": "needle", "glob": tc.glob, "max": tc.max})
			var want strings.Builder
			for _, name := range tc.files {
				path := filepath.Join(outside, filepath.FromSlash(name))
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				want.WriteString(path + ":1:" + string(data))
			}
			if denied || out != want.String() {
				t.Fatalf("outside search: %q denied=%v want=%q", out, denied, want.String())
			}
		})
	}
	t.Run("subdirectory linked file", func(t *testing.T) {
		linkDir := filepath.Join(outside, "sub", "linked")
		path := filepath.Join(linkDir, "target.txt")
		// Keep a Git candidate beneath the link on both platforms; Windows can use a junction.
		putSkillText(t, path, "before link\n")
		searchGit(t, repo, "add", "sub/linked/target.txt")
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(linkDir); err != nil {
			t.Fatal(err)
		}
		toolDirectoryLink(t, filepath.Join(outside, "sibling"), linkDir)
		out, denied := invokeTool(t, s, "search", map[string]any{"path": filepath.Join(outside, "sub"), "pattern": "needle sibling", "glob": "*.txt"})
		if denied || out != path+":1:needle sibling\n" {
			t.Fatalf("outside link search: %q denied=%v", out, denied)
		}
		out, denied = invokeTool(t, s, "read_file", map[string]any{"path": path})
		if denied || out != path+": 1 lines, showing 1-1\n1: needle sibling\n" {
			t.Fatalf("outside link read: %q denied=%v", out, denied)
		}
	})
}

func checkOutsideSearchFailures(t *testing.T) {
	s := Spec{Role: "reviewer", Worktree: t.TempDir()}
	outside := t.TempDir()
	// Stop Git discovering the enclosing checkout when engine temp lives under .theora/tmp.
	putSkillText(t, filepath.Join(outside, ".git"), "gitdir: missing-repository\n")
	var ignored bytes.Buffer
	err := (commandExecutor{}).ReadGit(t.Context(), outside, &ignored, "ls-files")
	if err == nil || !strings.Contains(err.Error(), "fatal:") {
		t.Fatalf("Git failure lost its stderr: %v", err)
	}
	out, denied := invokeTool(t, s, "search", map[string]any{"path": outside, "pattern": "needle"})
	if denied || !strings.HasPrefix(out, "tool_error:") || !strings.Contains(out, "fatal:") ||
		!strings.Contains(out, "not a git repository") || !strings.Contains(out, "list_dir") || !strings.Contains(out, "read_file") {
		t.Fatalf("outside non-Git search: %q denied=%v", out, denied)
	}
	e := &scriptedExecutor{git: func([]string) (string, error) { return "", errors.New("fatal: fixture permission denied") }}
	s.executor = e
	out, denied = invokeTool(t, s, "search", map[string]any{"path": outside, "pattern": "needle"})
	if denied || !strings.Contains(out, "fatal: fixture permission denied") || !strings.Contains(out, "list_dir") ||
		!strings.Contains(out, "read_file") || len(e.gitCalls) != 1 || e.gitDirs[0] != outside {
		t.Fatalf("outside Git error: %q calls=%v dirs=%v", out, e.gitCalls, e.gitDirs)
	}
}

func checkOutsideReadRecords(t *testing.T) {
	outside := filepath.Join(t.TempDir(), ".theora", "reference")
	putSkillText(t, outside, "outside")
	raw, err := json.Marshal(map[string]any{"paths": []string{"local", outside}})
	if err != nil {
		t.Fatal(err)
	}
	s, p := testSpec(t, response(call("read_file", string(raw))), response(roleEnd("implementer")))
	putSkillText(t, filepath.Join(s.Worktree, "local"), "inside")
	var recorded []string
	s.Sink = func(kind string, data json.RawMessage) error {
		if kind == Note {
			var note struct {
				ReadFiles []string `json:"read_files"`
			}
			if err := json.Unmarshal(data, &note); err != nil {
				return err
			}
			recorded = append(recorded, note.ReadFiles...)
		}
		return nil
	}
	if _, err := Run(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	out := skillOutput(t, p.requests[1].Items, "read_file")
	if !strings.Contains(out, "1: outside") || !strings.Contains(out, "1: inside") || !reflect.DeepEqual(recorded, []string{"local"}) {
		t.Fatalf("read output=%q read_files=%v", out, recorded)
	}
}

func checkMissingPaths(t *testing.T) {
	s := Spec{Role: "implementer", Worktree: t.TempDir(), TempDir: t.TempDir()}
	putSkillText(t, filepath.Join(s.Worktree, "docs", "b.md"), "b")
	putSkillText(t, filepath.Join(s.Worktree, "docs", "a", "c.md"), "c")
	putSkillText(t, filepath.Join(s.Worktree, "docs", "x, y.md"), "x")
	putSkillText(t, filepath.Join(s.TempDir, "p.md"), "p")
	for _, tc := range []struct {
		tool, path, want string
	}{
		{"read_file", "docs/c.md", `tool_error: not found: "docs/c.md"; "docs/" has ["a/","b.md","x, y.md"]`},
		{"read_file", "docs/q/y/z.md", `tool_error: not found: "docs/q/y/z.md"; "docs/" has ["a/","b.md","x, y.md"]`},
		{"read_file", "q/y.md", `tool_error: not found: "q/y.md"; "./" has ["docs/"]`},
		{"read_file", "{tmp}/q/r.md", `tool_error: not found: "{tmp}/q/r.md"; "{tmp}/" has ["p.md"]`},
		{"list_dir", "docs/nope", `tool_error: not found: "docs/nope"; "docs/" has ["a/","b.md","x, y.md"]`},
		{"delete_file", "docs/missing.md", `tool_error: not found: "docs/missing.md"; "docs/" has ["a/","b.md","x, y.md"]`},
	} {
		t.Run(tc.tool+"/"+tc.path, func(t *testing.T) {
			out, denied := invokeTool(t, s, tc.tool, map[string]any{"path": tc.path})
			if denied || !strings.HasPrefix(out, tc.want) {
				t.Fatalf("%s: %q", tc.tool, out)
			}
		})
	}
	t.Run("edit_file", func(t *testing.T) {
		out, denied := invokeTool(t, s, "edit_file", map[string]any{"path": "docs/03-rules.md", "old": "a", "new": "b"})
		if denied || out != `tool_error: not found: "docs/03-rules.md"; "docs/" has ["a/","b.md","x, y.md"]` {
			t.Fatalf("edit_file: %q", out)
		}
	})
	t.Run("long directory", func(t *testing.T) {
		for i := 0; i < 101; i++ {
			putSkillText(t, filepath.Join(s.Worktree, "many", fmt.Sprintf("%03d", i)), "")
		}
		out, _ := invokeTool(t, s, "read_file", map[string]any{"path": "many/none"})
		names := strings.TrimSuffix(strings.TrimPrefix(out, `tool_error: not found: "many/none"; "many/" has [`), "] and 1 more")
		if !strings.HasSuffix(out, "] and 1 more") || len(strings.Split(names, ",")) != 100 {
			t.Fatalf("long directory: %q", out)
		}
	})
	t.Run("sorted names", func(t *testing.T) {
		out, denied := invokeTool(t, s, "list_dir", map[string]any{"path": "docs"})
		if denied || out != "a/\nb.md\nx, y.md" {
			t.Fatalf("list_dir order: %q", out)
		}
	})
	t.Run("control names", func(t *testing.T) {
		for _, tc := range []struct{ name, want string }{{"c\nd", `"c\nd"`}, {"b.md", "b.md"}, {"tab\there", `"tab\there"`}} {
			if got := listName(tc.name); got != tc.want {
				t.Fatalf("name %q: %q", tc.name, got)
			}
		}
	})
}

func checkLanePathSyntax(t *testing.T) {
	for _, path := range []string{"../x", "{tmp}", "{tmp}/x", ".git/x", ".theora/x", "/absolute", "C:/absolute"} {
		if err := CheckLanePaths([]string{"valid/file", path}); err == nil {
			t.Errorf("accepted lane path %q", path)
		}
	}
	if err := CheckLanePaths([]string{"core/agent", "roles/tools.md"}); err != nil {
		t.Fatal(err)
	}
}

func checkLaneWriteLocks(t *testing.T) {
	for _, lane := range []bool{false, true} {
		t.Run(fmt.Sprint(lane), func(t *testing.T) {
			s := Spec{Role: "implementer", Worktree: t.TempDir(), TempDir: t.TempDir(), Lane: lane}
			putSkillText(t, filepath.Join(s.Worktree, "locked"), "before")
			s.Locked = func(rel string) bool {
				if rel != "locked" {
					t.Fatalf("lock checked unexpected path %q", rel)
				}
				return true
			}
			want := "tool_denied: locked is owned by an open lane"
			if lane {
				want = "tool_denied: locked is outside this lane's paths"
			}
			for _, tool := range []string{"write_file", "edit_file", "delete_file"} {
				out, denied := invokeTool(t, s, tool, ruleWriteArgs(tool, "./locked", "before", "after"))
				if !denied || out != want {
					t.Fatalf("%s: %q denied=%v", tool, out, denied)
				}
			}
			out, denied := invokeTool(t, s, "read_file", map[string]any{"path": "locked"})
			if denied || !strings.Contains(out, "1: before") {
				t.Fatalf("locked file read: %q denied=%v", out, denied)
			}
			out, denied = invokeTool(t, s, "write_file", map[string]any{"path": "{tmp}/scratch", "content": "temporary"})
			if denied || out != "ok" {
				t.Fatalf("temporary write: %q denied=%v", out, denied)
			}
			s.Locked = nil
			out, denied = invokeTool(t, s, "edit_file", map[string]any{"path": "locked", "old": "before", "new": "after"})
			data, err := os.ReadFile(filepath.Join(s.Worktree, "locked"))
			if denied || err != nil || string(data) != "after" {
				t.Fatalf("unlocked write: %q data=%q err=%v", out, data, err)
			}
		})
	}
}

func checkFileToolRejectsBinaryAndBadArguments(t *testing.T) {
	t.Parallel()
	spec := Spec{Role: "implementer", Worktree: t.TempDir()}
	if err := os.WriteFile(filepath.Join(spec.Worktree, "binary"), []byte{'a', 0, 'b'}, 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"read_file", "edit_file"} {
		args := map[string]any{"path": "binary"}
		if name == "edit_file" {
			args["old"] = "a"
			args["new"] = "c"
		}
		out, denied := invokeTool(t, spec, name, args)
		if denied || !strings.Contains(out, "tool_error: binary") {
			t.Fatalf("%s: %q %v", name, out, denied)
		}
	}
	if err := os.WriteFile(filepath.Join(spec.Worktree, "text"), []byte("readable"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range []map[string]any{
		{"path": "text", "limit": 2001}, {"path": "text", "offset": -1},
		{}, {"path": "text", "paths": []string{"text"}},
		{"path": "", "paths": []string{"text"}}, {"paths": []string{}},
		{"paths": strings.Split(strings.Repeat("text,", 20)+"text", ",")},
		{"paths": "text"}, {"paths": []int{1}}, {"paths": []any{nil}},
		{"paths": []string{"text"}, "limit": 2001},
	} {
		out, denied := invokeTool(t, spec, "read_file", args)
		if denied || !strings.HasPrefix(out, "tool_error: ") {
			t.Fatal(out)
		}
	}
	out, denied := invokeTool(t, spec, "delete_file", map[string]any{"path": "."})
	if denied || !strings.Contains(out, "tool_error: delete_file requires a regular file") {
		t.Fatal(out)
	}
}

func checkEditFileRequiresExactlyOneMatch(t *testing.T) {
	t.Parallel()
	spec := Spec{Role: "implementer", Worktree: t.TempDir()}
	for _, content := range []string{"none", "old old", "old"} {
		if err := os.WriteFile(filepath.Join(spec.Worktree, "file.txt"), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		out, denied := invokeTool(t, spec, "edit_file", map[string]any{"path": "file.txt", "old": "old", "new": "new"})
		if denied || strings.HasPrefix(out, "tool_error: ") != (content != "old") {
			t.Fatalf("content=%q denied=%v output=%s", content, denied, out)
		}
		actual, err := os.ReadFile(filepath.Join(spec.Worktree, "file.txt"))
		if err != nil {
			t.Fatal(err)
		}
		want := content
		if content == "old" {
			want = "new"
		}
		if string(actual) != want {
			t.Fatalf("got %q want %q", actual, want)
		}
	}
}

// A worktree change that the index still carries must not enter the search list.
func checkSearchWorktreeList(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"deleted", "keep.txt:1:needle keep\n"},
		{"renamed", "keep.txt:1:needle keep\nrenamed.txt:1:needle renamed\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := Spec{Role: "implementer", Worktree: t.TempDir()}
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			putSkillText(t, filepath.Join(s.Worktree, "keep.txt"), "needle keep\n")
			putSkillText(t, filepath.Join(s.Worktree, "worktree.txt"), "needle worktree\n")
			searchGit(t, s, "init", "-q")
			searchGit(t, s, "add", "-A")
			if tc.name == "deleted" {
				if err := os.Remove(filepath.Join(s.Worktree, "worktree.txt")); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(filepath.Join(s.Worktree, "renamed.txt"), []byte("needle renamed\n"), 0600); err != nil {
				t.Fatal(err)
			} else if err := os.Remove(filepath.Join(s.Worktree, "worktree.txt")); err != nil {
				t.Fatal(err)
			}
			// The index still holds the old path, so only the list decides what is searched.
			if got := searchGit(t, s, "ls-files", "--cached", "-z", "--", "."); !strings.Contains(got, "worktree.txt\x00") {
				t.Fatalf("fixture index lost the old path: %q", got)
			}
			out, denied := invokeTool(t, s, "search", map[string]any{"pattern": "needle"})
			if denied || out != tc.want {
				t.Fatalf("search=%q denied=%t want %q", out, denied, tc.want)
			}
		})
	}
}

func searchGit(t *testing.T, s Spec, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if err := (commandExecutor{}).ReadGit(t.Context(), s.Worktree, &out, args...); err != nil {
		t.Fatalf("git %q: %v", args, err)
	}
	return out.String()
}

// The relative path tells the next call which file to fix without naming the worktree.
func checkSearchReadFailure(t *testing.T) {
	s := Spec{Role: "implementer", Worktree: t.TempDir()}
	putSkillText(t, filepath.Join(s.Worktree, "sub"), "a file now blocks the listed directory")
	s.executor = &scriptedExecutor{git: func(argv []string) (string, error) {
		if slices.Contains(argv, "--ignored") {
			return "", nil
		}
		return "H sub/page.txt\x00", nil
	}}
	out, denied := invokeTool(t, s, "search", map[string]any{"pattern": "needle"})
	if denied || !strings.HasPrefix(out, `tool_error: search "sub/page.txt": `) || strings.Contains(out, s.Worktree) {
		t.Fatalf("search failure=%q denied=%t", out, denied)
	}
	// An OS error may name an absolute path; only its reason reaches the model.
	absolute := filepath.Join(s.Worktree, "sub", "page.txt")
	out, denied = toolFailure("search", fmt.Errorf("search %q: %w", "sub/page.txt", &os.PathError{Op: "open", Path: absolute, Err: errors.New("The system cannot find the file specified.")}))
	if denied || out != `tool_error: search "sub/page.txt": The system cannot find the file specified.` {
		t.Fatalf("os error failure=%q denied=%t", out, denied)
	}
}

func checkTextFiles(t *testing.T) {
	e := &scriptedExecutor{git: func(argv []string) (string, error) {
		if slices.Contains(argv, "--ignored") {
			return "ignore.txt\x00", nil
		}
		if slices.Contains(argv, "ls-files") {
			return "H sub/a.txt\x00H ignore.txt\x00", nil
		}
		if slices.Contains(argv, "diff") {
			return "-before\n+after\n", nil
		}
		return "", errors.New("bad git arguments")
	}}
	s := Spec{Role: "implementer", Worktree: t.TempDir(), BaseCommit: "base", CandidateCommit: "candidate", executor: e}
	for _, tc := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"write_file", map[string]any{"path": "sub/a.txt", "content": "before\nneedle\n"}, "ok"},
		{"write_file", map[string]any{"path": "ignore.txt", "content": "needle secret"}, "ok"},
		{"read_file", map[string]any{"path": "sub/a.txt", "offset": 2, "limit": 1}, "sub/a.txt: 2 lines, showing 2-2\n2: needle\n"},
		{"list_dir", map[string]any{"path": "sub"}, "a.txt"},
		{"search", map[string]any{"pattern": "needle", "glob": "*.txt"}, "sub/a.txt:2:needle\n"},
		{"diff", map[string]any{}, "-before\n+after\n"},
		{"delete_file", map[string]any{"path": "sub/a.txt"}, "ok"},
	} {
		current := s
		if tc.name == "diff" {
			current.Role = "reviewer"
		}
		out, denied := invokeTool(t, current, tc.name, tc.args)
		if denied || out != tc.want {
			t.Fatalf("%s: %q denied=%t", tc.name, out, denied)
		}
	}
	if _, err := os.Stat(filepath.Join(s.Worktree, "sub", "a.txt")); !os.IsNotExist(err) {
		t.Fatal("delete did not remove file", err)
	}
	if len(e.gitCalls) != 3 || !reflect.DeepEqual(e.gitCalls[2], []string{"--literal-pathspecs", "diff", "--no-ext-diff", "--no-textconv", "--end-of-options", "base..candidate", "--"}) {
		t.Fatal(e.gitCalls)
	}
}

func checkGitReads(t *testing.T) {
	e := &scriptedExecutor{git: func([]string) (string, error) { return "", errors.New("read failed") }}
	s := Spec{Role: "reviewer", Worktree: t.TempDir(), BaseCommit: "base", CandidateCommit: "candidate", DiffRanges: []DiffRange{{"old", "new"}}, executor: e}
	for _, tc := range []struct {
		from, to string
		executed bool
	}{
		{"base", "", true}, {"unlisted", "", false}, {"old", "new", true}, {"base", "new", false},
	} {
		before := len(e.gitCalls)
		out, denied := invokeTool(t, s, "diff", map[string]any{"from": tc.from, "to": tc.to})
		if denied || !strings.HasPrefix(out, "tool_error:") || (len(e.gitCalls) > before) != tc.executed {
			t.Fatalf("%+v: %q calls=%v", tc, out, e.gitCalls)
		}
	}
	out, denied := invokeTool(t, s, "search", map[string]any{"pattern": "needle"})
	if denied || !strings.Contains(out, "read failed") {
		t.Fatalf("search failure=%q denied=%t", out, denied)
	}
}

func checkFilePages(t *testing.T) {
	for _, tc := range []struct {
		name, text, separator string
		total, firstPage      int
	}{
		{"whole", strings.Repeat("short\n", 800), "\n", 800, 800},
		{"byte cap", strings.Repeat(strings.Repeat("x", 39)+"\n", 1792), "\n", 1792, 0},
		{"long UTF-8 line", strings.Repeat("界🙂", 11000), "", 2, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := Spec{Role: "implementer", Worktree: t.TempDir()}
			if err := os.WriteFile(filepath.Join(s.Worktree, "file.txt"), []byte(tc.text), 0600); err != nil {
				t.Fatal(err)
			}
			var all []string
			for len(all) < tc.total {
				out, denied := invokeTool(t, s, "read_file", map[string]any{"path": "file.txt", "offset": len(all) + 1})
				if denied {
					t.Fatal(out)
				}
				rows := filePage(t, "file.txt", out, tc.total, len(all)+1)
				if len(all) == 0 && (tc.firstPage > 0 && len(rows) != tc.firstPage || tc.firstPage == 0 && len(rows) >= tc.total) {
					t.Fatalf("first page has %d rows", len(rows))
				}
				all = append(all, rows...)
			}
			if strings.Join(all, tc.separator) != strings.TrimSuffix(tc.text, "\n") {
				t.Fatal("paged text differs from file")
			}
		})
	}
}

func filePage(t *testing.T, source, out string, total, first int) []string {
	if len(out) > toolOutputLimit || !utf8.ValidString(out) || strings.Contains(out, "[truncated") {
		t.Fatalf("invalid page: %d bytes", len(out))
	}
	header, body, ok := strings.Cut(out, "\n")
	if !ok || body == "" {
		t.Fatalf("missing page body: %q", out)
	}
	rows := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	last := first + len(rows) - 1
	if header != fmt.Sprintf("%s: %d lines, showing %d-%d", source, total, first, last) || last > total {
		t.Fatalf("incorrect header: %q, actual last row %d", header, last)
	}
	for i, row := range rows {
		number, text, ok := strings.Cut(row, ": ")
		n, err := strconv.Atoi(number)
		if !ok || err != nil || n != first+i {
			t.Fatalf("incorrect row %q", row)
		}
		rows[i] = text
	}
	return rows
}

func checkFileBatch(t *testing.T) {
	s := Spec{Role: "implementer", Worktree: t.TempDir()}
	for path, text := range map[string]string{"a": "first\nsecond\n", "b": "third\n", "binary": "a\x00b"} {
		if err := os.WriteFile(filepath.Join(s.Worktree, path), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, blocked := range []bool{false, true} {
		paths := []string{"a", "b", "missing"}
		if blocked {
			paths = append(paths, ".git/config", "binary", "a")
		}
		out, denied := invokeTool(t, s, "read_file", map[string]any{"paths": paths})
		parts := strings.Split(out, "\n\n")
		if denied != blocked || len(parts) != len(paths) {
			t.Fatalf("batch denied=%v: %q", denied, out)
		}
		if !reflect.DeepEqual(filePage(t, "a", parts[0], 2, 1), []string{"first", "second"}) ||
			!reflect.DeepEqual(filePage(t, "b", parts[1], 1, 1), []string{"third"}) ||
			!strings.HasPrefix(parts[2], `tool_error: not found: "missing"; "./" has [`) || strings.Contains(parts[2], "\n") {
			t.Fatal(out)
		}
		if blocked {
			if !strings.HasPrefix(parts[3], "tool_denied:") || !strings.HasPrefix(parts[4], "tool_error: binary") {
				t.Fatal(out)
			}
			filePage(t, "a", parts[5], 2, 1)
		}
	}
	t.Run("paths range", func(t *testing.T) {
		out, denied := invokeTool(t, s, "read_file", map[string]any{"paths": []string{"a", "b"}, "offset": 2, "limit": 1})
		if denied || out != "a: 2 lines, showing 2-2\n2: second\n\nb: 1 lines, showing 0-0" {
			t.Fatalf("paths range: %q denied=%v", out, denied)
		}
	})
	t.Run("size endpoints", func(t *testing.T) {
		for _, count := range []int{1, 20} {
			paths := make([]string, count)
			pages := make([]string, count)
			for i := range paths {
				paths[i] = "a"
				pages[i] = "a: 2 lines, showing 1-2\n1: first\n2: second"
			}
			out, denied := invokeTool(t, s, "read_file", map[string]any{"paths": paths})
			if denied || out != strings.Join(pages, "\n\n") {
				t.Fatalf("%d files: %q denied=%v", count, out, denied)
			}
		}
	})
}

func checkFileBatchBudget(t *testing.T) {
	s := Spec{Role: "implementer", Worktree: t.TempDir()}
	line := strings.Repeat("x", 39)
	for _, path := range []string{"a", "b", "c"} {
		if err := os.WriteFile(filepath.Join(s.Worktree, path), []byte(strings.Repeat(line+"\n", 1000)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	out, denied := invokeTool(t, s, "read_file", map[string]any{"paths": []string{"a", "b", "c"}})
	parts := strings.Split(out, "\n\n")
	if denied || len(out) > toolOutputLimit || strings.Contains(out, "[truncated") || len(parts) != 3 || parts[2] != "c: not read (64 KiB reached)" {
		t.Fatalf("invalid batch: bytes=%d denied=%v tail=%q", len(out), denied, out[max(0, len(out)-100):])
	}
	a := filePage(t, "a", parts[0], 1000, 1)
	b := filePage(t, "b", parts[1], 1000, 1)
	if len(a) != 1000 || len(b) == 0 || len(b) >= 1000 {
		t.Fatalf("batch row counts: %d %d", len(a), len(b))
	}
	next, denied := invokeTool(t, s, "read_file", map[string]any{"path": "b", "offset": len(b) + 1})
	if denied {
		t.Fatal(next)
	}
	b = append(b, filePage(t, "b", next, 1000, len(b)+1)...)
	if len(b) != 1000 || strings.Join(append(a, b...), "") != strings.Repeat(line, 2000) {
		t.Fatal("batch cut a line or lost file content")
	}
}

func checkEditContext(t *testing.T) {
	var lines []string
	for i := 1; i <= 20; i++ {
		lines = append(lines, fmt.Sprintf("line %d", i))
	}
	for _, tc := range []struct {
		name, old, replacement string
		first, last            int
		longLine               string
	}{
		{"middle multiline", "line 10", "changed\nextra", 5, 16, ""},
		{"deletion", "line 10\n", "", 5, 15, ""},
		{"first line", "line 1\n", "changed\n", 1, 6, ""},
		{"last line", "line 20", "changed", 15, 20, ""},
		{"after long line", "line 10", "changed", 5, 15, strings.Repeat("x", 400000)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := Spec{Role: "implementer", Worktree: t.TempDir()}
			fileLines := append([]string(nil), lines...)
			if tc.longLine != "" {
				fileLines[0] = tc.longLine
			}
			text := strings.Join(fileLines, "\n") + "\n"
			if err := os.WriteFile(filepath.Join(s.Worktree, "file.txt"), []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
			out, denied := invokeTool(t, s, "edit_file", map[string]any{"path": "file.txt", "old": tc.old, "new": tc.replacement})
			want := strings.Replace(text, tc.old, tc.replacement, 1)
			rows := strings.Split(strings.TrimSuffix(want, "\n"), "\n")
			total, first := len(rows), tc.first
			if tc.longLine != "" {
				total += 6
				first += 6
			}
			actual, err := os.ReadFile(filepath.Join(s.Worktree, "file.txt"))
			if denied || err != nil || string(actual) != want || !reflect.DeepEqual(filePage(t, "file.txt", out, total, first), rows[tc.first-1:tc.last]) {
				t.Fatalf("edit output=%q denied=%v err=%v", out, denied, err)
			}
		})
	}
}

func checkEditBatch(t *testing.T) {
	for _, temporary := range []bool{false, true} {
		s := Spec{Role: "implementer", Worktree: t.TempDir(), TempDir: t.TempDir()}
		base, prefix := s.Worktree, ""
		if temporary {
			base, prefix = s.TempDir, "{tmp}/"
		}
		for _, path := range []string{"a", "b"} {
			putSkillText(t, filepath.Join(base, path), "before\n")
		}
		out, denied := invokeTool(t, s, "edit_file", map[string]any{"edits": []toolEdit{
			{prefix + "a", "before", "middle"},
			{prefix + "a", "middle", "after\nextra"},
			{prefix + "b", "before", "last"},
		}})
		want := "a: 1 lines, showing 1-1\n1: middle\n\na: 2 lines, showing 1-2\n1: after\n2: extra\n\nb: 1 lines, showing 1-1\n1: last"
		if denied || out != want {
			t.Fatalf("temporary=%v denied=%v output=%q", temporary, denied, out)
		}
		for path, want := range map[string]string{"a": "after\nextra\n", "b": "last\n"} {
			data, err := os.ReadFile(filepath.Join(base, path))
			if err != nil || string(data) != want {
				t.Fatalf("%s: %q err=%v", path, data, err)
			}
		}
		out, denied = invokeTool(t, s, "edit_file", map[string]any{"edits": []toolEdit{{prefix + "b", "last", "single"}}})
		if denied || out != "b: 1 lines, showing 1-1\n1: single" {
			t.Fatalf("one item: %q denied=%v", out, denied)
		}
		topLevel := map[string]any{"path": prefix + "a", "edits": []any{
			map[string]any{"old": "after\nextra\n", "new": "top"},
			map[string]any{"path": prefix + "a", "old": "top", "new": "both"},
		}}
		out, denied = invokeTool(t, s, "edit_file", topLevel)
		want = "a: 1 lines, showing 1-1\n1: top\n\na: 1 lines, showing 1-1\n1: both"
		data, err := os.ReadFile(filepath.Join(base, "a"))
		if denied || out != want || err != nil || string(data) != "both" {
			t.Fatalf("top-level path: %q denied=%v data=%q err=%v", out, denied, data, err)
		}
	}
}

func checkEditBatchFailures(t *testing.T) {
	for _, tc := range []struct {
		path, old, prefix string
		denied            bool
	}{
		{"b", "absent", "tool_error:", false},
		{"b", "before", "tool_error:", false},
		{"missing", "before", "tool_error:", false},
		{"binary", "before", "tool_error: binary", false},
		{".git/config", "before", "tool_denied:", true},
	} {
		t.Run(tc.path+"/"+tc.old, func(t *testing.T) {
			s := Spec{Role: "implementer", Worktree: t.TempDir()}
			for path, text := range map[string]string{"a": "before", "b": "before before", "c": "before", "binary": "before\x00", ".git/config": "before"} {
				putSkillText(t, filepath.Join(s.Worktree, path), text)
			}
			out, denied := invokeTool(t, s, "edit_file", map[string]any{"edits": []toolEdit{
				{"a", "before", "after"}, {tc.path, tc.old, "changed"}, {"c", "before", "after"},
			}})
			parts := strings.Split(out, "\n\n")
			if denied != tc.denied || len(parts) != 3 || parts[0] != "a: 1 lines, showing 1-1\n1: after" ||
				!strings.HasPrefix(parts[1], tc.prefix) || strings.Contains(parts[1], "\n") || parts[2] != "c: not applied" {
				t.Fatalf("denied=%v output=%q", denied, out)
			}
			for path, want := range map[string]string{"a": "after", "b": "before before", "c": "before", "binary": "before\x00", ".git/config": "before"} {
				data, err := os.ReadFile(filepath.Join(s.Worktree, path))
				if err != nil || string(data) != want {
					t.Fatalf("%s changed incorrectly: %q err=%v", path, data, err)
				}
			}
		})
	}
}

func checkEditBatchBudget(t *testing.T) {
	s := Spec{Role: "implementer", Worktree: t.TempDir()}
	var lines []string
	for i := 0; i < 400; i++ {
		lines = append(lines, fmt.Sprintf("%03d", i)+strings.Repeat("x", 2997))
	}
	putSkillText(t, filepath.Join(s.Worktree, "a"), strings.Join(lines, "\n")+"\n")
	var edits []toolEdit
	for i := 0; i < 20; i++ {
		edits = append(edits, toolEdit{"a", lines[i*20+10], fmt.Sprintf("changed %d", i)})
	}
	out, denied := invokeTool(t, s, "edit_file", map[string]any{"edits": edits})
	parts := strings.Split(out, "\n\n")
	if denied || len(out) > toolOutputLimit || len(parts) != 20 || parts[19] != "a: applied, result omitted (64 KiB reached)" {
		t.Fatalf("batch bytes=%d denied=%v tail=%q", len(out), denied, out[max(0, len(out)-100):])
	}
	for i, edit := range edits {
		lines[i*20+10] = edit.New
		if strings.HasPrefix(parts[i], "a: 400 lines") {
			filePage(t, "a", parts[i], 400, i*20+6)
		} else if parts[i] != "a: applied, result omitted (64 KiB reached)" {
			t.Fatalf("item %d: %q", i, parts[i])
		}
	}
	data, err := os.ReadFile(filepath.Join(s.Worktree, "a"))
	if err != nil || string(data) != strings.Join(lines, "\n")+"\n" {
		t.Fatalf("not all edits applied: err=%v", err)
	}
}

func checkEditArguments(t *testing.T) {
	spec := Spec{Role: "implementer", Worktree: t.TempDir()}
	putSkillText(t, filepath.Join(spec.Worktree, "text"), "readable")
	putSkillText(t, filepath.Join(spec.Worktree, "other"), "readable")
	for _, args := range []map[string]any{
		{"edits": []toolEdit{}}, {"edits": make([]toolEdit, 21)},
		{"edits": []any{map[string]any{"path": "text", "old": "readable", "new": "changed"}, map[string]any{"path": "text", "new": "changed"}}},
		{"edits": []any{map[string]any{"path": "text", "old": "readable", "new": nil}}},
		{"edits": []any{nil}},
		{"edits": []any{map[string]any{"path": "text", "old": "readable", "new": "changed", "NEW": "extra"}}},
		{"edits": []any{map[string]any{"path": "text", "old": "readable", "NEW": "changed"}}},
		{"edits": []any{map[string]any{"path": "text", "old": 1, "new": "changed"}}},
		{"edits": []any{map[string]any{"old": "readable", "new": "changed"}}},
		map[string]any{"path": "text", "edits": []any{map[string]any{"old": "readable", "new": "changed"}, map[string]any{"path": "other", "old": "readable", "new": "changed"}}},
		{"path": "text", "edits": []any{map[string]any{"path": 1, "old": "readable", "new": "changed"}}},
		{"path": "text", "edits": []any{map[string]any{"path": nil, "old": "readable", "new": "changed"}}},
		{"path": "text", "old": "readable", "new": "changed", "edits": []any{map[string]any{"old": "readable", "new": "changed"}}},
		{"path": "text", "old": "readable"},
		{"path": "text", "new": "changed"},
	} {
		out, denied := invokeTool(t, spec, "edit_file", args)
		for _, path := range []string{"text", "other"} {
			data, err := os.ReadFile(filepath.Join(spec.Worktree, path))
			if denied || !strings.HasPrefix(out, "tool_error: ") || err != nil || string(data) != "readable" {
				t.Fatalf("bad edit arguments=%v: %q denied=%v data=%q err=%v", args, out, denied, data, err)
			}
		}
	}
}
