package permission

import (
	"path/filepath"
	"strings"
)

func ValidMode(mode string) bool { return mode == "default" || mode == "edit" || mode == "auto" }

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
	command, switchPrefix           shellCommand
	reason                          string
}

func (r *Rules) request(project, action, target string) (request, bool) {
	q := request{project: project, action: action, target: target}
	switch action {
	case "shell":
		q.command, q.switchPrefix = commandForms(target)
		if q.command.runner() || q.switchPrefix.word != "" && q.switchPrefix.runner() {
			q.reason = "셸 실행기 안의 명령은 판정할 수 없음"
		}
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
	case "shell":
		pattern := commandPrefix(rule.Target)
		restrict := rule.Effect != "allow"
		return q.command.matches(pattern, restrict) || restrict && q.switchPrefix.matches(pattern, true)
	case "mcp":
		return rule.Target == "*" || q.target == rule.Target || strings.HasPrefix(q.target, rule.Target+"/")
	case "web":
		return webMatches(rule.Target, q.target)
	default:
		return rule.Target == "*" || rule.Target == q.target
	}
}

func (r *Rules) Matches(rule Rule, project, action, target string) bool {
	if rule.Action != action || rule.normalizeHost() != nil {
		return false
	}
	parts := []shellPart{{action, target}}
	if action == "shell" {
		var reason string
		parts, reason = shellParts(target)
		if reason != "" {
			return false
		}
	}
	for _, part := range parts {
		q, ok := r.request(project, part.action, part.target)
		if ok && q.reason == "" && r.matches(rule, q) {
			return true
		}
	}
	return false
}

func (r *Rules) Decide(project, mode, action, target string) Decision {
	if action == "shell" {
		return r.DecideShell(project, mode, target, "")
	}
	q, ok := r.request(project, action, target)
	if !ok {
		return Decision{Effect: "deny"}
	}
	return r.decide(mode, q)
}

func (r *Rules) DecideShell(project, mode, line, dir string) Decision {
	parts, reason := shellParts(line)
	if reason != "" {
		return Decision{Effect: "ask", Reason: reason, Unjudged: true}
	}
	result := Decision{Effect: "allow"}
	for _, part := range parts {
		target := part.target
		if part.action != "shell" && dir != "" && !filepath.IsAbs(target) {
			var ok bool
			target, ok = redirectPath(project, dir, target)
			if !ok {
				return Decision{Effect: "deny"}
			}
		}
		q, ok := r.request(project, part.action, target)
		if !ok {
			return Decision{Effect: "deny"}
		}
		result = stronger(result, r.decide(mode, q))
		if result.Effect == "deny" {
			break
		}
	}
	return result
}

func stronger(a, b Decision) Decision {
	if a.Effect == b.Effect {
		// Another part's rule still asks when one part is unjudged.
		a.Unjudged, b.Unjudged = a.Unjudged && b.Unjudged, a.Unjudged && b.Unjudged
	}
	if a.Effect != b.Effect {
		if priority(a.Effect) > priority(b.Effect) {
			return a
		}
		return b
	}
	if a.Reason != "" || b.Reason == "" && a.Rule != nil && a.Rule.Locked {
		return a
	}
	if b.Reason != "" || b.Rule != nil {
		return b
	}
	return a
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
		return Decision{Effect: "ask", Reason: q.reason, Unjudged: found == nil || found.Effect == "allow"}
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
	if mode == "auto" || q.action == "read" || mode == "edit" && q.action == "write" && within(q.project, q.actual) {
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
