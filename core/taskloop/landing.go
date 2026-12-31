package taskloop

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func (r *run) pendingPass() bool {
	n := len(r.verdicts)
	return r.previous != nil && r.previous.SpecNotice == "" && r.saved.Judged && n > 0 && r.verdicts[n-1].Pass && r.verdicts[n-1].Round == r.round
}
func (r *run) drive() (string, error) {
	if r.pendingPass() {
		h := r.verdicts[len(r.verdicts)-1]
		r.current = h.Snapshot
		var err error
		r.landing, err = r.opts.Store.Landing(r.task.ID, fileio.NormalizedPath(r.task.Repo), r.task.Base, r.round)
		if err != nil {
			return "", err
		}
		res := r.proposalLoop(r.ctx, proposal{reason: h.Proposal, conflict: h.CheckConflict}, true)
		if res.err != nil {
			return "", res.err
		}
		switch res.end {
		case "passed", "review_ready", "review_stale", "landing_failed":
			return string(res.end), nil
		case "round_no_progress":
			return "no_progress", nil
		}
		r.notice += "\n" + res.text
	}
	if r.opts.Approval != "" || r.recovering() {
		return "", lang.Errorf("복구할 통과 판정이 없습니다")
	}
	return r.coordinate()
}
func (r *run) proposalLoop(ctx context.Context, p proposal, passed bool) toolResult {
	for {
		if !passed {
			res := r.catchAndJudge(ctx, p)
			if res.end != "passed" || res.err != nil {
				return res
			}
		}

		again, err := r.landLocked(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return output("", ctx.Err())
			}
			r.landingErr = err
			if errors.Is(err, errStale) {
				return toolResult{text: err.Error(), end: "review_stale"}
			}
			if logErr := r.decide("landing", "harness", lang.Say("반영 실패"), "landing_failed "+jsonText(r.landing), err.Error()); logErr != nil {
				return output("", logErr)
			}
			return toolResult{text: err.Error(), end: "landing_failed"}
		}
		if r.ready {
			return toolResult{text: lang.Say("검토 후 반영 또는 폐기"), end: "review_ready"}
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
func (r *run) catchAndJudge(ctx context.Context, p proposal) toolResult {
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
			return output(lang.Say("base 병합 충돌: %s", strings.Join(paths, ", ")), nil)
		}
	}
	if len(r.conflicts) > 0 {
		if err := checkConflictFiles(r.work, r.conflicts); err != nil {
			return reject(lang.Say("base 병합 충돌: %s", err))
		}
	}
	if r.gateConflict {
		data, err := resolvedGate(r.work)
		if err != nil {
			return reject(lang.Say("base 병합 충돌: %s %s", gate.Filename, err))
		}
		r.definition = data
		r.resolvedGate = &data
		r.gateConflict = false
	}
	if len(r.conflicts) > 0 {
		r.conflicts = nil
		if err = r.opts.Store.SaveCheckout(r.task.ID, r.checkoutRecord()); err != nil {
			return output("", err)
		}
	}
	return r.judge(ctx, p)
}

func (r *run) landLocked(ctx context.Context) (again bool, err error) {
	defer r.enterStage(atLanding, 0, "")()
	release, err := r.lockProjectFile(ctx, "landing.lock")
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, release()) }()
	r.skippedHooks = nil
	return r.land(gitops.NoteSkipped(ctx, &r.skippedHooks))
}
func (r *run) saveLanding() error {
	return r.opts.Store.SaveLanding(r.task.ID, fileio.NormalizedPath(r.task.Repo), r.task.Base, r.round, r.landing, nil)
}
func (r *run) land(ctx context.Context) (bool, error) {
	if r.landing.Complete {
		return false, nil
	}
	if r.recovering() {
		if r.landing.Push == "prepared" {
			return false, r.rejectLanding(lang.Errorf("전송 시작 전 중단됨. 다시 시도하세요"))
		}
		t, err := r.recoveryTarget(ctx)
		if err != nil {
			return false, err
		}
		return false, r.recoverLanding(ctx, t)
	}
	if err := r.opts.budget.allowed(); err != nil {
		return false, err
	}
	t, err := r.target(ctx)
	if err != nil {
		return false, err
	}
	return r.landAt(ctx, t)
}
func (r *run) landAt(ctx context.Context, t targetBase) (bool, error) {
	binding := t.binding(r.task.Base)
	if r.landing.Commit != "" && binding.AddressHash != r.landing.Target.AddressHash {
		return false, errDestination
	}
	if r.candidateReview.ID != "" && binding.AddressHash != r.candidateReview.Target.AddressHash {
		return false, errDestination
	}
	if r.opts.Approval != "" && binding != r.candidateReview.Target {
		return false, r.invalidate()
	}
	if r.heads != t.heads || r.candidateReview.Stale && r.candidateReview.Verdict.Round == r.round {
		return true, nil
	}
	var err error
	r.ready, err = r.preflight(ctx, t)
	if err != nil || r.ready || r.landing.Complete {
		return false, err
	}
	return r.publish(ctx, t)
}

