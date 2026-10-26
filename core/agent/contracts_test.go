package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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

// HarnessConfiguration checks this JSON against DefaultAssistant; agent cannot import config.
func assistantDefaultPolicy(t *testing.T) AssistantPolicy {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "core", "design", "11-config.md"))
	loopEqual(t, err, nil)
	_, section, ok := strings.Cut(string(data), "### 11.5 ")
	loopEqual(t, ok, true)
	_, block, ok := strings.Cut(section, "```json\n")
	loopEqual(t, ok, true)
	block, _, ok = strings.Cut(block, "```")
	loopEqual(t, ok, true)
	var cfg struct{ Assistant AssistantPolicy }
	loopEqual(t, json.Unmarshal([]byte(block), &cfg), nil)
	return cfg.Assistant
}
