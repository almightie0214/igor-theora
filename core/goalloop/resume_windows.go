package goalloop

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

func (r *run) register() error {
	g, db := r.goal, r.opts.Store
	workspace := filepath.Base(filepath.Dir(r.work))
	if r.previous == nil {
		return db.StartGoal(g.ID, normalizedPath(g.Repo), g.Base, r.dir, r.ref, workspace, g)
	}
	if !filepath.IsLocal(r.previous.Workspace) || filepath.Base(r.previous.Workspace) != r.previous.Workspace || r.previous.Workspace == "." {
		return errors.New("invalid saved workspace")
	}
	r.oldCleanup = os.RemoveAll(filepath.Join(r.opts.Home, "theora-work", r.previous.Workspace))
	var err error
	r.saved, err = db.History(g.ID)
	if err != nil {
		return err
	}
	r.wheel = r.saved.Wheel
	reset := r.newDecision("harness", "하네스 다시 시작", "reset", "개입 단계를 처음으로 돌려 무진전 반복 횟수를 0으로 초기화함")
	diffs, err := specChanges(r.previous.Spec, g)
	if err != nil {
		return err
	}
	r.notice = r.previous.SpecNotice
	var change *store.Decision
	if diffs != "" {
		change = new(store.Decision(r.newDecision("harness", "Goal 명세 변경", diffs, "새 명세를 적용하고 인수 테스트 고정을 풀었음")))
		r.notice += "\n" + change.Choice + "\n" + change.Reason
	}
	if err = db.ResumeGoal(g.ID, normalizedPath(g.Repo), g.Base, workspace, r.notice, g, store.Decision(reset), change); err != nil {
		return err
	}
	for _, d := range r.saved.Decisions {
		r.decisions = append(r.decisions, gate.Decision(d))
	}
	r.decisions = append(r.decisions, reset)
	r.notifyDecision(reset)
	if change != nil {
		r.saved.Hashes = nil
		r.decisions = append(r.decisions, gate.Decision(*change))
		r.notifyDecision(gate.Decision(*change))
	}
	return nil
}

func specChanges(old json.RawMessage, g Goal) (string, error) {
	var before, after map[string]json.RawMessage
	if err := json.Unmarshal(old, &before); err != nil {
		return "", err
	}
	if err := json.Unmarshal([]byte(jsonText(g)), &after); err != nil {
		return "", err
	}
	var changes []string
	for _, field := range slices.Sorted(maps.Keys(after)) {
		if !bytes.Equal(before[field], after[field]) {
			changes = append(changes, fmt.Sprintf("%s: %s → %s", field, before[field], after[field]))
		}
	}
	return strings.Join(changes, "\n"), nil
}

func (r *run) startWheels() error {
	if r.previous == nil {
		return r.nextWheel()
	}
	active, err := r.restoreHistory()
	if err != nil {
		return err
	}
	if r.pendingPass() {
		return nil
	}
	r.coordinator, err = r.checkpoint("", "orchestrator")
	if err != nil {
		return err
	}
	if r.saved.Judged || r.wheel == 0 {
		if err := r.nextWheel(); err != nil {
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
	c, err := r.opts.Store.LastSession(r.goal.ID, piece, role)
	if err != nil || c.ID == 0 {
		return c, err
	}
	// The row is reserved before the header is written. A process may die
	// there, before the session has sent its first request.
	if !c.Requested {
		return store.Checkpoint{}, nil
	}
	if c.Reason == string(session.ContextFull) || (role == "orchestrator" && (c.Reason == string(session.NoProgress) || c.Reason == "wheel_handoff")) {
		return store.Checkpoint{Reason: c.Reason}, nil
	}
	return c, nil
}

func (r *run) restoreHistory() ([]*piece, error) {
	var facts struct {
		Verdicts []wheelVerdict
		Pieces   []*piece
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
	}
	return r.restorePieces(facts.Pieces)
}
