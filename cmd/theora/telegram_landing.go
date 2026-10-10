package main

import (
	"context"
	"fmt"

	"github.com/almightie0214/igor-theora/core/store"
)

func telegramLandingNotice(ctx context.Context, s *store.Store, run store.Run, branch string) (telegramNotice, bool, error) {
	view, steps, err := landingRunView(ctx, s, run)
	if err != nil {
		return telegramNotice{}, false, err
	}
	if run.Status == "interrupted" {
		return telegramNotice{}, false, nil
	}
	goal, err := s.Goal(ctx, run.GoalID)
	if err != nil {
		return telegramNotice{}, false, err
	}
	if view.PR == 0 {
		view.PR = goal.PR
	}
	label := fmt.Sprintf("G-%d | %s", goal.Seq, goal.Title)
	if view.PR > 0 {
		label += fmt.Sprintf(" PR #%d", view.PR)
	}
	key := fmt.Sprintf("land:%d", run.ID)
	var text string
	if run.Status == "running" {
		if !releaseListed(steps, "gate") {
			return telegramNotice{}, false, nil
		}
		key = fmt.Sprintf("land-start:%d", run.ID)
		text = fmt.Sprintf("🚀 착륙 시작 %s\ngoal/%s → %s\n진행은 콘솔 Goal 카드에 보입니다", label, goal.ID, branch)
	} else {
		switch {
		case run.Failure != "":
			text = "⚠️ 착륙 실패 " + label + " " + string(run.Failure)
		case view.MergedCommit != "":
			text = fmt.Sprintf("✅ %s %s에 착륙 (%s)", label, branch, telegramReleaseCommit(view.MergedCommit))
		case view.FixLimit:
			text = "⛔ " + label + " 수정 한도(3) 도달 — 사람 확인 필요"
		case view.AddedTask != "":
			text = "🔧 " + label + " — Task " + goal.ID + "/" + view.AddedTask + " 등록, 끝나면 다시 착륙"
		case view.Needs != "":
			text = "🔧 " + label + " — " + view.Needs + " Task 필요"
		default:
			text = "⚠️ 착륙 실패 " + label + " " + run.Status
		}
	}
	if view.URL != "" {
		text += "\n" + view.URL
	}
	return telegramNotice{key: key, text: text}, true, nil
}
