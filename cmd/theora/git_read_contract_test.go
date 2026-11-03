package main

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type readStub struct {
	head              string
	changed, exists   bool
	files, localFiles map[string][]byte
	err               error
	githubErr         error
}

func (f readStub) Head(context.Context) (string, error) { return "local-head", f.err }

func (f readStub) IntegrationHead(context.Context) (string, error) { return f.head, f.err }

func (f readStub) CommitExists(context.Context, string) (bool, error) { return f.exists, f.err }

func (f readStub) BuildChanged(context.Context, string, string) (bool, error) {
	return f.changed, f.err
}

func (f readStub) FileAt(_ context.Context, head, path string) ([]byte, error) {
	if f.err != nil {
		return nil, f.err
	}
	files := f.files
	if head == "local-head" {
		files = f.localFiles
	} else if head != f.head {
		return nil, errors.New("wrong head")
	}
	if b, ok := files[path]; ok {
		return b, nil
	}
	return nil, gitops.ErrFileNotFound
}

func (f readStub) Upstream(context.Context, string) (string, bool, error) {
	return "origin/main", f.exists, f.err
}

func (f readStub) GitHubRepo(context.Context, string) (string, error) {
	return "github.example/owner/project", f.githubErr
}

func statusGitCases(t *testing.T) {
	testHome(t)
	for _, tc := range []struct {
		name, revision, want string
		exists, changed      bool
		err                  error
	}{
		{name: "equal", revision: "head", want: " = main"},
		{name: "behind", revision: "old", exists: true, changed: true, want: " · main보다 2 commit 뒤, 빌드 대상 변경 있음"},
		{name: "missing", revision: "old", want: "error"},
		{name: "read-error", revision: "head", err: errors.New("injected read failure"), want: "error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := readStub{head: "head", exists: tc.exists, changed: tc.changed, err: tc.err}
			metadata := func(_ context.Context, _ string, args ...string) ([]byte, error) {
				switch args[0] {
				case "merge-base":
					if args[len(args)-1] != "head" {
						t.Fatal("ancestor comparison did not use integration head", args)
					}
					return nil, nil
				case "rev-list":
					if args[len(args)-1] != "old..head" {
						t.Fatal("commit count did not use integration head", args)
					}
					return []byte("2\n"), nil

				}
				t.Fatalf("unexpected metadata read %q", args)
				return nil, nil
			}
			got, err := engineFactsFromGit(contractContext(t), repo, "project", tc.revision, true, metadata)
			if tc.want == "error" {
				if err == nil {
					t.Fatal("read error hidden", got)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatal(got, err, tc.want)
			}
		})
	}
}

func gateGitCases(t *testing.T) {
	testHome(t)
	for _, tc := range []struct {
		name              string
		files, localFiles map[string][]byte
		err               error
		bad, absent       bool
	}{
		{name: "valid", files: map[string][]byte{"theora.gate.json": []byte(`{"commands":[["go","test","./..."]]}`)}},
		{name: "absent", files: map[string][]byte{"go.mod": []byte("module fixture")}, localFiles: map[string][]byte{"theora.gate.json": []byte(`{"commands":[]}`)}, absent: true},
		{name: "invalid", files: map[string][]byte{"theora.gate.json": []byte(`{"commands":[]}`)}, bad: true},
		{name: "read-error", err: errors.New("injected file read error"), bad: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs strings.Builder
			logger := slog.New(slog.NewTextHandler(&logs, nil))
			err := requireRunGate(contractContext(t), readStub{head: "head", files: tc.files, localFiles: tc.localFiles, err: tc.err}, logger)
			if (err != nil) != tc.bad {
				t.Fatal(err)
			}
			if strings.Contains(logs.String(), `level=INFO msg="gate: none"`) != tc.absent {
				t.Fatal("absent gate log", logs.String())
			}
		})
	}
}

type hostingGitCase struct {
	name, reason            string
	upstream, auth, missing bool
	githubErr               bool
	bad, wantHost           bool
}

