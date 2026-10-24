package main

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gitops"
	"io"
	"log/slog"
	"strings"
	"testing"
)

type readStub struct {
	head              string
	changed, exists   bool
	files, localFiles map[string][]byte
	err               error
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

func hostingGitCases(t *testing.T) {
	testHome(t)
	cfg := config.Default(t.TempDir(), "")
	for _, tc := range []struct {
		name           string
		upstream, auth bool
		bad            bool
	}{
		{"local", false, false, false}, {"hosting", true, true, false}, {"auth-off", true, false, false}, {"read-error", true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := readStub{head: strings.Repeat("a", 40), exists: tc.upstream}
			if tc.bad {
				repo.err = errors.New("injected upstream read error")
			}
			checks := 0
			check := func(context.Context, string) error {
				checks++
				if !tc.auth {
					return errors.New("auth unavailable")
				}
				return nil
			}
			host, err := runHosting(contractContext(t), repo, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), check)
			if (err != nil) != tc.bad || (host != nil) != (tc.upstream && tc.auth && !tc.bad) {
				t.Fatal(host, err)
			}
			if !tc.upstream && checks != 0 {
				t.Fatal("local mode called hosting")
			}
		})
	}
}
