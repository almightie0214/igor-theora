package permission

import (
	"path/filepath"
	"strings"
)

func ValidMode(mode string) bool {
	return mode == "default" || mode == "edit" || mode == "auto" || mode == "full"
}

func priority(effect string) int {
	switch effect {
	case "allow":
		return 1
	case "ask":
		return 2
	case "deny":
		return 3
	}
	return 0
}

type request struct {
	project, action, target, actual string
	reason                          string
}

func (r *Rules) request(project, action, target string) (request, bool) {
	q := request{project: project, action: action, target: target}
	switch action {
	case "read", "write":
		return r.fileRequest(q)
	case "web":
		if target != "web_search" {
			var err error
			q.target, err = NormalizeHost(target)
			return q, err == nil
		}
	}
	return q, true
}

func (r *Rules) matches(rule Rule, q request) bool {
	if rule.Action != q.action || rule.Project != "" && folded(rule.Project) != folded(q.project) {
		return false
	}
	switch q.action {
	case "read", "write":
		return r.fileMatches(rule, q)
	case "mcp":
		return rule.Target == "*" || q.target == rule.Target || strings.HasPrefix(q.target, rule.Target+"/")
	case "web":
		if rule.Default && rule.Effect == "allow" {
			return rule.Target == q.target
		}
		return webMatches(rule.Target, q.target)
	default:
		return rule.Target == "*" || rule.Target == q.target
	}
}

func (r *Rules) Matches(rule Rule, project, action, target string) bool {
	if rule.Action != action || rule.normalizeHost() != nil {
		return false
	}
	q, ok := r.request(project, action, target)
	return ok && q.reason == "" && r.matches(rule, q)
}

func (r *Rules) Decide(project, mode, action, target string) Decision {
	q, ok := r.request(project, action, target)
	if !ok {
		return Decision{Effect: "deny"}
	}
	d := r.decide(mode, q)
	d.Path = q.actual
	if action == "write" && d.Effect != "deny" && r.outsideProject(q) {
		d.Effect, d.Outside = "ask", true
		if d.Rule == nil && q.reason == "" && (mode == "auto" || mode == "full") {
			d.Effect = "judge"
		}
		if d.Reason == "" {
			d.Reason = "저장소 밖 쓰기"
		}
	}
	return d
}

func (r *Rules) outsideProject(q request) bool {
	// Harness files, including memories, live outside the writable worktree even
	// when the installation sits directly under the checkout.
	return q.reason != "" || !within(q.project, q.actual) || !within(q.project, q.target) || within(q.project, r.home) && within(r.home, q.actual)
}

func (r *Rules) decide(mode string, q request) Decision {
	var found, fallback *Rule
	for _, rule := range r.entries {
		if !r.matches(rule, q) {
			continue
		}
		if rule.Effect == "deny" {
			return rule.decision()
		}
		if rule.Default && rule.Action == "web" && rule.Target == "*" {
			fallback = &rule
			continue
		}
		if found == nil || priority(rule.Effect) > priority(found.Effect) || rule.Locked {
			found = &rule
		}
	}
	if q.reason != "" {
		return Decision{Effect: "ask", Reason: q.reason}
	}
	if found == nil {
		found = fallback
	}
	if found != nil {
		return found.decision()
	}
	return modeDecision(mode, q)
}

func modeDecision(mode string, q request) Decision {
	if mode == "auto" || mode == "full" || q.action == "read" || mode == "edit" && q.action == "write" && within(q.project, q.actual) {
		return Decision{Effect: "allow"}
	}
	return Decision{Effect: "ask"}
}

func within(project, name string) bool {
	root, err := physical(project)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(root, name)
	return err == nil && filepath.IsLocal(rel)
}
