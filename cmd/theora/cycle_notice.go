package main

import (
	"context"
	"fmt"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// choiceNoticeText names the inbox row of one failure choice: retry, split or its fallback.
func choiceNoticeText(code string, n store.FailureChoiceNotice) string {
	switch {
	case n.Fallback:
		return fmt.Sprintf(lang.Text(code, "%s: 나누기 실패 — 다음 모델로 다시 시도한다"), n.TaskTitle)
	case n.Choice == "split":
		return fmt.Sprintf(lang.Text(code, "%s: 재시도도 실패 — %d개 Task로 나눴다"), n.TaskTitle, n.Tasks)
	default:
		return fmt.Sprintf(lang.Text(code, "%s: %s — 다음 모델로 다시 시도한다"), n.TaskTitle, n.Failure)
	}
}

func consoleCycleInbox(ctx context.Context, s *store.Store, d *consoleData) error {
	notices, err := s.FailureChoiceNotices(ctx)
	if err != nil {
		return err
	}
	language := lang.Current()
	for _, n := range notices {
		d.Inbox = append(d.Inbox, consoleRow{
			"kind": "failure_choice", "key": n.Key, "goal": n.GoalID, "task": n.TaskID,
			"seq": n.TaskSeq, "task_title": n.TaskTitle, "text": choiceNoticeText(language, n),
			"run": n.SourceRun, "at": n.At,
		})
	}
	return nil
}

func pushCycleNotices(ctx context.Context, s *store.Store, source consoleProjectSource) ([]pushNotice, error) {
	rows, err := s.FailureChoiceNotices(ctx)
	if err != nil {
		return nil, err
	}
	var notices []pushNotice
	for _, n := range rows {
		notices = append(notices, pushNotice{Key: n.Key, Project: source.ID})
	}
	return notices, nil
}
