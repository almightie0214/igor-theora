package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleQuestionInbox(d *consoleData, closed map[string]bool) {
	for _, task := range d.Tasks {
		ref := graph.TaskRef{GoalID: task["goal"].(string), ID: task["id"].(string)}
		questions, _ := task["human_questions"].([]consoleRow)
		if closed[ref.GoalID] || task["status"] == graph.Done || strings.HasPrefix(fmt.Sprint(task["blocked_reason"]), "closed: ") || len(questions) == 0 {
			continue
		}
		// The newest seq makes a new question visible even while an older one is hidden.
		question := questions[len(questions)-1]
		row := consoleRow{
			"kind": "human_question", "goal": ref.GoalID, "task": ref.ID,
			"seq": task["seq"], "question_seq": question["seq"], "at": question["at"],
			"key": fmt.Sprintf("human-question:%v", question["seq"]),
		}
		if chat := question["chat"]; chat != nil {
			row["chat"] = chat
			row["title"] = task["goal_title"]
		} else {
			row["title"] = task["title"]
			row["text"], row["instruction"], row["reason"], row["run"] = question["summary"], question["instruction"], question["reason"], question["run"]
		}
		d.Inbox = append(d.Inbox, row)
	}
}

// Link only questions displayed by the caller: the newest per board/inbox row, or all in one Task detail.
func consoleQuestionLinks(ctx context.Context, s *store.Store, tasks []consoleRow, latestOnly bool) error {
	refs := map[int64]graph.TaskRef{}
	questions := map[int64]consoleRow{}
	for _, task := range tasks {
		rows, _ := task["human_questions"].([]consoleRow)
		if task["status"] == graph.Done || task["closed"] == true || len(rows) == 0 {
			continue
		}
		if latestOnly {
			rows = rows[len(rows)-1:]
		}
		ref := graph.TaskRef{GoalID: task["goal"].(string), ID: task["id"].(string)}
		for _, row := range rows {
			seq := row["seq"].(int64)
			refs[seq], questions[seq] = ref, row
		}
	}
	chats, err := s.TaskQuestionChats(ctx, refs)
	if err != nil {
		return err
	}
	for seq, chat := range chats {
		questions[seq]["chat"] = chat
	}
	return nil
}

const goalRoomDeleteMessage = "이 Goal의 모든 Task가 완료되거나 닫힌 뒤 삭제할 수 있습니다."

func consoleGoalRoomFields(row consoleRow, chat store.DesignChat) {
	if chat.GoalID != "" && chat.GoalRoomUnfinished {
		row["delete_reason"] = lang.Text(lang.Current(), goalRoomDeleteMessage)
	}
}
