package main

import (
	"context"
	"fmt"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// choiceNoticeText names the inbox row of one failure choice: retry, split, its fallback, or a stopped Goal review.
func choiceNoticeText(code string, n store.FailureChoiceNotice) string {
	switch {
	case n.Fallback && n.Keep:
		return fmt.Sprintf(lang.Text(code, "%s: 나누기 실패 — 같은 모델로 새로 시도한다"), n.TaskTitle)
	case n.Fallback:
		return fmt.Sprintf(lang.Text(code, "%s: 나누기 실패 — 다음 모델로 다시 시도한다"), n.TaskTitle)
	case n.Choice == "split":
		return fmt.Sprintf(lang.Text(code, "%s: 재시도도 실패 — %d개 Task로 나눴다"), n.TaskTitle, n.Tasks)
	case n.Choice == "goal_review_stopped":
		return fmt.Sprintf(lang.Text(code, "%s: %s 반복 — Goal 리뷰를 멈췄다(run %d), start로 다시 시작"), n.TaskTitle, n.Failure, n.SourceRun)
	case n.Keep:
		return fmt.Sprintf(lang.Text(code, "%s: %s — 같은 모델로 새로 시도한다"), n.TaskTitle, n.Failure)
	default:
		return fmt.Sprintf(lang.Text(code, "%s: %s — 다음 모델로 다시 시도한다"), n.TaskTitle, n.Failure)
	}
}

func consoleCycleInbox(ctx context.Context, s *store.Store, d *consoleData) error {
	notices, err := s.OpenFailureChoiceNotices(ctx)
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
	rows, err := s.OpenFailureChoiceNotices(ctx)
	if err != nil {
		return nil, err
	}
	var notices []pushNotice
	for _, n := range rows {
		notices = append(notices, pushNotice{Key: n.Key, Project: source.ID})
	}
	return notices, nil
}