func hostingGitCases(t *testing.T) {
	testHome(t)
	project := t.TempDir()
	cfg := config.Default(project, config.DefaultRoles(project))
	writeTestProjectConfig(t, projectConfigPath(cfg.Project.Path), cfg.Project)
	for _, tc := range []hostingGitCase{
		{name: "local", reason: "no_upstream"},
		{name: "hosting", upstream: true, auth: true, wantHost: true},
		{name: "auth-off", upstream: true, reason: "gh_login"},
		{name: "gh-absent", upstream: true, missing: true, reason: "gh_missing"},
		// A remote the executor made itself is not GitHub, so gh is never asked about it.
		{name: "local origin", upstream: true, githubErr: true, reason: "not_github"},
		{name: "read-error", upstream: true, auth: true, bad: true},
	} {
		t.Run(tc.name, func(t *testing.T) { checkHostingGit(t, cfg, tc) })
	}
	t.Run("upstream decision", originEntryDecisions)
	t.Run("upstream entry", checkUpstreamEntry)
}

func checkHostingGit(t *testing.T, cfg config.Config, tc hostingGitCase) {
	repo := readStub{head: strings.Repeat("a", 40), exists: tc.upstream}
	if tc.githubErr {
		repo.githubErr = errors.New("local origin")
	}
	if tc.bad {
		repo.err = errors.New("injected upstream read error")
	}
	checks := 0
	check := func(context.Context, string) error {
		checks++
		if tc.missing {
			_, err := gitops.Executable("theora-absent-gh-fixture")
			if err == nil {
				t.Fatal("missing command fixture unexpectedly exists")
			}
			return err
		}
		if !tc.auth {
			return errors.New("auth unavailable")
		}
		return nil
	}
	var logs strings.Builder
	host, reason, err := runHosting(contractContext(t), repo, cfg, slog.New(slog.NewTextHandler(&logs, nil)), check)
	tc.checkRun(t, cfg.Project.Path, host, reason, err, logs.String())
	if !tc.upstream && checks != 0 {
		t.Fatal("local mode called hosting")
	}
	if tc.githubErr && checks != 0 {
		t.Fatal("a non-GitHub upstream still asked gh", checks)
	}
}

func (tc hostingGitCase) checkRun(t *testing.T, project string, host engine.Hosting, reason string, err error, logs string) {
	if reason != tc.reason || !strings.Contains(logs, "hosting_reason: "+tc.reason) {
		t.Fatal("hosting reason", reason, logs)
	}
	if (err != nil) != tc.bad || (host != nil) != tc.wantHost {
		t.Fatal(host, err)
	}
	if host != nil && host.(gitops.GitHub) != (gitops.GitHub{ProjectPath: project}) {
		t.Fatal("issue adapter repository changed", host)
	}
}

// The Git work behind these calls — origin creation, push refusal, object format, unborn — is
// checked in core/gitops. What the command decides is which call each upstream state makes.
type upstreamStub struct {
	remote    string
	hasRemote bool
	complete  bool
	attached  int
	attachErr error
}

func (s *upstreamStub) Remote(context.Context, string) (string, bool, error) {
	return s.remote, s.hasRemote, nil
}

func (s *upstreamStub) Upstream(context.Context, string) (string, bool, error) {
	return s.remote, s.complete, nil
}

func (s *upstreamStub) AttachLocalOrigin(context.Context, string, string) (bool, error) {
	s.attached++
	return s.complete, s.attachErr
}

