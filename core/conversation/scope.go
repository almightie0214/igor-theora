package conversation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/judge"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
)

type writeScope struct {
	Write  []string `json:"allowWrite"`
	Create []string `json:"allowCreate"`
}

func (s writeScope) paths() []string { return slices.Concat(s.Write, s.Create) }

type shellPlan struct {
	mode, dir, root string
	repo, missing   bool
}

func (s writeScope) expand(p shellPlan) (writeScope, bool) {
	if p.root == "" || p.repo && slices.Contains(s.Write, p.root) || !p.repo && slices.Contains(s.Create, p.root) {
		return s, false
	}
	// Never mutate the snapshot held by a running worker.
	other, add := &s.Create, &s.Write
	if !p.repo {
		other, add = add, other
	}
	*other = slices.DeleteFunc(slices.Clone(*other), func(v string) bool { return v == p.root })
	*add = append(slices.Clip(*add), p.root)
	return s, true
}

func inside(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && filepath.IsLocal(rel)
}

func (l *live) shellPlan(ctx context.Context, dir, mode string) (shellPlan, permission.Decision, error) {
	d, err := l.decision(Pending{Action: "write", Target: dir}, mode)
	if err != nil {
		return shellPlan{}, d, err
	}
	if d.Effect == "deny" || d.Path == "" {
		return shellPlan{}, d, lang.Errorf("작업 폴더 쓰기 거부: %s", dir)
	}
	p := shellPlan{dir: d.Path, mode: mode}
	parent, err := existingDirectory(p.dir)
	if err != nil {
		return p, d, err
	}
	p.missing = parent != p.dir
	if mode != "full" {
		root, branch, err := l.resolveProject(ctx, parent)
		if err != nil {
			return p, d, err
		}
		p.root, p.repo = root, branch != ""
		if p.missing && !p.repo {
			p.root = fileio.NormalizedPath(p.dir)
		}
	}
	return p, d, nil
}

func existingDirectory(dir string) (string, error) {
	for {
		info, err := os.Stat(dir)
		if errors.Is(err, os.ErrNotExist) && filepath.Dir(dir) != dir {
			dir = filepath.Dir(dir)
			continue
		}
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "", lang.Errorf("작업 폴더가 아님: %s", dir)
		}
		return dir, nil
	}
}

// readsOnly asks the judge whether a command changes nothing. Its reason goes on the card when it may change something.
func (l *live) readsOnly(ctx context.Context, p *Pending) bool {
	if _, err := os.Stat(p.Dir); err != nil {
		return false
	}
	r := l.judgeAction(ctx, *p, permission.Decision{Effect: "read_only"})
	l.step.ruled(r)
	p.why = r.Reason
	return r.Effect == "allow"
}

func (l *live) permitShell(ctx context.Context, p Pending) (string, error) {
	mode := l.currentMode()
	plan, d, unplanned := l.shellPlan(ctx, p.Dir, mode)
	var kept *store.Allowance
	l.mu.Lock()
	// Calls run one at a time, so this is what the command runs with.
	scope, expand := l.exec.scope.expand(plan)
	l.mu.Unlock()
	if unplanned == nil {
		p.Request = p.shellRequest(plan, scope)
		var err error
		if kept, err = l.kept(p); err != nil {
			return "", err
		}
	}
	if mode == "default" && kept == nil && l.readsOnly(ctx, &p) {
		l.exec.plan = shellPlan{mode: mode, dir: p.Dir}
		return "", nil
	}
	if unplanned != nil {
		return "error: " + unplanned.Error(), nil
	}
	p.Scope = scope.shown(l.language(), plan, expand)
	effect, judged := l.shellEffect(ctx, &p, plan, d, kept, expand)
	if effect == "deny" {
		l.judgeDenials++
		l.judgeChanged = true
		return l.step.blocked("error: 도구 호출 막힘: 셸 — "+p.why.Error(), nil)
	}
	if mode != "full" && plan.root != "" {
		if err := sandbox.CheckVolumeWrite(plan.root); err != nil {
			return "error: " + l.exec.startFailed(err).Error(), nil
		}
	}
	if out, err := l.confirmShell(ctx, p, plan, d, effect, judged); out != "" || err != nil {
		return l.step.blocked(out, err)
	}
	if judged && l.judgeDenials > 0 {
		l.judgeDenials, l.judgeChanged = 0, true
	}
	l.exec.plan = plan
	return "", nil
}

func (l *live) shellEffect(ctx context.Context, p *Pending, plan shellPlan, d permission.Decision, kept *store.Allowance, expand bool) (string, bool) {
	if kept != nil && !d.Fixed {
		return "allow", false
	}
	if d.Effect == "ask" {
		if d.Reason != nil {
			p.why = d.Reason
		}
		return "ask", false
	}
	if plan.mode == "auto" && d.Effect == "allow" && (!expand || inside(l.c.Repo, plan.root) || plan.repo && inside(plan.root, l.c.Repo)) {
		return "allow", false
	}
	judged := *p
	judged.Scope = plan.description(lang.Korean, expand)
	r := l.review(p.Request, func() judge.Ruling { return l.judgeAction(ctx, judged, permission.Decision{Effect: "judge"}) })
	p.why = r.Reason
	return r.Effect, true
}

// confirmShell asks the person when it is theirs to say. An answer took time, so what the command may write is read again after it.
func (l *live) confirmShell(ctx context.Context, p Pending, plan shellPlan, d permission.Decision, effect string, judged bool) (string, error) {
	if effect != "ask" && !judged {
		return "", nil
	}
	if effect == "ask" {
		p.Kind, p.Rule, p.fixed, p.Judge = "permission", d.Rule, d.Fixed, l.step.Judge
		if out, err := l.ask(ctx, &p); err != nil || out != "" {
			if errors.Is(err, errWords) {
				return "error: " + err.Error(), nil
			}
			return out, err
		}
	}
	now, check, err := l.shellPlan(ctx, p.Dir, plan.mode)
	if err != nil || now != plan || changedBoundary(d, check) || check.Effect == "ask" && effect != "ask" {
		return "error: " + errBoundaryChanged.Error(), nil
	}
	return "", nil
}

// shown is what the card says of it: the place a yes adds, and the others the conversation can write to already.
func (s writeScope) shown(l lang.Language, plan shellPlan, expand bool) string {
	added := plan.description(l, expand)
	others := slices.DeleteFunc(s.paths(), func(v string) bool { return v == plan.root })
	if len(others) == 0 {
		return added
	}
	also := l.Say("함께 쓸 수 있는 곳 %s", strings.Join(others, ", "))
	if added == "" {
		return also
	}
	return added + " · " + also
}

func (plan shellPlan) description(l lang.Language, expand bool) string {
	switch {
	case plan.missing && (expand || plan.mode == "full"):
		label := l.Say("%s를 만들고 쓰기 허락", plan.dir)
		if plan.repo {
			label += " · " + l.Say("저장소 전체 %s", plan.root)
		}
		return label
	case expand && plan.repo:
		return l.Say("저장소 전체 쓰기 허락 · %s", plan.root)
	case expand:
		return l.Say("바로 아래 새 항목과 그 안에 쓰기 허락 · %s", plan.root)
	}
	return ""
}
