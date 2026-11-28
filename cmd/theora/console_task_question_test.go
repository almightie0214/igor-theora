package main

import (
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleQuestionLink(t *testing.T, s *store.Store, ref graph.TaskRef, question int64) int64 {
	chat, _, err := s.CompleteTaskQuestion(t.Context(), ref, question, "", "sandbox", "T-4 · 필요: 선택\n이유: 사람 판단\n추천: 답하기", time.Now())
	designOK(t, err)
	return chat
}

func consoleQuestionLifetime(t *testing.T) {
	for _, end := range []string{"answer", "done", "closed"} {
		t.Run(end, func(t *testing.T) {
			dir, s := projectStore(t)
			ref := seedTask(t, s)
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			first := consoleHumanQuestion(t, s, ref)
			chat := consoleQuestionLink(t, s, ref, first)
			key := consoleInboxOf(t, s, dir)[0]["key"].(string)
			dismissConsoleKeys(t, designFresh(dir, s), key)
			second := consoleHumanQuestion(t, s, ref)
			if next := consoleQuestionLink(t, s, ref, second); next != chat {
				t.Fatal("question created another chat", next, chat)
			}
			rows := consoleInboxOf(t, s, dir)
			if len(rows) != 1 || rows[0]["key"] == key || rows[0]["question_seq"] != float64(second) {
				t.Fatal("new seq did not replace hidden occurrence", rows)
			}
			switch end {
			case "answer":
				for range 2 {
					designStatus(t, projectRequest(designFresh(dir, s), "POST", "/task/tell", "application/x-www-form-urlencoded", "task=G-1%2FT-1&text=answer"), 200, "")
				}
			case "done":
				transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "abc"})
			case "closed":
				transitionTask(t, s, ref, graph.Event{Kind: graph.UserStopped})
				transitionTask(t, s, ref, graph.Event{Kind: graph.Close, Reason: "operator"})
			}
			if rows := consoleInboxOf(t, s, dir); len(rows) != 0 {
				t.Fatal("resolved question link remains", rows)
			}
		})
	}
}

func consoleQuestionUnlinked(t *testing.T) {
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	question := consoleHumanQuestion(t, s, ref)
	rows := consoleInboxOf(t, s, dir)
	if len(rows) != 1 || rows[0]["chat"] != nil || rows[0]["text"] != "choose path" || rows[0]["instruction"] != "select this" || rows[0]["reason"] != "human only" || rows[0]["run"] == nil {
		t.Fatal("missing display room hid the question", rows)
	}
	if consoleQuestionLink(t, s, ref, question) == 0 {
		t.Fatal("link missing")
	}
	rows = consoleInboxOf(t, s, dir)
	if len(rows) != 1 || rows[0]["chat"] == nil || rows[0]["text"] != nil || rows[0]["title"] != "goal" {
		t.Fatal("linked question kept the detail row", rows)
	}
}

func consoleQuestionAnswerStatus(t *testing.T) {
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	first := consoleHumanQuestion(t, s, ref)
	chat := consoleQuestionLink(t, s, ref, first)
	second := consoleHumanQuestion(t, s, ref)
	consoleQuestionLink(t, s, ref, second)
	for _, answered := range []bool{false, true} {
		if answered {
			designStatus(t, projectRequest(designFresh(dir, s), "POST", "/task/tell", "application/x-www-form-urlencoded", "task=G-1%2FT-1&text=confirmed"), 200, "")
		}
		r := httptest.NewRequest("GET", fmt.Sprintf("/api/design/%d", chat), nil)
		value, err, code := consoleDesignDetail(r, s)
		if err != nil || code != 200 {
			t.Fatal(value, code, err)
		}
		rows := value.(consoleRow)["turns"].([]consoleRow)
		if len(rows) != 2 || rows[0]["task_question_seq"] != first || rows[1]["task_question_seq"] != second {
			t.Fatal("question identity changed", rows)
		}
		if (rows[0]["task_answer_input"].(int64) > 0) != answered || rows[1]["task_answer_input"] != int64(0) {
			t.Fatal("tell did not project per-question acceptance", rows)
		}
		if answered {
			want := fmt.Sprintf("Task 답을 입력 %d로 접수했습니다. 실제 구현 반영이나 Task 성공을 뜻하지 않습니다.", rows[0]["task_answer_input"])
			if rows[0]["task_answer_status"] != want {
				t.Fatal("acceptance was not distinguished from application", rows[0])
			}
		}
		if rows[1]["task_answer_status"] != "답 미접수" {
			t.Fatal("unanswered question marked accepted", rows[1])
		}
	}
}

func consoleQuestionDelete(t *testing.T) {
	dir, s := projectStore(t)
	goal, tasks, edges, err := graph.ParseNewGoalSpec([]byte(`{"title":"Goal","spec":"spec","tasks":[
		{"title":"Question","spec":"spec","touches":["t.txt"]},
		{"title":"Other work","spec":"spec","touches":["other.txt"]}
	]}`))
	designOK(t, err)
	created, createdTasks, err := s.RegisterGoal(t.Context(), goal, tasks, edges)
	designOK(t, err)
	ref := graph.TaskRef{GoalID: created.ID, ID: createdTasks[0].ID}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	chat := consoleQuestionLink(t, s, ref, consoleHumanQuestion(t, s, ref))

	t.Run("questioned Task unfinished", func(t *testing.T) {
		checkGoalRoomDelete(t, s, dir, chat, 409)
	})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "abc"})
	t.Run("questioned Task done but another unfinished", func(t *testing.T) {
		checkGoalRoomDelete(t, s, dir, chat, 409)
	})
	_, err = s.CloseGoal(t.Context(), created.ID, "operator", "human")
	designOK(t, err)
	t.Run("all Tasks done or closed", func(t *testing.T) {
		checkGoalRoomDelete(t, s, dir, chat, 200)
	})
}

func checkGoalRoomDelete(t *testing.T, s *store.Store, dir string, chat int64, status int) {
	t.Helper()
	h := designFresh(dir, s)
	detail := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))["chat"].(map[string]any)
	list := designRead(t, h, "/api/design")["chats"].([]any)
	compareEqual(t, len(list), 1)

	response := consolePost(h, "/design/delete", fmt.Sprintf(`{"chat":%d}`, chat))
	designStatus(t, response, status, "")
	var want any
	if status == 409 {
		want = "이 Goal의 모든 Task가 완료되거나 닫힌 뒤 삭제할 수 있습니다."
		var body map[string]any
		decodeProjectJSON(t, response.Body.String(), &body)
		compareEqual(t, body["error"], want)
	}
	compareEqual(t, detail["delete_reason"], want)
	compareEqual(t, list[0].(map[string]any)["delete_reason"], want)
}