func originEntryDecisions(t *testing.T) {
	for _, tc := range []struct {
		name, remote   string
		remoteSet      bool
		complete, want bool
		attachErr      error
	}{
		{name: "no remote creates a local origin", want: true, complete: true},
		{name: "no remote without a first head"},
		{name: "refused local origin", attachErr: errors.New("theora-local points to another address")},
		{name: "complete user remote", remote: "origin", remoteSet: true, complete: true, want: true},
		{name: "incomplete user remote", remote: "origin", remoteSet: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stub := &upstreamStub{remote: tc.remote, hasRemote: tc.remoteSet, complete: tc.complete, attachErr: tc.attachErr}
			got, err := ensureUpstream(contractContext(t), stub, t.TempDir(), "main")
			// Only a repository without a remote asks for an origin, and it does so once.
			asked := map[bool]int{true: 1, false: 0}[!tc.remoteSet]
			if got != tc.want || (err != nil) != (tc.attachErr != nil) || stub.attached != asked {
				t.Fatal("upstream decision", got, err, stub.attached)
			}
		})
	}
}

// The one real repository here is the project the run opens; the Git work it holds is the run's own
// refusal, not origin creation, which core/gitops owns. Its pattern is built once and copied, so the
// cases that need a real repository do not each run git init, a commit and the remote settings.
var upstreamBaseline struct {
	once sync.Once
	dir  string
	err  error
}

func upstreamBaselineDir() (string, error) {
	upstreamBaseline.once.Do(func() { upstreamBaseline.dir, upstreamBaseline.err = makeUpstreamBaseline() })
	return upstreamBaseline.dir, upstreamBaseline.err
}

func makeUpstreamBaseline() (string, error) {
	// TestMain's home is removed with the rest of the run's fixtures.
	dir := filepath.Join(filepath.Dir(consoleReadRoot), "upstream-baseline")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	repo, err := gitops.CloneBoundary(filepath.Join(dir, "unused"))
	if err != nil {
		return "", err
	}
	ctx := context.Background()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"-c", "user.name=Fixture", "-c", "user.email=fixture@local", "commit", "--allow-empty", "-m", "initial"},
		{"remote", "add", "origin", "https://github.example/owner/project.git"},
		{"config", "branch.main.remote", "origin"},
		{"config", "branch.main.merge", "refs/heads/main"},
	} {
		if _, err := repo.LocalIndex(ctx, "", args...); err != nil {
			return "", err
		}
	}
	head, err := repo.LocalIndex(ctx, "", "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	if _, err := repo.LocalIndex(ctx, "", "update-ref", "refs/remotes/origin/main", head); err != nil {
		return "", err
	}
	return dir, nil
}

func runUpstreamRepo(t *testing.T, mode string) (*gitops.Repo, string) {
	baseline, err := upstreamBaselineDir()
	designOK(t, err)
	dir := filepath.Join(t.TempDir(), "project")
	if err := os.CopyFS(dir, os.DirFS(baseline)); err != nil {
		t.Fatal(err)
	}
	repo, err := gitops.Open(contractContext(t), dir, "main")
	designOK(t, err)
	// The pattern carries a complete user upstream; only an incomplete case drops its merge setting.
	if mode == "incomplete" {
		originGit(t, repo, "config", "--unset", "branch.main.merge")
	}
	return repo, dir
}

// The entry decides what an upstream state means for the run: refuse an incomplete one before asking
// gh, and hand a complete one to the issue host. The Git work under both is core/gitops' own.
func checkUpstreamEntry(t *testing.T) {
	for _, mode := range []string{"incomplete", "complete"} {
		t.Run(mode, func(t *testing.T) {
			testHome(t)
			repo, dir := runUpstreamRepo(t, mode)
			before := originGit(t, repo, "config", "--local", "--list")
			checks := 0
			deps, reason, err := assembleProjectDeps(contractContext(t), config.Default(dir, config.DefaultRoles(dir)), discardLogger(), nil, func() *fileProvider {
				return newFileProvider(dir, discardLogger())
			}, nil, func(context.Context, string) error { checks++; return nil })
			if mode == "complete" {
				if err != nil || reason != "" || checks != 1 || deps.Hosting != (gitops.GitHub{ProjectPath: dir}) {
					t.Fatal("complete upstream", err, reason, checks, deps.Hosting)
				}
			} else if !errors.Is(err, errRunUpstreamIncomplete) || reason != "" || checks != 0 {
				t.Fatal("incomplete upstream", err, reason, checks)
			} else if _, statErr := os.Stat(filepath.Join(dir, ".theora", "origin.git")); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatal("an incomplete user upstream created a local origin", statErr)
			}
			if got := originGit(t, repo, "config", "--local", "--list"); got != before {
				t.Fatal("the entry rewrote the user's upstream", mode, got)
			}
		})
	}
}

