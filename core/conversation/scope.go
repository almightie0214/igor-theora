package conversation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/sandbox"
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

func (l *live) permitShell(ctx context.Context, p Pending) (string, error) {
	mode := l.currentMode()
	if mode == "default" {
		if _, err := os.Stat(p.Dir); err == nil {
			effect, reason := l.judgeAction(ctx, p, permission.Decision{Effect: "read_only"})
			if effect == "allow" {
				l.exec.plan = shellPlan{mode: mode, dir: p.Dir}
				return "", nil
			}
			p.Reason = reason
		}
	}
	plan, d, err := l.shellPlan(ctx, p.Dir, mode)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	effect, judged := l.shellEffect(ctx, &p, plan, d)
	if effect == "deny" {
		l.judgeDenials++
		l.judgeChanged = true
		return "error: 도구 호출 막힘: 셸 — " + p.Reason, nil
	}
	if mode != "full" && plan.root != "" {
		if err := sandbox.CheckVolumeWrite(plan.root); err != nil {
			return "error: " + l.exec.startFailed(err).Error(), nil
		}
	}
	if effect == "ask" || judged {
		if out, err := l.confirmShell(ctx, p, plan, d, effect); out != "" || err != nil {
			return out, err
		}
	}
	if judged && l.judgeDenials > 0 {
		l.judgeDenials, l.judgeChanged = 0, true
	}
	l.exec.plan = plan
	return "", nil
}

func (l *live) shellEffect(ctx context.Context, p *Pending, plan shellPlan, d permission.Decision) (string, bool) {
	l.mu.Lock()
	_, expand := l.exec.scope.expand(plan)
	l.mu.Unlock()
	p.Scope = plan.description(expand)
	if d.Effect == "ask" {
		if d.Reason != "" {
			p.Reason = d.Reason
		}
		return "ask", false
	}
	if plan.mode == "auto" && d.Effect == "allow" && (!expand || inside(l.c.Repo, plan.root) || plan.repo && inside(plan.root, l.c.Repo)) {
		return "allow", false
	}
	effect, reason := l.judgeAction(ctx, *p, permission.Decision{Effect: "judge"})
	p.Reason = reason
	return effect, true
}

func (l *live) confirmShell(ctx context.Context, p Pending, plan shellPlan, d permission.Decision, effect string) (string, error) {
	if effect == "ask" {
		p.Kind = "permission"
		if out, err := l.ask(ctx, &p); err != nil || out != "" {
			if errors.Is(err, errWords) {
				return "error: " + err.Error(), nil
			}
			return out, err
		}
	}
	now, check, err := l.shellPlan(ctx, p.Dir, plan.mode)
	if err != nil || now != plan || changedBoundary(d, check) || check.Effect == "ask" && effect != "ask" {
		return "error: " + boundaryChanged, nil
	}
	return "", nil
}

func (plan shellPlan) description(expand bool) string {
	switch {
	case plan.missing && (expand || plan.mode == "full"):
		label := plan.dir + "를 만들고 쓰기 허락"
		if plan.repo {
			label += " · 저장소 전체 " + plan.root
		}
		return label
	case expand && plan.repo:
		return "저장소 전체 쓰기 허락 · " + plan.root
	case expand:
		return "바로 아래 새 항목과 그 안에 쓰기 허락 · " + plan.root
	}
	return ""
}
