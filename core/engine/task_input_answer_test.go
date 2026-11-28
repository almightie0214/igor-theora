package engine

import (
	"fmt"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func checkAnsweredInputRequest(t *testing.T, f *fixture, req codex.Request) {
	inputs, err := f.db.TaskInputHistory(f.ctx, ref(f.task("T-1")))
	if err != nil {
		t.Error(err)
		return
	}
	var id int64
	for _, input := range inputs {
		if input.Kind == "human_answer" && strings.HasSuffix(input.Body, "\nHuman answer:\n큐 답 원문") {
			id = input.ID
			break
		}
	}
	if id == 0 {
		t.Error("저장 답 입력 신원 없음")
		return
	}
	prefix := fmt.Sprintf("# Task input %d (human_answer)\n\n", id)
	count := 0
	for _, item := range req.Items {
		if item.Kind != "message" || item.Role != "user" {
			continue
		}
		if strings.HasPrefix(item.Text, prefix) {
			count++
			if answer := answeredInputBody(t, strings.TrimPrefix(item.Text, prefix)); answer != "큐 답 원문" {
				t.Errorf("Task 답: %q", answer)
			}
		} else if strings.Contains(item.Text, "큐 답 원문") {
			t.Errorf("큐 밖 user packet/feedback의 저장 답 재주입: %s", item.Text)
		}
	}
	if count != 1 {
		t.Errorf("입력 %d user message 개수=%d", id, count)
	}
}

func answeredInputBody(t *testing.T, body string) string {
	source, answer, ok := strings.Cut(body, "\nHuman answer:\n")
	if !ok || !strings.HasPrefix(source, "Human question ") || !strings.Contains(source, "사람 판단") || !strings.Contains(source, "Answer source input ") {
		t.Errorf("저장 질문/답 출처 누락: %s", body)
	}
	return answer
}
