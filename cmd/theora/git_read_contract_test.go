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
		name, revision, parent, want string
		exists, changed              bool
		err                          error
	}{
		{name: "equal", revision: "head", want: " = main"},
		{name: "behind", revision: "old", exists: true, changed: true, want: " · main보다 2 commit 뒤, 빌드 대상 변경 있음"},
		{name: "parent", revision: "head", parent: "old", exists: true, want: " = main · 부모 old 코드 바뀜 → run 재시작 필요"},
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
				case "diff":
					if args[5] != "head" {
						t.Fatal("parent comparison did not use integration head", args)
					}
					return []byte("cmd/theora/parent.go\n"), nil
				}
				t.Fatalf("unexpected metadata read %q", args)
				return nil, nil
			}
			got, err := engineFactsFromGit(contractContext(t), repo, "project", tc.revision, tc.parent, true, metadata)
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
	bad, wantHost           bool
}

func hostingGitCases(t *testing.T) {
	testHome(t)
	project := t.TempDir()
	cfg := config.Default(project, config.DefaultRoles(project))
	designOK(t, config.SaveProject(projectConfigPath(cfg.Project.Path), cfg.Project))
	for _, tc := range []hostingGitCase{
		{name: "local", reason: "no_upstream"},
		{name: "hosting", upstream: true, auth: true, wantHost: true},
		{name: "auth-off", upstream: true, reason: "gh_login"},
		{name: "gh-absent", upstream: true, missing: true, reason: "gh_missing"},
		{name: "read-error", upstream: true, auth: true, bad: true},
	} {
		t.Run(tc.name, func(t *testing.T) { checkHostingGit(t, cfg, tc) })
	}
	t.Run("local origin entry", hostingOriginEntry)
	t.Run("sha256 origin entry", hostingSHAOriginEntry)
}

