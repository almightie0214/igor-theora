package main

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"log/slog"
	"strings"
	"testing"
)

type readStub struct {
	head              string
	changed, exists   bool
	files, localFiles map[string][]byte
	err               error
	github            func(string) (string, error)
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

func (f readStub) RefHead(context.Context, string) (string, error) { return f.head, f.err }

func (f readStub) GitHubRepo(_ context.Context, remote string) (string, error) {
	return f.github(remote)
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
	name, landing, reason   string
	upstream, auth, missing bool
	bad, repoBad            bool
	landingFault, wantHost  bool
	wantRepo                string
	wantLookups             int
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
		{name: "pr-local", landing: "pr", landingFault: true, reason: "no_upstream"},
		{name: "pr-auth-off", landing: "pr", upstream: true, landingFault: true, reason: "gh_login"},
		{name: "pr-gh-absent", landing: "pr", upstream: true, missing: true, landingFault: true, reason: "gh_missing"},
		{name: "pr-read-error", landing: "pr", upstream: true, auth: true, bad: true, landingFault: true},
		{name: "pr-address-error", landing: "pr", upstream: true, auth: true, repoBad: true, landingFault: true, wantLookups: 1},
		{name: "pr-hosting", landing: "pr", upstream: true, auth: true, wantHost: true, wantRepo: "github.example/owner/project", wantLookups: 1},
	} {
		t.Run(tc.name, func(t *testing.T) { checkHostingGit(t, cfg, tc) })
	}
}

func checkHostingGit(t *testing.T, cfg config.Config, tc hostingGitCase) {
	repo := readStub{head: strings.Repeat("a", 40), exists: tc.upstream}
	if tc.bad {
		repo.err = errors.New("injected upstream read error")
	}
	cfg.Project.Landing = tc.landing
	addresses := 0
	repo.github = func(remote string) (string, error) {
		addresses++
		if remote != "origin/main" {
			t.Fatal("PR repository lookup did not use upstream", remote)
		}
		if tc.repoBad {
			return "", errors.New("injected GitHub address rejection")
		}
		return "github.example/owner/project", nil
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
	host, pulls, reason, err := runHosting(contractContext(t), repo, cfg, slog.New(slog.NewTextHandler(&logs, nil)), check)
	tc.checkRun(t, host, pulls, reason, err, logs.String())
	if !tc.upstream && checks != 0 {
		t.Fatal("local mode called hosting")
	}
	if addresses != tc.wantLookups {
		t.Fatal("PR repository lookups", addresses)
	}
	issues := &goalIssues{project: cfg.Project.Path, host: gitops.GitHub{}, checkGh: check,
		open: func(context.Context, string, string) (hostingRepository, error) { return repo, nil }}
	issueHost, issueErr := issues.hosting(contractContext(t))
	if (issueErr != nil) != tc.bad || (issueHost != nil) != (tc.reason == "" && !tc.bad) {
		t.Fatal("issue hosting decision differs", issueHost, issueErr)
	}
}

func (tc hostingGitCase) checkRun(t *testing.T, host engine.Hosting, pulls engine.Pulls, reason string, err error, logs string) {
	if reason != tc.reason || !strings.Contains(logs, "hosting_reason: "+tc.reason) {
		t.Fatal("hosting reason", reason, logs)
	}
	if tc.landingFault {
		var setup *hostingSetupError
		if !errors.As(err, &setup) || setup.reason != tc.reason {
			t.Fatal("PR setup reason", err)
		}
	}
	failed := tc.bad || tc.landingFault
	if (err != nil) != failed || (host != nil) != tc.wantHost {
		t.Fatal(host, err)
	}
	if errors.Is(err, errRunLandingHosting) != tc.landingFault || runConfigurationError(err) != tc.landingFault {
		t.Fatal("landing fault classification", err)
	}
	gotRepo := ""
	if pulls != nil {
		gotRepo = pulls.Repository()
	}
	if gotRepo != tc.wantRepo {
		t.Fatal("PR adapter repository", gotRepo, tc.wantRepo)
	}
	if host != nil && host.(gitops.GitHub).Repo != "" {
		t.Fatal("issue adapter repository changed", host)
	}
}

type hostingHostGit struct{ hostGit }

func (g hostingHostGit) Upstream(context.Context, string) (string, bool, error) {
	return "origin/main", true, nil
}

func hostHostingSetup(t *testing.T) {
	for _, tc := range []struct{ reason, landing string }{
		{"gh_login", "push"}, {"gh_missing", "push"}, {"gh_login", "pr"}, {"gh_missing", "pr"},
	} {
		t.Run(tc.reason+"/"+tc.landing, func(t *testing.T) { checkHostHostingSetup(t, tc.reason, tc.landing) })
	}
}

func checkHostHostingSetup(t *testing.T, reason, landing string) {
	h, _ := newHostFixture(t)
	ctx := contractContext(t)
	entry := hostEntry(t, "needs-gh")
	key := strings.ToLower(entry.Path)
	cfg := config.Default(entry.Path, config.DefaultRoles(entry.Path))
	cfg.Project.Landing = landing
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
		repo := readStub{exists: true, github: func(string) (string, error) { return "github.example/o/r", nil }}
		host, pulls, why, err := runHosting(ctx, repo, cfg, logger, h.checkGh)
		if err != nil {
			return engine.Deps{}, nil, err
		}
		h.setHostingReason(key, why)
		deps, close, err := build(ctx, cfg, logger)
		deps.Git = hostingHostGit{hostGit{chatWriteGit: chatWriteGit{dir: cfg.Project.Path}}}
		deps.Hosting, deps.Pulls = host, pulls
		return deps, close, err
	}
	hostRegistry(t, entry)
	designOK(t, h.refresh(ctx))
	rows := readHostState(t, h)
	if rows[0].HostingReason != reason || (rows[0].Status == "unavailable") != (landing == "pr") {
		t.Fatal("setup reason not published", rows)
	}
	old := h.projects[key]
	authed = true
	designOK(t, h.refresh(ctx))
	if old != nil {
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
	}
	p := h.projects[key]
	if p == nil || p == old || p.deps.Hosting == nil || (p.deps.Pulls != nil) != (landing == "pr") {
		t.Fatal("project did not join with new hosting", p)
	}
	if rows := readHostState(t, h); rows[0].HostingReason != "" || rows[0].Status != "running" {
		t.Fatal("setup reason did not clear", rows)
	}
	before := checks
	designOK(t, h.refresh(ctx))
	if checks != before || h.projects[key] != p {
		t.Fatal("enabled hosting checked again", checks, before)
	}
}