func (r *run) recoverLanding(ctx context.Context, t targetBase) error {
	l := r.landing

	if t.origin {
		pushed, err := userAncestor(ctx, r.task.Repo, l.Commit, t.remote)
		if err != nil {
			return err
		}
		if !pushed {
			return lang.Errorf("원격 반영 결과 미확정. 원격 전송 기록에서 미반영을 확인한 경우에만 theora task confirm-unpushed %s %s %s 를 사용하세요", r.task.ID, l.Commit, t.remote)
		}
		r.landing.Push = "pushed"
	}
	if err := r.folder("").recover(ctx); err != nil {
		return err
	}
	done, err := userAncestor(ctx, r.task.Repo, l.Commit, t.local)
	if err != nil {
		return err
	}
	if !done && t.local != l.Target.Local {
		return lang.Errorf("로컬 기준이 바뀌어 갱신을 보류합니다")
	}
	return r.finishLanding(ctx, t, done)
}

func (r *run) rejectLanding(cause error) error {
	r.landing.Push = "rejected"
	r.landing.Worktree = lang.Say("미갱신")
	return errors.Join(cause, r.saveLanding())
}

func (r *run) publish(ctx context.Context, t targetBase) (bool, error) {
	err := r.unmoved(ctx, t)
	if errors.Is(err, errStale) {
		if err = r.rejectLanding(nil); err != nil {
			return false, err
		}
		return r.moved()
	}
	if err == nil {
		err = r.opts.budget.allowed()
	}
	if err != nil {
		return false, r.rejectLanding(err)
	}
	if t.origin {
		if err = r.sendCommit(ctx, t); err != nil {
			if r.landing.Push == "rejected" && errors.Is(err, errStale) {
				return r.moved()
			}
			return false, err
		}
	} else {
		r.landing.Push = "no_origin"
	}
	if err = r.saveLanding(); err != nil {
		return false, err
	}
	return r.finishPublished(ctx, t)
}

// unmoved looks once more, just before the push, at what the push itself does not check: the local base and the address.
// Whether the remote branch moved is for the push to tell, which names the commit that it expects there.
func (r *run) unmoved(ctx context.Context, t targetBase) error {
	local, err := userValue(ctx, r.task.Repo, "rev-parse", "--verify", "refs/heads/"+r.task.Base)
	if err != nil {
		return err
	}
	if t.origin {
		address, _, err := gitops.PushAddress(ctx, r.task.Repo)
		if err != nil {
			return err
		}
		if address != t.address {
			return errDestination
		}
	}
	if local != t.local {
		return errStale
	}
	return nil
}

func (r *run) finishPublished(ctx context.Context, t targetBase) (bool, error) {
	err := r.finishLanding(context.WithoutCancel(ctx), t, false)
	if !t.origin && err != nil && r.landing.Push == "rejected" {
		head, e := userValue(ctx, r.task.Repo, "rev-parse", r.landing.Target.Ref)
		if e == nil && head != t.local {
			return r.moved()
		}
	}
	return false, err
}

func (r *run) moved() (bool, error) {
	if r.opts.Approval != "" {
		return false, r.invalidate()
	}
	return true, nil
}