func checkHostingGit(t *testing.T, cfg config.Config, tc hostingGitCase) {
	repo := readStub{head: strings.Repeat("a", 40), exists: tc.upstream}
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
	issues := &goalIssues{project: cfg.Project.Path, host: gitops.GitHub{}, checkGh: check,
		open: func(context.Context, string, string) (hostingRepository, error) { return repo, nil }}
	issueHost, issueErr := issues.hosting(contractContext(t))
	if (issueErr != nil) != tc.bad || (issueHost != nil) != (tc.reason == "" && !tc.bad) {
		t.Fatal("issue hosting decision differs", issueHost, issueErr)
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

func hostingOriginEntry(t *testing.T) {
	for _, mode := range []string{"engine-ahead", "remote-mismatch", "github", "push-mismatch", "partial", "non-ff", "incomplete"} {
		t.Run(mode, func(t *testing.T) { checkHostingOrigin(t, mode) })
	}
}

func hostingOriginFixture(t *testing.T, mode string) (*gitops.Repo, string, string) {
	repo, dir := newOriginProject(t, false)
	first := originGit(t, repo, "rev-parse", "HEAD")
	switch mode {
	case "engine-ahead":
		tree := originGit(t, repo, "rev-parse", "HEAD^{tree}")
		first = originGit(t, repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@local", "commit-tree", tree, "-p", first, "-m", "engine")
		originGit(t, repo, "update-ref", "refs/theora/main", first)
	case "remote-mismatch":
		originGit(t, repo, "remote", "add", "theora-local", t.TempDir())
	case "github", "push-mismatch", "incomplete":
		originGit(t, repo, "remote", "add", "origin", "https://github.example/owner/project.git")
		originGit(t, repo, "config", "branch.main.remote", "origin")
		originGit(t, repo, "update-ref", "refs/remotes/origin/main", first)
		if mode != "incomplete" {
			originGit(t, repo, "config", "branch.main.merge", "refs/heads/main")
		}
		if mode == "push-mismatch" {
			originGit(t, repo, "remote", "set-url", "--push", "origin", "https://github.example/other/project.git")
		}
	case "partial", "non-ff":
		complete, err := ensureUpstream(contractContext(t), repo, dir, "main")
		if err != nil || !complete {
			t.Fatal(complete, err)
		}
		originGit(t, repo, "config", "--unset", "branch.main.remote")
		if mode == "non-ff" {
			originGit(t, repo, "config", "--unset", "branch.main.merge")
			tree := originGit(t, repo, "rev-parse", "HEAD^{tree}")
			other := originGit(t, repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@local", "commit-tree", tree, "-m", "unrelated")
			originGit(t, repo, "update-ref", "refs/theora/main", other)
		}
	}
	return repo, dir, first
}

func checkHostingOrigin(t *testing.T, mode string) {
	repo, dir, first := hostingOriginFixture(t, mode)
	before := originGit(t, repo, "config", "--local", "--list")
	cfg := config.Default(dir, config.DefaultRoles(dir))
	var logs strings.Builder
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	checks := 0
	deps, reason, err := assembleProjectDeps(contractContext(t), cfg, logger, nil, func() *fileProvider {
		return newFileProvider(dir, logger)
	}, nil, func(context.Context, string) error { checks++; return nil })
	bad := mode == "remote-mismatch" || mode == "non-ff" || mode == "incomplete"
	if (err != nil) != bad {
		t.Fatal(mode, reason, err, logs.String())
	}
	if bad {
		checkOriginEntryRefused(t, repo, dir, mode, before, checks, err)
		return
	}
	checkOriginHosting(t, deps, mode, reason, checks)
	if mode != "push-mismatch" && mode != "github" {
		if originGit(t, repo, "rev-parse", "main@{upstream}") != first || originGit(t, repo, "rev-parse", "--abbrev-ref", "main@{upstream}") != "theora-local/main" {
			t.Fatal("local origin did not retain first head")
		}
	}
}

func checkOriginEntryRefused(t *testing.T, repo *gitops.Repo, dir, mode, before string, checks int, err error) {
	if originGit(t, repo, "config", "--local", "--list") != before || checks != 0 {
		t.Fatal("refused entry rewrote settings or checked gh", checks)
	}
	if mode == "incomplete" {
		if !errors.Is(err, errRunUpstreamIncomplete) {
			t.Fatal("incomplete upstream lost fixed error", err)
		}
		if _, err := os.Stat(filepath.Join(dir, ".theora", "origin.git")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("user upstream created a local origin", err)
		}
	}
}

func checkOriginHosting(t *testing.T, deps engine.Deps, mode, reason string, checks int) {
	if mode == "github" {
		if reason != "" || checks != 1 || deps.Hosting != (gitops.GitHub{ProjectPath: deps.ProjectPath}) {
			t.Fatal("issue host changed its repository", deps.Hosting, reason, checks)
		}
		return
	}
	if reason != "not_github" || checks != 0 || deps.Hosting != nil {
		t.Fatal("non-GitHub called gh", reason, checks, deps.Hosting)
	}
}

func hostingSHAOriginEntry(t *testing.T) {
	ctx := contractContext(t)
	dir := t.TempDir()
	repo, err := gitops.CloneBoundary(filepath.Join(dir, "unused"))
	designOK(t, err)
	originGit(t, repo, "init", "-b", "main", "--object-format=sha256")
	repo, _, failures := gitops.InspectProject(ctx, dir)
	if len(failures) != 0 {
		t.Fatal(failures)
	}
	originGit(t, repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@local", "commit", "--allow-empty", "-m", "initial")
	local := originGit(t, repo, "rev-parse", "HEAD")
	tree := originGit(t, repo, "rev-parse", "HEAD^{tree}")
	first := originGit(t, repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@local", "commit-tree", tree, "-p", local, "-m", "engine")
	originGit(t, repo, "update-ref", "refs/theora/main", first)
	cfg := config.Default(dir, config.DefaultRoles(dir))
	logger := slog.New(slog.NewTextHandler(&strings.Builder{}, nil))
	deps, reason, err := assembleProjectDeps(ctx, cfg, logger, nil, func() *fileProvider {
		return newFileProvider(dir, logger)
	}, nil, func(context.Context, string) error { t.Error("gh checked for local origin"); return nil })
	if err != nil || reason != "not_github" {
		t.Fatal(reason, err)
	}
	if len(first) != 64 || originGit(t, repo, "rev-parse", "main@{upstream}") != first {
		t.Fatal("engine head not transferred", first)
	}
	next := originGit(t, repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@local", "commit-tree", tree, "-p", first, "-m", "next")
	designOK(t, deps.Git.PushCommit(ctx, "theora-local", next, "main"))
	head, err := deps.Git.RemoteHead(ctx, "theora-local", "main")
	if err != nil || head != next {
		t.Fatal("subsequent publication", head, err)
	}
}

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
	realRepo, project := newOriginProject(t, false)
	originGit(t, realRepo, "remote", "add", "origin", "https://github.example/owner/project.git")
	originGit(t, realRepo, "config", "branch.main.remote", "origin")
	originGit(t, realRepo, "config", "branch.main.merge", "refs/heads/main")
	originGit(t, realRepo, "update-ref", "refs/remotes/origin/main", originGit(t, realRepo, "rev-parse", "HEAD"))
	designOK(t, projectDatabase(project))
	entry := projectEntry{Name: "needs-gh", Path: project}
	key := strings.ToLower(entry.Path)
	cfg := config.Default(entry.Path, config.DefaultRoles(entry.Path))
	designOK(t, config.SaveProject(projectConfigPath(entry.Path), cfg.Project))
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
