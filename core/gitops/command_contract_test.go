package gitops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func checkGitEnvironment(t *testing.T) {
	t.Setenv("GIT_DIR", "private-repository")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	env := gitEnvironment([]string{"GIT_INDEX_FILE=owned-index"}, false)
	for _, entry := range env {
		if strings.HasPrefix(entry, "GIT_DIR=") || strings.HasPrefix(entry, "GIT_CONFIG_COUNT=") {
			t.Fatal("inherited Git override", env)
		}
	}
	for _, want := range []string{"GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_INDEX_FILE=owned-index"} {
		if !slices.Contains(env, want) {
			t.Fatal("missing", want)
		}
	}
	// Git for Windows may keep network credentials in the system settings.
	network := gitEnvironment(nil, true)
	if !slices.Contains(network, "GIT_CONFIG_NOSYSTEM=0") || slices.Contains(network, "GIT_CONFIG_NOSYSTEM=1") {
		t.Fatal("network command hid the system settings", network)
	}
	local := gitEnvironment(nil, false)
	if !slices.Contains(local, "GIT_CONFIG_NOSYSTEM=1") || slices.Contains(local, "GIT_CONFIG_NOSYSTEM=0") {
		t.Fatal("local command read the system settings", local)
	}
	cause := errors.New("exit status 128")
	err := gitCommandError("git show", cause, "secret/path: Permission denied token=private")
	if !errors.Is(err, cause) || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "private") {
		t.Fatal(err)
	}
	checkGitCauses(t)
}

func checkGitCauses(t *testing.T) {
	cause := errors.New("exit status 128")
	for _, tc := range []struct{ diagnostic, reason string }{
		{"fatal: Authentication failed for 'https://host/r.git/'", "auth_failed"},
		{"fatal: could not read Username for 'https://host': terminal prompts disabled", "auth_failed"},
		{"git@host: Permission denied (publickey).", "auth_failed"},
		{"remote: Repository not found.\nfatal: repository 'https://host/r.git/' not found", "repository_not_found"},
		{"fatal: repository 'https://host/r.git/' not found", "repository_not_found"},
		{"fatal: repository '/srv/absent.git' does not exist", "repository_not_found"},
		{"fatal: '/srv/absent.git' does not appear to be a git repository", "repository_not_found"},
		{"fatal: unable to access 'https://host/r.git/': Failed to connect to host port 443: Connection refused", "network_unreachable"},
		{"fatal: unable to access 'https://host/r.git/': Could not resolve host: host", "network_unreachable"},
	} {
		err := gitCommandError("git clone", cause, tc.diagnostic)
		if !strings.Contains(err.Error(), "cause: "+tc.reason) || strings.Contains(err.Error(), tc.diagnostic) {
			t.Fatalf("%q classified as %v, want %s", tc.diagnostic, err, tc.reason)
		}
	}
}

func checkGitArguments(t *testing.T) {
	checkGitEnvironment(t)
	for _, tc := range []struct {
		args  []string
		class gitClass
	}{
		{[]string{"show", "HEAD"}, gitRead}, {[]string{"diff", "aaa", "bbb"}, gitRead}, {[]string{"diff", "--cached"}, gitRead},
		{[]string{"diff", "--", "a", "b"}, gitWrite}, {[]string{"show", "--textconv", "HEAD"}, gitWrite},
		{[]string{"config", "--get", "key"}, gitRead}, {[]string{"config", "key", "value"}, gitWrite},
		{[]string{"worktree", "list", "--porcelain", "-z"}, gitWrite}, {[]string{"alias"}, gitWrite},
		{[]string{"push", "--", "remote", "main"}, gitNetwork}, {[]string{"fetch", "--", "remote", "main"}, gitNetwork},
		{[]string{"clone", "--", "address", "target"}, gitNetwork},
	} {
		if got := classifyGit(tc.args); got != tc.class {
			t.Fatalf("class %q=%v want=%v", tc.args, got, tc.class)
		}
		argv := gitArguments("project", "empty-hooks", tc.args, tc.class)
		for _, setting := range []string{"core.hooksPath=empty-hooks", "commit.gpgsign=false", "core.fsmonitor=false", "gc.auto=0", "maintenance.auto=false"} {
			if !slices.Contains(argv, setting) {
				t.Fatalf("missing %s: %q", setting, argv)
			}
		}
		if tc.class == gitRead && (tc.args[0] == "show" || tc.args[0] == "diff") {
			if !slices.Contains(argv, "--no-textconv") || !slices.Contains(argv, "--no-ext-diff") {
				t.Fatal(argv)
			}
		}
		if tc.class == gitNetwork && !slices.Contains(argv, "fetch.writeCommitGraph=false") {
			t.Fatal(argv)
		}
	}
}