func (r *run) sendCommit(ctx context.Context, t targetBase) error {
	l := &r.landing
	ok, err := userAncestor(ctx, r.task.Repo, t.remote, l.Commit)
	if err != nil || !ok {
		return r.rejectLanding(lang.Errorf("원격 이력을 보존할 수 없습니다"))
	}
	if err = r.opts.budget.allowed(); err != nil {
		return r.rejectLanding(err)
	}
	l.Push = "sending"
	if err = r.saveLanding(); err != nil {
		return err
	}
	sent, rejected := r.pushOnce(context.WithoutCancel(ctx), t)
	if sent {
		l.Push = "pushed"
		return nil
	}
	if rejected {
		if e := r.rejectLanding(nil); e != nil {
			return e
		}
		after, e := r.target(ctx)
		if e == nil && after.remote != t.remote {
			return errStale
		}
		return lang.Errorf("원격 전송 전 실패했거나 전송이 거절되었습니다. 원인을 해결한 뒤 다시 시도하세요")
	}
	return lang.Errorf("원격 전송 결과 미확정. 다시 실행해 반영 여부를 확인하세요")
}

func (r *run) finishLanding(ctx context.Context, t targetBase, localDone bool) error {
	var err error
	if !localDone && !r.recovering() {
		err = r.opts.budget.allowed()
	}
	if err != nil {
		r.landing.Worktree = lang.Say("상한 도달로 로컬 갱신 보류")
	} else if localDone {
		if r.landing.Worktree == "" {
			r.landing.Worktree = lang.Say("이미 갱신됨")
		}
	} else {
		r.landing.Worktree, err = r.updateLocal(ctx, t.local)
		if err != nil {
			r.landing.Worktree = lang.Say("로컬 갱신 보류: %s", err)
		}
	}
	if _, e := os.Stat(r.folder("").journal()); !errors.Is(e, os.ErrNotExist) {
		return errors.Join(err, e, lang.Errorf("로컬 갱신 일지 복구가 필요합니다"))
	}
	if !t.origin && err != nil {
		return r.rejectLanding(err)
	}
	note := r.landing.Summary()
	if len(r.skippedHooks) > 0 {
		note = lang.Say("%s, 저장소 훅은 돌리지 않음(모델이 고치거나 정했을 수 있는 폴더 %s)", note, strings.Join(r.skippedHooks, ", "))
	}
	if r.recovering() && t.origin {
		note = lang.Say("%s, push는 앞서 멈춘 실행이 해서 그때 훅을 돌렸는지는 모름", note)
	}
	if recordErr := r.landed(note, lang.Say("반영 단계별 처리 결과")); recordErr != nil {
		return errors.Join(err, recordErr)
	}
	if t.origin {
		return nil
	}
	return err
}

// landed writes down that the Task is over.
func (r *run) landed(note, reason string) error {
	complete := r.landing
	complete.Complete = true
	r.mu.Lock()
	defer r.mu.Unlock()
	situation := lang.Say("반영됨")
	if complete.Push == store.Unchanged {
		situation = lang.Say("Task 끝남")
	}
	d := r.newDecision("landing", "harness", situation, note, reason)
	if err := r.opts.Store.SaveLanding(r.task.ID, fileio.NormalizedPath(r.task.Repo), r.task.Base, r.round, complete, new(store.Decision(d))); err != nil {
		return err
	}
	r.landing = complete
	r.decisions = append(r.decisions, d)
	r.notifyDecision(d)
	return nil
}

func (r *run) makeLanding(ctx context.Context, a approval) error {
	oid := r.landing.Commit
	if oid == "" || r.landing.Target != a.Target {
		var err error
		oid, err = r.store.Land(ctx, a.Tree, "Theora: "+r.task.ID, r.ident, a.Parents...)
		if err != nil {
			return err
		}
	}
	if err := r.verifyCommit(ctx, a, oid); err != nil {
		return err
	}
	if err := r.opts.budget.allowed(); err != nil {
		return err
	}
	r.landing = store.Landing{Target: a.Target, Commit: oid, Push: "prepared"}
	if err := r.saveLanding(); err != nil {
		return err
	}
	if _, err := userGit(ctx, r.task.Repo, nil, nil, "fetch", "--quiet", gitops.UploadPack(r.git.exe), "--no-write-fetch-head", "--no-tags", "--no-recurse-submodules", "--", r.exportDir(), oid); err != nil {
		return r.rejectLanding(err)
	}
	return nil
}

func (r *run) recovering() bool { return r.previous != nil && r.previous.Pending }
