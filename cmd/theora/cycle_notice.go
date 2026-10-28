package main

import (
	"context"
	"fmt"
	"net/url"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func cycleNoticeText() (string, string) {
	language := lang.Current()
	return lang.Text(language, "모델 첫 순환"), lang.Text(language, "구현 모델을 처음으로 한 바퀴 돌았습니다. 새 대화로 작업을 이어 갔습니다.")
}

func consoleCycleInbox(ctx context.Context, s *store.Store, d *consoleData) error {
	notices, err := s.ModelCycleNotices(ctx)
	if err != nil {
		return err
	}
	title, text := cycleNoticeText()
	for _, n := range notices {
		d.Inbox = append(d.Inbox, consoleRow{
			"kind": "model_cycle", "key": n.Key, "goal": n.GoalID, "task": n.TaskID,
			"seq": n.TaskSeq, "task_title": n.TaskTitle, "title": title, "text": text,
			"run": n.SourceRun, "at": n.At,
		})
	}
	return nil
}

func pushCycleNotices(ctx context.Context, s *store.Store, source consoleProjectSource) ([]pushNotice, error) {
	rows, err := s.ModelCycleNotices(ctx)
	if err != nil {
		return nil, err
	}
	title, text := cycleNoticeText()
	var notices []pushNotice
	for _, n := range rows {
		link := fmt.Sprintf("/task/%s/%s?source=%s&run=%d", n.GoalID, n.TaskID, url.QueryEscape(source.ID), n.SourceRun)
		notices = append(notices, pushNotice{Key: n.Key, Project: source.ID,
			Title: title, Body: fmt.Sprintf("T-%d | %s · %s", n.TaskSeq, n.TaskTitle, text), URL: link})
	}
	return notices, nil
}
