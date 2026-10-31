package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
)

func checkRunPath(t *testing.T) {
	fault := errors.New("installation registry unavailable")
	for _, tc := range []struct {
		name                    string
		initial, refresh, final error
		calls                   int
	}{
		{"installed", nil, nil, nil, 2},
		{"still absent", nil, nil, fault, 2},
		{"refresh failure", nil, fault, nil, 1},
		{"other failure", fault, nil, nil, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old, installed := t.TempDir(), t.TempDir()
			t.Setenv("PATH", old)
			ctx := context.Background()
			argv := []string{"theora-test-new-tool"}
			_, missing := gate.RunCommand(ctx, old, argv, gate.Options{})
			if missing == nil {
				t.Fatal("missing executable succeeded")
			}
			initial := tc.initial
			if initial == nil {
				initial = missing
			}
			calls := 0
			commands := commandExecutor{
				refreshPath: func() error {
					if tc.refresh != nil {
						return tc.refresh
					}
					return os.Setenv("PATH", old+string(os.PathListSeparator)+installed)
				},
				run: func(_ context.Context, dir string, args []string, _ gate.Options) (gate.CommandResult, error) {
					calls++
					if dir != old || len(args) != 1 || args[0] != argv[0] {
						t.Fatalf("retry changed command: %q %q", dir, args)
					}
					if calls == 1 {
						return gate.CommandResult{ExitCode: -1}, initial
					}
					if os.Getenv("PATH") != old+string(os.PathListSeparator)+installed {
						t.Fatal("retry did not see refreshed PATH")
					}
					return gate.CommandResult{Stdout: []byte("installed")}, tc.final
				},
			}
			result, err := commands.RunCommand(ctx, old, argv, gate.Options{})
			want := tc.final
			if tc.calls == 1 {
				want = initial
			}
			if calls != tc.calls || !errors.Is(err, want) || (tc.refresh != nil && !errors.Is(err, tc.refresh)) {
				t.Fatalf("calls=%d result=%+v error=%v; want calls=%d error=%v", calls, result, err, tc.calls, want)
			}
			if err == nil && string(result.Stdout) != "installed" {
				t.Fatal("retry output lost", result)
			}
		})
	}
}

func checkAssistantGitHubRules(t *testing.T) {
	policy := assistantDefaultPolicy(t)
	for _, tc := range []struct {
		command, want string
	}{
		{"gh pr list --json number", "allow"},
		{"gh run view 1 --log", "allow"},
		{"gh secret list", "allow"},
		{"gh issue comment 1 -b x", "allow"},
		{"gh pr create --title t --body-file f", "allow"},
		{"gh pr close 1 --delete-branch", "allow"},
		{"gh workflow run ci", "allow"},
		{"gh pr merge 1 --admin", "review"},
		{"gh repo clone o/r", "review"},
		{"gh pr co 1", "review"},
		{"gh repo clone o/r d -- --config=core.sshCommand=x", "review"},
		{"gh api -X DELETE repos/o/r", "review"},
		{"gh config get oauth_token", "review"},
		{"gh auth status --show-token", "review"},
		{"gh issue delete 1", "review"},
		{"gh issue -R o/r delete 1", "review"},
	} {
		for _, outside := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/outside=%t", tc.command, outside), func(t *testing.T) {
				action := AssistantAction{Kind: "run", Argv: strings.Fields(tc.command), Outside: outside}
				loopEqual(t, Decide(policy, action), tc.want)
			})
		}
	}
	l := &loop{spec: Spec{Assistant: &Assistant{Policy: policy}}, tainted: true}
	action := AssistantAction{Kind: "run", Argv: []string{"gh", "issue", "comment", "1", "-b", "x"}}
	loopEqual(t, l.assistantDecision(action), "review")
}

// Mirrors config.DefaultAssistant's gh rules; agent cannot import config.
func assistantDefaultPolicy(t *testing.T) AssistantPolicy {
	var policy AssistantPolicy
	for _, command := range []string{
		"gh status",
		"gh issue list", "gh issue view", "gh issue status",
		"gh pr list", "gh pr view", "gh pr status", "gh pr diff", "gh pr checks",
		"gh run list", "gh run view", "gh run watch",
		"gh workflow list", "gh workflow view",
		"gh search issues", "gh search prs", "gh search repos", "gh search code", "gh search commits",
		"gh repo view", "gh repo list", "gh release list", "gh release view",
		"gh label list", "gh extension list", "gh secret list", "gh variable list",
		"gh issue create", "gh issue comment", "gh issue edit", "gh issue close", "gh issue reopen",
		"gh pr create", "gh pr comment", "gh pr edit", "gh pr close", "gh pr reopen",
		"gh pr review", "gh pr ready", "gh run rerun", "gh run cancel", "gh workflow run",
	} {
		for _, outside := range []bool{false, true} {
			policy.Rules = append(policy.Rules, AssistantRule{Kind: "run", Target: strings.Fields(command), Outside: outside, Action: "allow"})
		}
	}
	return policy
}
