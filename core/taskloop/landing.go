package taskloop

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/store"
)

func (r *run) pendingPass() bool {
	n := len(r.verdicts)
	return r.previous != nil && r.previous.SpecNotice == "" && r.saved.Judged && n > 0 && r.verdicts[n-1].Pass && r.verdicts[n-1].Round == r.round
}
func (r *run) drive() (string, error) {
	if r.pendingPass() {
		if err := r.awaitBaseline(r.ctx); err != nil {
			return "", err
		}
		h := r.verdicts[len(r.verdicts)-1]
		r.current = h.Snapshot
		var err error
		r.landing, err = r.opts.Store.Landing(r.task.ID, fileio.NormalizedPath(r.task.Repo), r.task.Base, r.round)
		if err != nil {
			return "", err
		}
		res := r.proposalLoop(r.ctx, h.Proposal, true)
		if res.err != nil {
			return "", res.err
		}
		switch res.end {
		case "passed", "landing_failed":
			return string(res.end), nil
		case "round_no_progress":
			return "no_progress", nil
		}
		r.notice += "\n" + res.text
	}
	return r.coordinate()
}
func (r *run) proposalLoop(ctx context.Context, reason string, passed bool) toolResult {
	for {
		if !passed {
			res := r.catchAndJudge(ctx, reason)
			if res.end != "passed" || res.err != nil {
				return res
			}
		}
		if err := r.opts.Store.TaskStatus(r.task.ID, "landing"); err != nil {
			return output("", err)
		}
		again, err := r.landLocked(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return output("", ctx.Err())
			}
			r.landingErr = err
			if logErr := r.decide("landing", "harness", "착륙 실패", "landing_failed "+jsonText(r.landing), r.withBaselineNote(err.Error())); logErr != nil {
				return output("", logErr)
			}
			return toolResult{text: err.Error(), end: "landing_failed"}
		}
		if !again {
			return toolResult{text: jsonText(r.landing), end: "passed"}
		}
		if err = r.opts.Store.TaskStatus(r.task.ID, "running"); err != nil {
			return output("", err)
		}
		if err = r.nextRound(); err != nil {
			return output("", err)
		}
		passed = false
		r.landing = store.Landing{}
	}
}
func (r *run) catchAndJudge(ctx context.Context, reason string) toolResult {
	t, err := r.target(ctx)
	if err != nil {
		return output("", err)
	}
	if t.heads != r.heads {
		paths, err := r.catchUp(ctx, t.heads)
		if err != nil {
			return output("", err)
		}
		if len(paths) > 0 {
			return output("base 병합 충돌: "+strings.Join(paths, ", "), nil)
		}
	}
	if len(r.conflicts) > 0 {
		if err := checkConflictFiles(r.work, r.conflicts); err != nil {
			return reject("base 병합 충돌: " + err.Error())
		}
		// Conflicts can clear on the same base while its checks are running.
		// Join before changing the pinned checkout, as catchUp does on a new base.
		if err := r.awaitBaseline(ctx); err != nil {
			return output("", err)
		}
		if r.gateConflict {
			data, err := resolvedGate(r.work)
			if err != nil {
				return reject("base 병합 충돌: " + gate.Filename + " " + err.Error())
			}
			r.definition = data
			r.resolvedGate = &data
			r.gateConflict = false
		}
		r.conflicts = nil
		err = r.opts.Store.SaveCheckout(r.task.ID, r.checkoutRecord(), nil)
		if err != nil {
			return output("", err)
		}
	}
	r.startBaseline()
	return r.judge(ctx, reason)
}
func (r *run) landLocked(ctx context.Context) (again bool, err error) {
	defer r.enterStage("착륙", 0, "")()
	key, err := ProjectKey(r.task.Repo)
	if err != nil {
		return false, err
	}
	path := filepath.Join(r.opts.Home, "projects", key, "landing.lock")
	for {
		release, ok, err := fileio.TryLockFile(path)
		if err != nil {
			return false, err
		}
		if ok {
			again, err := r.land(ctx)
			return again, errors.Join(err, release())
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}
func (r *run) saveLanding() error {
	return r.opts.Store.SaveLanding(r.task.ID, fileio.NormalizedPath(r.task.Repo), r.task.Base, r.round, r.landing, nil)
}
func (r *run) land(ctx context.Context) (bool, error) {
	t, err := r.target(ctx)
	if err != nil {
		return false, err
	}
	if err = r.recoverLocal(ctx); err != nil {
		return false, err
	}
	if r.landing.Complete {
		return false, nil
	}
	pushed, localDone, err := r.landedAt(ctx, t)
	if err != nil {
		return false, err
	}
	if !pushed && !localDone && t.heads != r.heads {
		return true, nil
	}
	if r.landing.Commit == "" {
		if err = r.makeLanding(ctx); err != nil {
			return false, err
		}
	}
	retry, err := r.pushLanding(ctx, t, pushed)
	if retry || err != nil {
		return retry, err
	}
	return r.finishAtBase(ctx, t, localDone)
}

func (r *run) finishAtBase(ctx context.Context, t targetBase, localDone bool) (bool, error) {
	err := r.finishLanding(ctx, t, localDone)
	if err != nil && !t.origin && ctx.Err() == nil {
		latest, readErr := r.git.value(ctx, r.task.Repo, "rev-parse", "--verify", "refs/heads/"+r.task.Base)
		if readErr == nil && latest != t.local {
			return true, nil
		}
	}
	return false, err
}
func (r *run) landedAt(ctx context.Context, t targetBase) (pushed, localDone bool, err error) {
	pushed = r.landing.Push == "pushed"

	if r.landing.Commit != "" {
		localDone, err = r.git.ancestor(ctx, r.task.Repo, r.landing.Commit, t.local)
		if err != nil {
			return false, false, err
		}
		if t.remote != "" && !pushed {
			pushed, err = r.git.ancestor(ctx, r.task.Repo, r.landing.Commit, t.remote)
			if err != nil {
				return false, false, err
			}
		}
	}
	return pushed, localDone, nil
}
func (r *run) pushLanding(ctx context.Context, t targetBase, pushed bool) (bool, error) {
	if t.origin && !pushed {
		out, err := userGit(ctx, r.task.Repo, nil, nil, "-c", "remote.origin.mirror=false", "push", "--porcelain", "--no-follow-tags", "--recurse-submodules=no", "origin", r.landing.Commit+":refs/heads/"+r.task.Base)
		if err != nil {
			if r.pushRace(ctx, t, string(out)) {
				return true, nil
			}
			r.landing.Worktree = "push 실패로 미갱신"
			r.landing.Push = err.Error()
			return false, errors.Join(err, r.saveLanding())
		}
	}
	if t.origin {
		r.landing.Push = "pushed"
	} else {
		r.landing.Push = "no_origin"
	}
	if err := r.saveLanding(); err != nil {
		return false, err
	}
	return false, nil
}

// A concurrent receive after advertisement is reported as a remote ref
// transaction failure. Confirm that the remote actually moved before retrying.
func (r *run) pushRace(ctx context.Context, before targetBase, porcelain string) bool {
	for line := range strings.SplitSeq(porcelain, "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 3 || fields[0] != "!" {
			continue
		}
		switch strings.TrimSpace(fields[2]) {
		case "[rejected] (non-fast-forward)", "[rejected] (fetch first)":
			return true
		case "[remote rejected] (failed to update ref)", "[remote rejected] (incorrect old value provided)":
			after, err := r.target(ctx)
			return err == nil && after.remote != "" && after.remote != before.remote
		}
	}
	return false
}
func (r *run) finishLanding(ctx context.Context, t targetBase, localDone bool) error {
	var err error
	if localDone {
		if r.landing.Worktree == "" {
			r.landing.Worktree = "이미 갱신됨"
		}
	} else {
		r.landing.Worktree, err = r.updateLocal(ctx, t.local)
		if err != nil {
			r.landing.Worktree = "로컬 갱신 보류: " + err.Error()
		}
	}
	r.landing.Complete = t.origin || err == nil
	note := r.landing.Summary()
	r.mu.Lock()
	defer r.mu.Unlock()
	d := r.newDecision("landing", "harness", "착륙", note, r.withBaselineNote("착륙 단계별 처리 결과"))
	if recordErr := r.opts.Store.SaveLanding(r.task.ID, fileio.NormalizedPath(r.task.Repo), r.task.Base, r.round, r.landing, new(store.Decision(d))); recordErr != nil {
		return errors.Join(err, recordErr)
	}
	r.decisions = append(r.decisions, d)
	r.notifyDecision(d)
	if t.origin {
		return nil
	}
	return err
}

func (r *run) makeLanding(ctx context.Context) error {
	parents := r.heads.parents()
	if r.generated {
		parents = []string{r.parent}
	}
	oid, err := r.store.Land(ctx, r.current, r.task.Repo, r.parent, "Theora: "+r.task.ID, parents...)
	if err != nil {
		return err
	}
	r.landing.Commit = oid
	return r.saveLanding()
}
