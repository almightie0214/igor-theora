package permission

import (
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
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

func shellParts(line string) []string {
	var parts []string
	var quote rune
	start := 0
	add := func(end int) {
		if part := strings.TrimSpace(line[start:end]); part != "" {
			parts = append(parts, part)
		}
	}
	for i, ch := range line {
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '"':
			quote = ch
		case '&', '|', ';', '\r', '\n':
			add(i)
			start = i + 1
		}
	}
	add(len(line))
	return parts
}

func shellPrefix(pattern, line string) bool {
	normalize := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
	rest, ok := strings.CutPrefix(normalize(line), normalize(pattern))
	if !ok || rest == "" {
		return ok
	}
	next, _ := utf8.DecodeRuneInString(rest)
	return unicode.IsSpace(next) || next == '<' || next == '>'
}

type request struct {
	project, action, target, actual string
}

func (r *Rules) request(project, action, target string) (request, bool) {
	q := request{project: project, action: action, target: target}
	if action != "read" && action != "write" {
		return q, true
	}
	if !normalPath(target) {
		return q, false
	}
	q.target = absolute(project, r.profile, target)
	var err error
	q.actual, err = physical(q.target)
	return q, err == nil
}

func (r *Rules) matches(rule Rule, q request) bool {
	if rule.Action != q.action || rule.Project != "" && folded(rule.Project) != folded(q.project) {
		return false
	}
	switch q.action {
	case "read", "write":
		return r.fileMatches(rule, q)
	case "shell":
		return shellPrefix(rule.Target, q.target)
	case "mcp":
		return rule.Target == "*" || q.target == rule.Target || strings.HasPrefix(q.target, rule.Target+"/")
	case "web":
		if rule.Target == "*" {
			return q.target != "web_search"
		}
		return matchComponent(strings.ToLower(rule.Target), strings.ToLower(q.target))
	default:
		return rule.Target == "*" || rule.Target == q.target
	}
}

func (r *Rules) Matches(rule Rule, project, action, target string) bool {
	q, ok := r.request(project, action, target)
	if !ok {
		return false
	}
	if action != "shell" {
		return r.matches(rule, q)
	}
	for _, part := range shellParts(target) {
		q.target = part
		if r.matches(rule, q) {
			return true
		}
	}
	return false
}

func (r *Rules) Decide(project, mode, action, target string) Decision {
	q, ok := r.request(project, action, target)
	if !ok {
		return Decision{Effect: "deny"}
	}
	if action != "shell" {
		return r.decide(mode, q)
	}
	result := Decision{Effect: "allow"}
	for _, part := range shellParts(target) {
		q.target = part
		d := r.decide(mode, q)
		if priority(d.Effect) > priority(result.Effect) || d.Effect == result.Effect && result.Rule == nil {
			result = d
		}
	}
	return result
}

func (r *Rules) decide(mode string, q request) Decision {
	var found, fallback *Rule
	for _, rule := range r.entries {
		if !r.matches(rule, q) {
			continue
		}
		if rule.Locked {
			return Decision{Effect: rule.Effect, Rule: &rule}
		}
		if rule.Default && rule.Action == "web" && rule.Target == "*" {
			fallback = &rule
			continue
		}
		if found == nil || priority(rule.Effect) > priority(found.Effect) {
			found = &rule
		}
	}
	if found == nil {
		found = fallback
	}
	if found != nil {
		return Decision{Effect: found.Effect, Rule: found}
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
