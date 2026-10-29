package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleQuestionInbox(ctx context.Context, s *store.Store, d *consoleData, closed map[string]bool) error {
	for _, task := range d.Tasks {
		ref := graph.TaskRef{GoalID: task["goal"].(string), ID: task["id"].(string)}
		questions, _ := task["human_questions"].([]consoleRow)
		if closed[ref.GoalID] || task["status"] == graph.Done || strings.HasPrefix(fmt.Sprint(task["blocked_reason"]), "closed: ") || len(questions) == 0 {
			continue
		}
		// The newest seq makes a new question visible even while an older one is hidden.
		question := questions[len(questions)-1]
		chat, err := s.TaskQuestionChatID(ctx, ref.GoalID, ref.ID, question["seq"].(int64))
		if err != nil {
			return err
		}
		row := consoleRow{
			"kind": "human_question", "goal": ref.GoalID, "task": ref.ID,
			"seq": task["seq"], "question_seq": question["seq"], "at": question["at"],
			"key": fmt.Sprintf("human-question:%v", question["seq"]),
		}
		if chat != 0 {
			row["chat"] = chat
			row["title"] = fmt.Sprintf(lang.Text(lang.Current(), "답 필요: T-%v"), task["seq"])
		} else {
			row["title"] = task["title"]
			row["text"], row["instruction"], row["reason"], row["run"] = question["summary"], question["instruction"], question["reason"], question["run"]
		}
		d.Inbox = append(d.Inbox, row)
	}
	return nil
}

func consoleTaskChatFields(ctx context.Context, s *store.Store, row consoleRow, chat store.DesignChat) error {
	if chat.TaskGoalID == "" || chat.TaskID == "" {
		return nil
	}
	task, err := s.Task(ctx, graph.TaskRef{GoalID: chat.TaskGoalID, ID: chat.TaskID})
	if err != nil {
		return err
	}
	if task.Status != graph.Done && !(task.Status == graph.Blocked && strings.HasPrefix(task.BlockedReason, "closed: ")) {
		row["delete_reason"] = lang.Text(lang.Current(), "Task가 완료되거나 닫힌 뒤 삭제할 수 있습니다.")
	}
	return nil
}
