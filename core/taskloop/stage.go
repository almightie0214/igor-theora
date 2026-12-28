package taskloop

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

// stage is what a Task does now: the name that is stored, which the screen puts in the language of the person,
// and what the log of the run calls it.
type stage struct {
	name  string
	label error
}

var (
	atDefinition  = stage{"definition", lang.Errorf("검사 정의 확인")}
	atWorkspace   = stage{"workspace", lang.Errorf("작업 환경 준비")}
	atPieces      = stage{"pieces", lang.Errorf("조각 진행")}
	atPieceReview = stage{"piece_review", lang.Errorf("조각 리뷰")}
	atCauses      = stage{"causes", lang.Errorf("원인 확인")}
	atReview      = stage{"review", lang.Errorf("최종 리뷰")}
	atChecks      = stage{"checks", lang.Errorf("검사")}
	atCatchUp     = stage{"catch_up", lang.Errorf("따라잡기")}
	atLanding     = stage{"landing", lang.Errorf("착륙")}
)

type activeStage struct {
	store.TaskStage
	label string
}

type taskStages struct {
	mu     sync.Mutex
	active []*activeStage
}

// Removing an older stage cannot replace the visible stage or bring an
// already finished background check back later.
func (r *run) enterStage(at stage, sessionID int64, check string) func() {
	stages := &r.stages
	stages.mu.Lock()
	entered := &activeStage{store.TaskStage{Name: at.name, Started: time.Now(), SessionID: sessionID, Check: check}, at.label.Error()}
	publish := func(current *activeStage) {
		var stored *store.TaskStage
		if current != nil {
			stored = &current.TaskStage
		}
		if err := r.opts.Store.SetTaskStage(r.task.ID, stored); err != nil {
			r.abort(err)
			return
		}
		if current == nil {
			return
		}
		line := time.Now().Format("15:04:05") + " " + current.label
		if current.Check != "" {
			line += " " + strings.Join(strings.Fields(current.Check), " ")
		}
		if current.SessionID != 0 {
			line += fmt.Sprintf(" %d", current.SessionID)
		}
		fmt.Fprintln(r.opts.Progress, line)
	}
	stages.active = append(stages.active, entered)
	publish(entered)
	stages.mu.Unlock()
	return func() {
		stages.mu.Lock()
		defer stages.mu.Unlock()
		i := slices.Index(stages.active, entered)
		stages.active = slices.Delete(stages.active, i, i+1)
		if i == len(stages.active) {
			var previous *activeStage
			if i > 0 {
				previous = stages.active[i-1]
			}
			publish(previous)
		}
	}
}

// sessionStage is the stage a session makes, and none for a piece at work: the orchestrator that waits for it has one.
func sessionStage(s session.Session, piece string) stage {
	switch {
	case s.Role == "orchestrator":
		return atPieces
	case s.Role != "reviewer":
		return stage{}
	case piece == "":
		return atReview
	case s.Tools.CauseFindings != nil:
		return atCauses
	}
	return atPieceReview
}
