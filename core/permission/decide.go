package permission

import (
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

func ValidMode(mode string) bool {
	return mode == "default" || mode == "auto" || mode == "full"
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

// Place is where a request comes from: the project that the person made the rules for, and the folder in which its files are
// changed. They differ in a linked checkout of the project.
type Place struct{ Project, Folder string }

// At is the place of work done in the project itself.
func At(project string) Place { return Place{Project: project, Folder: project} }

type request struct {
	Place
	action, target, actual string
	// names are what a rule that lets a file through goes by, and shown what one that holds it back also does.
	names, shown []string
	reason       error
}

func (r *Rules) request(at Place, action, target string) (request, bool) {
	q := request{Place: at, action: action, target: target}
	switch action {
	case "read", "write":
		q, ok := r.fileRequest(q)
		if ok {
			q.nameFile()
		}
		return q, ok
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
	if rule.Action != q.action || rule.Project != "" && folded(rule.Project) != folded(q.Project) {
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
	case "computer":
		return rule.Target == "*" || program(rule.Target) == program(q.target)
	default:
		return rule.Target == "*" || rule.Target == q.target
	}
}

func (r *Rules) Matches(rule Rule, at Place, action, target string) bool {
	if rule.Action != action || rule.normalizeHost() != nil {
		return false
	}
	q, ok := r.request(at, action, target)
	return ok && q.reason == nil && r.matches(rule, q)
}

func (r *Rules) Decide(at Place, mode, action, target string) Decision {
	q, ok := r.request(at, action, target)
	if !ok {
		return Decision{Effect: "deny"}
	}
	d := r.decide(mode, q)
	d.Path = q.actual
	d.Outside = (action == "read" || action == "write") && r.outside(q)
	if action == "write" && d.Effect != "deny" && d.Outside {
		if d.Rule == nil && q.reason == nil {
			d.Effect = Unruled(mode)
		} else {
			d.Effect = "ask"
		}
		if d.Reason == nil {
			d.Reason = lang.Errorf("저장소 밖 쓰기")
		}
	}
	return d
}

func (r *Rules) outside(q request) bool {
	// Harness files, including memories, live outside the writable worktree even
	// when the installation sits directly under the checkout.
	return q.reason != nil || !within(q.Folder, q.actual) || !within(q.Folder, q.target) || within(q.Folder, r.home) && within(r.home, q.actual)
}

// rank orders the rules that match one request: a locked one, then those the person made, then the defaults. Among
// equals asking wins over allowing, and the default for every host comes last.
func (r Rule) rank() int {
	switch {
	case r.Locked:
		return 5
	case !r.Default:
		return 2 + priority(r.Effect)
	case r.Target == "*":
		return 0
	}
	return priority(r.Effect)
}

func (r *Rules) decide(mode string, q request) Decision {
	var found *Rule
	for _, rule := range r.entries {
		if !r.matches(rule, q) {
			continue
		}
		if rule.Effect == "deny" {
			return rule.decision()
		}
		if found == nil || rule.rank() > found.rank() {
			found = &rule
		}
	}
	if q.reason != nil {
		return Decision{Effect: "ask", Reason: q.reason, Fixed: true}
	}
	if found != nil {
		return found.decision()
	}
	return modeDecision(mode, q)
}

// Unruled is who looks at what no rule settles and the mode does not just let through: the person, or the judge in the
// modes that leave it to one.
func Unruled(mode string) string {
	if mode == "auto" || mode == "full" {
		return "judge"
	}
	return "ask"
}

// program is the name of a program however it is written.
func program(name string) string { return strings.TrimSuffix(strings.ToLower(name), ".exe") }

func modeDecision(mode string, q request) Decision {
	if q.action == "computer" { // The person lets each program be used, in every mode.
		return Decision{Effect: "ask"}
	}
	if q.action == "mcp" || q.action == "browser" || q.action == "theora" && q.target == "git_push" { // No rule lets these through, see tooWide.
		return Decision{Effect: Unruled(mode)}
	}
	if mode == "auto" || mode == "full" || q.action == "read" || q.action == "theora" && q.target == "git_fetch" {
		return Decision{Effect: "allow"}
	}
	return Decision{Effect: "ask"}
}

func within(folder, name string) bool {
	root, err := physical(folder)
	return err == nil && under(root, name) != ""
}

// under gives a path below a folder relative to it, and nothing for one that is elsewhere.
func under(folder, name string) string {
	rel, err := filepath.Rel(folder, name)
	if err != nil || !filepath.IsLocal(rel) {
		return ""
	}
	return rel
}
