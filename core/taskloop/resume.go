package taskloop

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/fileio"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

func (r *run) register() error {
	g, db := r.task, r.opts.Store
	workspace := filepath.Base(filepath.Dir(r.work))
	if r.previous == nil {
		return db.StartTask(g.ID, r.dir, r.ref, workspace)
	}
	if !filepath.IsLocal(r.previous.Workspace) || filepath.Base(r.previous.Workspace) != r.previous.Workspace || r.previous.Workspace == "." {
		return errors.New("invalid saved workspace")
	}
	r.oldCleanup = fileio.RemoveAll(filepath.Join(r.opts.Home, "theora-work", r.previous.Workspace))
	var err error
	r.saved, err = db.History(g.ID)
	if err != nil {
		return err
	}
	r.round = r.saved.Round
	reset := r.newDecision("intervention", "harness", "하네스 다시 시작", "reset", "개입 단계를 처음으로 돌려 무진전 반복 횟수를 0으로 초기화함")
	if err = db.ResumeTask(g.ID, workspace, store.Decision(reset)); err != nil {
		return err
	}
	for _, d := range r.saved.Decisions {
		r.decisions = append(r.decisions, gate.Decision(d))
	}
	r.decisions = append(r.decisions, reset)
	r.notifyDecision(reset)
	return nil
}

func (r *run) startRounds() error {
	if r.previous == nil {
		return r.nextRound()
	}
	active, err := r.restoreHistory()
	if err != nil {
		return err
	}
	if r.pendingPass() {
		return nil
	}
	if r.acceptanceStop != "" {
		for _, p := range active {
			report := p.prior
			report.Status, report.Start = "canceled", p.Start
			if err := r.finishPiece(r.ctx, p, &report); err != nil {
				return err
			}
		}
		return nil
	}
	r.coordinator, err = r.checkpoint("", "orchestrator")
	if err != nil {
		return err
	}
	if r.saved.Judged || r.round == 0 {
		if err := r.nextRound(); err != nil {
			return err
		}
	} else if err := r.saveLocked(); err != nil {
		return err
	}
	var ids []string
	for _, p := range active {
		ids = append(ids, p.ID)
	}
	r.notice = fmt.Sprintf("하네스가 다시 시작됐습니다. 작업 영역을 스냅샷 %s로 복원했습니다. 이어 간 조각 %v. 개입 단계를 처음으로 돌렸습니다 (반복 0).", r.current, ids) + r.notice
	for _, p := range active {
		r.workers.Go(func() { r.implement(p) })
	}
	return nil
}

func (r *run) checkpoint(piece, role string) (store.Checkpoint, error) {
	c, err := r.opts.Store.LastSession(r.task.ID, piece, role)
	if err != nil || c.ID == 0 {
		return c, err
	}
	// The row is reserved before the header is written. A process may die
	// there, before the session has sent its first request.
	if !c.Requested {
		return store.Checkpoint{}, nil
	}
	if c.Reason == string(session.ContextFull) || (role == "orchestrator" && (c.Reason == string(session.NoProgress) || c.Reason == "round_handoff")) {
		return store.Checkpoint{Reason: c.Reason}, nil
	}
	return c, nil
}

func (r *run) restoreHistory() ([]*piece, error) {
	var facts struct {
		Verdicts       []roundVerdict
		StopAcceptance string `json:"stop_acceptance"`
	}
	if r.saved.Facts != nil {
		if err := json.Unmarshal(r.saved.Facts, &facts); err != nil {
			return nil, err
		}
	}
	r.verdicts, r.interpretation = facts.Verdicts, r.saved.Interpretation
	for i, h := range r.verdicts {
		tree, err := r.store.TreeID(r.ctx, h.Snapshot)
		if err != nil {
			return nil, err
		}
		r.verdicts[i].tree = tree
	}
	if r.saved.Hashes != nil {
		r.acceptance = &gate.Acceptance{Command: r.saved.Command}
		if err := json.Unmarshal(r.saved.Hashes, &r.acceptance.FileHashes); err != nil {
			return nil, err
		}
		if facts.StopAcceptance != "" && r.previous.Status != "stopped" {
			r.acceptanceStop = facts.StopAcceptance
		}
	}
	return r.restorePieces()
}
