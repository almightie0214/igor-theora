package conversation

import (
	"cmp"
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
	agent           string // the agent CLI that runs the command itself
	repo, missing   bool
	reading         bool // nothing may be written
	unasked         bool // so it runs with neither a ruling nor the person's leave
}

// bare says that the command runs in no sandbox.
func (p shellPlan) bare() bool { return p.mode == "full" && !p.reading }

// free says that no sandbox of Theora's holds the command.
func (p shellPlan) free() bool { return p.bare() || p.agent != "" }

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

// placeOf is where the permission rules look at what a conversation does.
func placeOf(c store.Conversation) permission.Place {
	return permission.Place{Project: c.Project, Folder: c.Folder}
}

func inside(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && filepath.IsLocal(rel)
}

func (l *live) shellPlan(ctx context.Context, asked Pending, mode string) (shellPlan, permission.Decision, error) {
	d, err := l.decision(Pending{Action: "write", Target: asked.Dir}, mode)
	if err != nil {
		return shellPlan{}, d, err
	}
	if d.Effect == "deny" || d.Path == "" {
		return shellPlan{}, d, lang.Errorf("작업 폴더 쓰기 거부: %s", asked.Dir)
	}
	p := shellPlan{dir: d.Path, mode: mode, agent: cmp.Or(asked.agent.Name, asked.agent.ID)}
	parent, err := existingDirectory(p.dir)
	if err != nil {
		return p, d, err
	}
	p.missing = parent != p.dir
	if !p.free() {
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

// letRead lets a command run that the judge finds to change nothing, whose reason goes on the card otherwise. One that
// nobody could tell of runs where nothing can be written, unless an agent runs it in a shell of its own. So does each while
// the conversation only reads.
func (l *live) letRead(ctx context.Context, p *Pending) bool {
	if _, err := os.Stat(p.Dir); err != nil || p.writes {
		return false
	}
	r := l.judgeAction(ctx, *p, permission.Decision{Effect: "read_only"})
	l.step.ruled(r)
	p.why = r.Reason
	unjudged, only := r.Model == "" && p.agent.ID == "", l.under.only != nil
	if r.Effect != "allow" && !unjudged {
		return false
	}
	l.step.Unjudged = unjudged
	l.exec.plan = shellPlan{mode: l.under.mode, dir: p.Dir, reading: only || unjudged, unasked: unjudged && !only}
	return true
}

// writeScope is where the command may write, and whether that is more than what the conversation can write to already.
func (l *live) writeScope(plan shellPlan) (writeScope, bool) {
	if plan.free() {
		return writeScope{}, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.exec.scope.expand(plan) // Calls run one at a time, so this is what the command runs with.
}

func (l *live) permitShell(ctx context.Context, p Pending) (string, error) {
	mode := l.under.mode
	plan, d, unplanned := l.shellPlan(ctx, p, mode)
	var kept *store.Allowance
	scope, expand := l.writeScope(plan)
	if unplanned == nil {
		p.Request = p.shellRequest(plan, scope)
		var err error
		if kept, err = l.kept(l.c, p); err != nil {
			return "", err
		}
	}
	if mode == "default" && kept == nil && l.letRead(ctx, &p) {
		return "", nil
	}
	if unplanned != nil {
		return "error: " + unplanned.Error(), nil
	}
	added := plan.description(expand)
	p.Scope = scope.shown(plan.root, added)
	l.reach(ctx, &p, plan, scope)
	effect, judged := l.shellEffect(ctx, &p, plan, d, kept, expand, added)
	if effect == "deny" {
		l.judgeDenials++
		l.judgeChanged = true
		return l.step.blocked("error: "+lang.Say("도구 호출 막힘: 셸 — %s", p.why), nil)
	}
	if plan.root != "" {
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

// reach tells what a command may change, and what of that is backed up.
func (l *live) reach(ctx context.Context, p *Pending, plan shellPlan, scope writeScope) {
	p.free, p.creates = plan.free(), plan.root != "" && !plan.repo
	// Nothing that was there changes in a sandbox, unless it may write to the repository of the project or around it.
	p.whole = !p.free && !slices.ContainsFunc(scope.Write, func(root string) bool { return inside(root, folderOf(l.c)) })
	if !p.whole {
		p.whole, _ = l.wholeCheckout(ctx, l.c.Folder) // What cannot be told is not promised.
	}
	p.at = l.placesOf(*p, plan, scope, p.whole)
}

func (l *live) shellEffect(ctx context.Context, p *Pending, plan shellPlan, d permission.Decision, kept *store.Allowance, expand bool, added string) (string, bool) {
	if kept != nil && !d.Fixed {
		return "allow", false
	}
	if d.Effect == "ask" {
		if d.Reason != nil {
			p.why = d.Reason
		}
		return "ask", false
	}
	if plan.mode == "auto" && !plan.free() && d.Effect == "allow" && (!expand || inside(l.c.Folder, plan.root) || plan.repo && inside(plan.root, l.c.Folder)) {
		return "allow", false
	}
	judged := *p
	judged.Scope = added
	r := l.review(p.Request, func() judge.Ruling { return l.judgeAction(ctx, judged, permission.Decision{Effect: "judge"}) })
	p.why = r.Reason
	p.still = r.Still
	if r.Effect == "deny" {
		l.step.Scope = p.Scope
	}
	return r.Effect, true
}

// confirmShell asks the person when it is theirs to say. An answer took time, so what the command may write is read again
// after it. Then that is kept, right before the command runs.
func (l *live) confirmShell(ctx context.Context, p Pending, plan shellPlan, d permission.Decision, effect string, judged bool) (string, error) {
	if effect != "ask" && !judged {
		return l.keepFirst(ctx, p)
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
	now, check, err := l.shellPlan(ctx, p, l.under.mode)
	if err != nil || now != plan || changedBoundary(d, check) || check.Effect == "ask" && effect != "ask" {
		return "error: " + errBoundaryChanged.Error(), nil
	}
	return l.keepFirst(ctx, p)
}

// shown is what the card says of it: the place a yes adds, and the others the conversation can write to already.
func (s writeScope) shown(root, added string) string {
	others := slices.DeleteFunc(s.paths(), func(v string) bool { return v == root })
	if len(others) == 0 {
		return added
	}
	also := lang.Say("함께 쓸 수 있는 곳 %s", strings.Join(others, ", "))
	if added == "" {
		return also
	}
	return added + " · " + also
}

func (plan shellPlan) description(expand bool) string {
	switch {
	case plan.agent != "":
		return lang.Say("%s 자체 셸에서 실행 · Theora가 쓰기 범위를 막지 않음", plan.agent)
	case plan.missing && (expand || plan.free()):
		label := lang.Say("%s를 만들고 쓰기 허락", plan.dir)
		if plan.repo {
			label += " · " + lang.Say("저장소 전체 %s", plan.root)
		}
		return label
	case expand && plan.repo:
		return lang.Say("저장소 전체 쓰기 허락 · %s", plan.root)
	case expand:
		return lang.Say("바로 아래 새 항목과 그 안에 쓰기 허락 · %s", plan.root)
	}
	return ""
}
