package main

import (
	"bytes"
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"path/filepath"
	"strings"
	"testing"
)

func issueGitCases(t *testing.T) {
	testHome(t)
	dir, _ := projectStore(t)
	for _, mode := range []string{"local", "hosting", "auth-off", "read-error", "upstream-error", "gh-absent", "not-github"} {
		t.Run(mode, func(t *testing.T) {
			service := issueService(dir, nil)
			host := &issueHost{}
			service.host = host
			service.checkGh = func(context.Context, string) error {
				if mode == "gh-absent" {
					_, err := gitops.Executable("theora-absent-gh-fixture")
					if err == nil {
						t.Error("missing command fixture unexpectedly exists")
					}
					return err
				}
				if mode == "auth-off" {
					return errors.New("not logged in")
				}
				return nil
			}
			service.open = func(_ context.Context, path, branch string) (hostingRepository, error) {
				if path != dir || branch != "main" {
					t.Fatal(path, branch)
				}
				if mode == "read-error" {
					return nil, errors.New("Git open failed")
				}
				repo := readStub{exists: mode != "local"}
				if mode == "upstream-error" {
					repo.err = errors.New("injected upstream read error")
				}
				if mode == "not-github" {
					repo.githubErr = errors.New("local upstream")
				}
				return repo, nil
			}
			got, err := service.hosting(contractContext(t))
			if (err != nil) != (mode == "read-error" || mode == "upstream-error") || (got == host) != (mode == "hosting") {
				t.Fatal(got, err)
			}
			if mode == "not-github" {
				n, warning, err := service.create(contractContext(t), graph.Goal{ID: "g"}, nil)
				if n != 0 || warning != "" || err != nil || host.calls != 0 {
					t.Fatal("non-GitHub created issue copy", n, warning, err, host.calls)
				}
			}
		})
	}
}

func consoleGitCases(t *testing.T) {
	testHome(t)
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main")
	for _, tc := range []struct {
		remote, want string
		bad          bool
	}{
		{"git@github.com:org/repo.git", "https://github.com/org/repo", false},
		{"https://secret@github.com/org/repo.git", "https://github.com/org/repo", false},
		{"https://example.invalid/org/repo", "", false}, {"", "", true},
	} {
		metadata := func(_ context.Context, project string, args ...string) ([]byte, error) {
			if project != dir {
				t.Fatal(project)
			}
			if tc.bad {
				return nil, errors.New("injected local Git read failure")
			}
			if args[0] == "for-each-ref" {
				return []byte("origin\n"), nil
			}
			return []byte(tc.remote), nil
		}
		got, err := consoleRepoURLFromGit(contractContext(t), dir, "main", metadata)
		if got != tc.want || (err != nil) != tc.bad {
			t.Fatal(got, err)
		}
	}
}

func gateOutputCases(t *testing.T) {
	testHome(
		// Lookup failure, not a child process: test the command's reporting boundary.
		t)

	t.Setenv("PATH", t.TempDir())
	for _, passed := range []bool{true, false} {
		report := gate.Report{Passed: passed, Affected: []string{"./cmd/theora"}, Commands: []gate.CommandResult{{Argv: []string{"fake-check"}, Stdout: []byte("out"), Stderr: []byte("err"), StdoutTruncated: true}}}
		var failure error
		if !passed {
			failure = errors.New("check failed")
			report.Commands[0].ExitCode = 7
		}
		var out bytes.Buffer
		code, err := gateCommandOutput(contractContext(t), t.TempDir(), &out, report, failure)
		if (code == 0) != passed || !errors.Is(err, failure) {
			t.Fatal(code, err)
		}
		for _, part := range []string{"테스트 대상 1개 패키지", "argv: [\"fake-check\"]", "stdout (truncated=true):\nout", "stderr (truncated=false):\nerr", "revision: none"} {
			if !strings.Contains(out.String(), part) {
				t.Fatal(out.String(), part)
			}
		}
	}
}
