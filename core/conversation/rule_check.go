package conversation

import (
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
)

// RuleCheck is what a call would meet: allow, ask, deny or judge.
type RuleCheck struct {
	Effect  string           `json:"effect"`
	Reading bool             `json:"reading,omitzero"` // a conversation that only plans does not do it, whatever the rules say
	Rule    *permission.Rule `json:"rule,omitempty"`
	Reason  string           `json:"reason,omitempty"`
	Path    string           `json:"path,omitempty"` // the file it comes to
	Linked  bool             `json:"linked,omitzero"`
	Outside bool             `json:"outside,omitzero"`
	// Command is what a connection of a command to the host meets, free where nothing looks at it.
	Command string `json:"command,omitempty"`
}

// checkedTools does each action that can be checked. A command is judged by all that it touches, and cannot.
var checkedTools = map[string]string{"read": "read", "write": "write", "web": "web_read", "mcp": "mcp", "computer": computerTool}

// CheckRules tells what a call of the assistant would meet in a project, by the same decisions as a real one. What the
// person let one conversation do counts for nothing here.
func (e *Engine) CheckRules(repo, mode string, plans bool, action, target string) (RuleCheck, error) {
	tool := checkedTools[action]
	if tool == "" || !permission.ValidMode(mode) || !filepath.IsAbs(repo) || target == "" {
		return RuleCheck{}, lang.Errorf("동작, 대상, 프로젝트, 권한 모드를 확인하세요")
	}
	if action == "web" {
		var err error
		if target, err = writtenHost(target); err != nil {
			return RuleCheck{}, err
		}
	}
	e.settings.Lock()
	defer e.settings.Unlock()
	rules, err := e.loadRules()
	if err != nil {
		return RuleCheck{}, err
	}
	d := rules.Decide(permission.At(repo), mode, action, target)
	c := RuleCheck{Effect: d.Effect, Rule: d.Rule, Path: d.Path, Outside: d.Outside}
	if d.Reason != nil {
		c.Reason = d.Reason.Error()
	}
	c.Linked = d.Path != "" && d.Path != permission.Absolute(repo, e.Profile, target)
	if plans && d.Effect != "deny" {
		if !planning.runs(tool, action, "") {
			c.Effect, c.Reading, c.Rule, c.Reason = "deny", true, nil, ""
		} else if action == "mcp" {
			c.Effect = "ask"
		}
	}
	if action == "web" {
		c.Command = connection(rules, repo, mode, plans, target)
	}
	return c, nil
}

// writtenHost reads an address or a host alone, and leaves web_search as it is.
func writtenHost(target string) (string, error) {
	switch {
	case target == "web_search":
		return target, nil
	case !strings.Contains(target, "://"):
		target = "https://" + target
	}
	return hostOf(target)
}

// connection is what a command meets on its way to a host. With full leave only one that changes nothing is in a sandbox.
func connection(rules *permission.Rules, repo, mode string, plans bool, host string) string {
	switch {
	case host == "web_search":
		return ""
	case mode == "full" && !plans:
		return "free"
	}
	allow, _, ruled := rules.Network(repo, host)
	switch {
	case !ruled:
		return permission.Unruled(mode)
	case allow:
		return "allow"
	}
	return "deny"
}
