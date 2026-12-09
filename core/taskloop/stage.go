package taskloop

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

type taskStages struct {
	mu     sync.Mutex
	active []*store.TaskStage
}

// Removing an older stage cannot replace the visible stage or bring an
// already finished background check back later.
func (r *run) enterStage(name string, sessionID int64, check string) func() {
	stages := &r.stages
	stages.mu.Lock()
	stage := &store.TaskStage{Name: name, Started: time.Now(), SessionID: sessionID, Check: check}
	publish := func(current *store.TaskStage) {
		if err := r.opts.Store.SetTaskStage(r.task.ID, current); err != nil {
			r.abort(err)
			return
		}
		if current == nil {
			return
		}
		line := time.Now().Format("15:04:05") + " " + current.Name
		if current.Check != "" {
			line += " " + strings.Join(strings.Fields(current.Check), " ")
		}
		if current.SessionID != 0 {
			line += fmt.Sprintf(" %d", current.SessionID)
		}
		fmt.Fprintln(r.opts.Progress, line)
	}
	stages.active = append(stages.active, stage)
	publish(stage)
	stages.mu.Unlock()
	return func() {
		stages.mu.Lock()
		defer stages.mu.Unlock()
		i := slices.Index(stages.active, stage)
		stages.active = slices.Delete(stages.active, i, i+1)
		if i == len(stages.active) {
			var previous *store.TaskStage
			if i > 0 {
				previous = stages.active[i-1]
			}
			publish(previous)
		}
	}
}

func sessionStage(s session.Session, piece string) string {
	switch s.Role {
	case "gate-init":
		return "검사 정의 생성"
	case "orchestrator":
		return "조각 진행"
	case "reviewer":
		if piece == "" {
			return "최종 리뷰"
		}
		if s.Tools.CauseFindings != nil {
			return "원인 확인"
		}
		return "조각 리뷰"
	}
	return ""
}