func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(&strings.Builder{}, nil)) }

type hostingHostGit struct{ hostGit }

func (g hostingHostGit) Upstream(context.Context, string) (string, bool, error) {
	return "origin/main", true, nil
}

func hostHostingSetup(t *testing.T) {
	for _, reason := range []string{"gh_login", "gh_missing", "not_github"} {
		t.Run(reason, func(t *testing.T) { checkHostHostingSetup(t, reason) })
	}
}

func checkHostHostingSetup(t *testing.T, reason string) {
	h, _ := newHostFixture(t)
	ctx := contractContext(t)
	// The hosting decision is injected below, but the recheck after a reason opens the project repository.
	_, project := runUpstreamRepo(t, "complete")
	designOK(t, projectDatabase(project))
	entry := projectEntry{Name: "needs-gh", Path: project}
	key := strings.ToLower(entry.Path)
	cfg := config.Default(entry.Path, config.DefaultRoles(entry.Path))
	writeTestProjectConfig(t, projectConfigPath(entry.Path), cfg.Project)
	authed, checks := false, 0
	h.checkGh = func(context.Context, string) error {
		checks++
		if authed {
			return nil
		}
		if reason == "gh_missing" {
			_, err := gitops.Executable("theora-absent-gh-fixture")
			return err
		}
		return errors.New("not logged in")
	}
	build := h.build
	h.build = func(ctx context.Context, cfg config.Config, logger *slog.Logger) (engine.Deps, func() error, error) {
		repo := readStub{exists: true}
		if reason == "not_github" {
			repo.githubErr = errors.New("local upstream")
		}
		host, why, err := runHosting(ctx, repo, cfg, logger, h.checkGh)
		if err != nil {
			return engine.Deps{}, nil, err
		}
		h.setHostingReason(key, why)
		deps, close, err := build(ctx, cfg, logger)
		deps.Git = hostingHostGit{hostGit{chatWriteGit: chatWriteGit{dir: cfg.Project.Path}}}
		deps.Hosting = host
		return deps, close, err
	}
	hostRegistry(t, entry)
	designOK(t, h.refresh(ctx))
	rows := readHostState(t, h)
	if rows[0].HostingReason != reason || rows[0].Status != "running" {
		t.Fatal("setup reason not published", rows)
	}
	old := h.projects[key]
	if old == nil {
		t.Fatal("hosting-off project did not join")
	}
	authed = true
	beforeChecks := checks
	designOK(t, h.refresh(ctx))
	if reason == "not_github" {
		if checks != beforeChecks || old != h.projects[key] || old.left != nil {
			t.Fatal("not_github was reconsidered", checks, beforeChecks)
		}
		return
	}
	checkHostingReentry(t, h, key, old)
	before := checks
	designOK(t, h.refresh(ctx))
	if checks != before {
		t.Fatal("enabled hosting checked again", checks, before)
	}
}

func checkHostingReentry(t *testing.T, h *engineHost, key string, old *hostProject) {
	ctx := contractContext(t)
	if old.left == nil {
		t.Fatal("hosting enabled without leaving old engine")
	}
	select {
	case err := <-old.left:
		old.left <- err
		designOK(t, err)
	case <-ctx.Done():
		t.Fatal("hosting reentry did not join")
	}
	h.collect()
	designOK(t, h.update(ctx, false))
	p := h.projects[key]
	if p == nil || p == old || p.deps.Hosting == nil {
		t.Fatal("project did not join with new hosting", p)
	}
	if rows := readHostState(t, h); rows[0].HostingReason != "" || rows[0].Status != "running" {
		t.Fatal("setup reason did not clear", rows)
	}
}