func TestGitConcurrency(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if deadline, ok := t.Deadline(); ok {
		var stop context.CancelFunc
		ctx, stop = context.WithDeadline(ctx, deadline.Add(-time.Until(deadline)/10))
		defer stop()
	}
	var lock repoLock
	first, err := lock.Lock(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := lock.Lock(ctx, false)
	if err != nil {
		first()
		t.Fatal("readers serialized", err)
	}
	checkAdmission(t, ctx, &lock, true)
	first()
	second()
	writer, err := lock.Lock(ctx, true)
	if err != nil {
		t.Fatal("canceled writer retained lock", err)
	}
	for _, write := range []bool{false, true} {
		checkAdmission(t, ctx, &lock, write)
	}
	writer()
	r := &Repo{path: t.TempDir(), executable: filepath.Join(t.TempDir(), "absent"), refs: &refNames{valid: map[string]bool{"other": true}}}
	// A failed WithBranch copy must not strand the original Repo's shared lock.
	if _, err := r.WithBranch(ctx, "other"); err == nil {
		t.Fatal("missing executable succeeded")
	}
	for _, write := range []bool{false, true} {
		unlock, err := r.refs.lock.Lock(ctx, write)
		if err != nil {
			t.Fatal(err)
		}
		unlock()
	}
}

func checkAdmission(t *testing.T, ctx context.Context, lock *repoLock, write bool) {
	blocked, stop := context.WithCancel(ctx)
	defer stop()
	waiting := &admissionContext{Context: blocked, entered: make(chan struct{})}
	done := make(chan error, 1)
	go func() {
		unlock, err := lock.Lock(waiting, write)
		if unlock != nil {
			unlock()
		}
		done <- err
	}()
	// Observing Done avoids a wall-clock window to establish blocked admission.
	select {
	case <-waiting.entered:
	case err := <-done:
		t.Fatalf("command bypassed held lock: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	stop()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

type admissionContext struct {
	context.Context
	entered chan struct{}
}

func (c *admissionContext) Done() <-chan struct{} {
	select {
	case <-c.entered:
	default:
		close(c.entered)
	}
	return c.Context.Done()
}

func TestHostingCommands(t *testing.T) {
	t.Run("gh lookup", checkHostingPath)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	h := GitHub{ProjectPath: t.TempDir(), Executable: filepath.Join(t.TempDir(), "gh.exe")}
	for _, tc := range []struct {
		call func() ([]CommandResult, error)
		want []string
	}{
		{func() ([]CommandResult, error) { return h.EditIssue(ctx, 12, "body.md") }, []string{"issue", "edit", "12", "--body-file", "body.md"}},
		{func() ([]CommandResult, error) { return h.CommentIssue(ctx, 12, "body.md") }, []string{"issue", "comment", "12", "--body-file", "body.md"}},
		{func() ([]CommandResult, error) { return h.CloseIssue(ctx, 12, "done") }, []string{"issue", "close", "12", "--comment", "done"}},
	} {
		records, err := tc.call()
		if !errors.Is(err, context.Canceled) || len(records) != 1 || records[0].ExitCode != -1 || !reflect.DeepEqual(records[0].Argv, append([]string{h.Executable}, tc.want...)) {
			t.Fatalf("records=%+v err=%v", records, err)
		}
	}
	n, link, records, err := h.CreateIssue(ctx, "title", "body.md")
	if !errors.Is(err, context.Canceled) || n != 0 || link != "" || len(records) != 1 || !reflect.DeepEqual(records[0].Argv, []string{h.Executable, "issue", "create", "--title", "title", "--body-file", "body.md"}) {
		t.Fatalf("create=%d %q %+v %v", n, link, records, err)
	}
	for _, n := range []int{0, -1} {
		if _, err := h.EditIssue(context.Background(), n, "body"); err == nil {
			t.Fatal("invalid issue accepted")
		}
	}
	t.Run("created issue URL", func(t *testing.T) {
		for _, tc := range []struct {
			url    string
			number int
		}{
			{"https://github.com/o/r/issues/12\n", 12}, {"not a URL", 0}, {"https://github.com/o/r/pull/12", 0}, {"https://github.com/o/r/issues/0", 0},
		} {
			n, link, err := createdNumber(tc.url)
			if (err != nil) != (tc.number == 0) || n != tc.number || (err == nil && link != strings.TrimSpace(tc.url)) {
				t.Fatalf("url=%q n=%d link=%q err=%v", tc.url, n, link, err)
			}
		}
	})
}

func checkHostingPath(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"gh", "gh.exe"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("PATHEXT", ".EXE")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, records, err := (GitHub{}).CreateIssue(ctx, "title", "body.md")
	if !errors.Is(err, context.Canceled) || len(records) != 1 || len(records[0].Argv) == 0 || filepath.Dir(records[0].Argv[0]) != dir {
		t.Fatalf("default gh did not use resolved path: %+v, %v", records, err)
	}
}
