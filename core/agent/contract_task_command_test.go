package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
)

func TestTaskCommandPolicy(t *testing.T) {
	for _, tc := range []struct {
		name string
		argv []string
		want string
	}{
		{"general", []string{"node", "script.js"}, ""},
		{"git read", []string{"git", "-C", ".", "-c", "x=y", "status"}, ""},
		{"git query", []string{"git", "--version"}, ""},
		{"git attached", []string{`C:\bin\GIT.EXE`, "-Cdir", "--git-dir=repo", "push"}, "direct git push"},
		{"git values", []string{"/usr/bin/git", "--work-tree", ".", "--namespace=x", "--config-env", "x=ENV", "commit"}, "direct git commit"},
		{"unknown option", []string{"git", "--unknown", "status"}, "unknown git global option"},
		{"missing value", []string{"git", "-C"}, "requires a value"},
		{"empty value", []string{"git", "--git-dir="}, "requires a value"},
		{"gh path", []string{`C:\tools\GH.EXE`, "status"}, "direct gh"},
		{"theora path", []string{"/bin/Theora.exe", "status"}, "direct theora"},
		{"empty argv", nil, "executable"},
		{"nul", []string{"go", "a\x00b"}, "NUL"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := TaskCommandPolicy(tc.argv)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("argv=%q err=%v want=%q", tc.argv, err, tc.want)
			}
		})
	}
	for _, command := range strings.Fields("commit push checkout switch reset rebase merge cherry-pick am update-ref symbolic-ref branch tag worktree stash fetch pull bisect revert") {
		if err := TaskCommandPolicy([]string{"git", command}); err == nil {
			t.Errorf("git %s was accepted", command)
		}
	}
	t.Run("expanded executable", func(t *testing.T) {
		s := Spec{Role: "implementer", TempDir: t.TempDir(), executor: &scriptedExecutor{run: func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
			t.Fatal("blocked executable ran")
			return gate.CommandResult{}, nil
		}}}
		out, denied := runTool(context.Background(), s, []string{"{tmp}/git.exe", "push"}, "call")
		if denied || !strings.Contains(out, "direct git push") {
			t.Fatalf("out=%q denied=%v", out, denied)
		}
	})
	t.Run("run execution observations", checkRunObservations)
	t.Run("review execution outputs", checkReviewExecutionTools)
	t.Run("opaque run call IDs", checkOpaqueRunIDs)
	t.Run("logical run argv", checkLogicalRunArgv)
	t.Run("reused provider run ID", checkReusedProviderRunID)
	t.Run("bounded output renderers", checkBoundedOutputRenderers)
	t.Run("continue after rejection", checkTaskCommandContinue)
	t.Run("repeated rejection", checkTaskCommandProgress)
}

func checkTaskCommandContinue(t *testing.T) {
	for _, lane := range []bool{false, true} {
		s, p := testSpec(t)
		for _, command := range strings.Fields("commit push checkout switch reset rebase merge cherry-pick am update-ref symbolic-ref branch") {
			p.responses = append(p.responses, response(call("run", `{"argv":["git","-C",".","`+command+`"]}`)))
		}
		p.responses = append(p.responses, response(call("run", `{"argv":["node","test.js"]}`)), response(call("submit", `{"summary":"done","tests_run":[]}`)))
		s.Lane = lane
		s.Limits.NoProgressWindow = 100
		calls := 0
		s.executor = &scriptedExecutor{run: func(_ context.Context, _ string, argv []string, opts gate.Options) (gate.CommandResult, error) {
			calls++
			if strings.Join(argv, " ") != "node test.js" || !opts.TaskEnv || opts.Timeout != 0 || opts.IdleTimeout <= 0 || opts.Clock != s.Clock {
				t.Fatalf("argv=%v options=%+v", argv, opts)
			}
			return gate.CommandResult{}, nil
		}}
		r, err := Run(context.Background(), s)
		if err != nil || r.Submit == nil || calls != 1 || len(p.requests) != 14 {
			t.Fatalf("lane=%t result=%+v calls=%d requests=%d err=%v", lane, r, calls, len(p.requests), err)
		}
		if out := skillOutput(t, p.requests[1].Items, "run"); !strings.Contains(out, "direct git commit") {
			t.Fatalf("missing rejection: %q", out)
		}
	}
}

func checkTaskCommandProgress(t *testing.T) {
	s, p := testSpec(t)
	for i := 0; i < 12; i++ {
		p.responses = append(p.responses, response(call("run", `{"argv":["git","push"]}`)))
	}
	_, err := Run(context.Background(), s)
	assertFailure(t, err, "no_progress")
}
