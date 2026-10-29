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
	chats, err := s.DesignChats(ctx)
	if err != nil {
		return err
	}
	links := map[[2]string]int64{}
	for _, chat := range chats {
		if chat.TaskGoalID != "" && chat.TaskID != "" {
			links[[2]string{chat.TaskGoalID, chat.TaskID}] = chat.ID
		}
	}
	for _, task := range d.Tasks {
		ref := graph.TaskRef{GoalID: task["goal"].(string), ID: task["id"].(string)}
		chat := links[[2]string{ref.GoalID, ref.ID}]
		questions, _ := task["human_questions"].([]consoleRow)
		if closed[ref.GoalID] || task["status"] == graph.Done || strings.HasPrefix(task["blocked_reason"].(string), "closed: ") || chat == 0 || len(questions) == 0 {
			continue
		}
		// The newest seq makes a new question visible even while an older one is hidden.
		question := questions[len(questions)-1]
		d.Inbox = append(d.Inbox, consoleRow{
			"kind": "human_question", "goal": ref.GoalID, "task": ref.ID,
			"seq": task["seq"], "chat": chat, "question_seq": question["seq"],
			"title": fmt.Sprintf(lang.Text(lang.Current(), "답 필요: T-%v"), task["seq"]),
			"at":    question["at"], "key": fmt.Sprintf("human-question:%v", question["seq"]),
		})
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
