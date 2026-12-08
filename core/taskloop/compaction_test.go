package taskloop_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func isMemo(r codex.Request) bool {
	return len(r.Items) > 0 && strings.HasPrefix(r.Items[len(r.Items)-1].Text, "작업 메모를")
}

// An implementer outlives several compactions, including a failed prefetch
// and an overflow. Its coordinator's instructions can change between turns.
func TestImplementerCompaction(t *testing.T) {
	t.Parallel()
	g, o, _ := fixture(t, testdir.New(t))
	coord := &script{turns: []codex.Response{
		reply(spawn("failed memo"), call("wait")),
		reply(spawn("follow instructions"), call("wait")),
	}}
	for _, instruction := range coordinatorInstructions {
		coord.turns = append(coord.turns, reply(call("answer", "piece", "p2", "text", instruction), call("wait")))
	}
	coord.turns = append(coord.turns, reply(spawn("recall work"), call("wait"), propose()))
	o.Orchestrator = coord
	o.Reviewer = &script{turns: []codex.Response{reply(reviewPass())}}
	c := &compactionPieces{}
	impl := &script{window: 100, shrink: 50}
	impl.answer = func(_ context.Context, r codex.Request) (codex.Response, error) {
		switch {
		case strings.Contains(messages(r), "failed memo"):
			return c.answerFailedMemo(r)
		case strings.Contains(messages(r), "follow instructions"):
			return c.answerInstructions(r)
		}
		return c.answerRecallWork(r)
	}
	o.Implementer = impl
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" || len(c.memos) != 2 || len(c.failed) != 4 {
		t.Fatalf("%+v %v, memos %d, failed memo piece %d", res, err, len(c.memos), len(c.failed))
	}
	c.checkInstructionHistory(t, res.Dir)
	if !strings.Contains(messages(c.failed[1]), nudgeText) {
		t.Fatal("missing nudge after a reply without tool calls")
	}
	compacted := messages(c.failed[3])
	if strings.Contains(compacted, nudgeText) || strings.Contains(compacted, "harness 유효") {
		t.Fatal("compaction retained the nudge as an instruction", compacted)
	}
	if out := c.ordinary[1].Items[len(c.ordinary[1].Items)-1].Output; !strings.HasPrefix(out, "ok\nusage: input=10/100 compact=12% session=11 cached=0% elapsed=") {
		t.Fatalf("tool output with usage line %q", out)
	}
	db := taskDB(t)
	for query, want := range map[string]int{
		"select count(*) from events where kind='compaction' and role='implementer' and piece_id='p3'":                                2,
		"select count(*) from events where kind='window_refresh' and summary='codex/implementer 100 -> 50'":                           1,
		fmt.Sprintf("select count(*) from tasks where (select sum(json_extract(report,'$.tokens')) from pieces)=%d", c.tokens.Load()): 1,
		"select count(*) from usage where role='implementer' and account='codex' and input+output>0 and piece_id='p3'":                7,
	} {
		var got int
		if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %d, %v", query, got, err)
		}
	}
	checkBlockedMemo(t, g, o)
}

const nudgeText = "사용할 수 있는 도구로 작업을 이어가세요."

// The same words count as an instruction when the coordinator sends them as an answer.
var coordinatorInstructions = []string{"Close the old ticket.", "Cancel the red build.", "Name the output alpha.", "error: Use beta  exactly.\nKeep both spaces.", nudgeText}

type compactionPieces struct {
	tokens                                               atomic.Int64
	failed, ordinary, memos, following, instructionMemos []codex.Request
	found                                                string
	active                                               int
}

func (c *compactionPieces) answer(input int, items ...codex.Item) codex.Response {
	r := reply(items...)
	r.Usage = codex.Usage{Input: input, Output: 1}
	c.tokens.Add(int64(input + 1))
	return r
}

func memoItem(plan string, updates []map[string]any) codex.Item {
	if updates == nil {
		updates = []map[string]any{}
	}
	text, _ := json.Marshal(map[string]any{"plan": plan, "remaining": []string{"run checks"}, "findings": []string{"check output encoding"}, "blockers": []string{}, "discarded": []string{"skip slow probe"}, "decisions": []string{"retain encoding"}, "title": "progress", "decision": "output selected", "history": "long-form evidence for " + plan, "instructions": updates})
	return codex.Item{Kind: "message", Role: "assistant", Text: string(text)}
}

func recallID(id string) codex.Item {
	return codex.Item{Kind: "function_call", CallID: "recall", Name: "recall", Arguments: `{"id":` + id + `}`}
}

func (c *compactionPieces) answerFailedMemo(r codex.Request) (codex.Response, error) {
	if isMemo(r) {
		return codex.Response{}, &testdir.HTTPError{Status: 503, Body: "memo unavailable", Header: http.Header{"Retry-After": {"0"}}}
	}
	switch c.failed = append(c.failed, r); len(c.failed) {
	case 1:
		return c.answer(10), nil
	case 2:
		return c.answer(60, write("saved", "ok")), nil
	case 3:
		return c.answer(81, tool("read", map[string]string{"path": "saved"})), nil
	}
	if !strings.Contains(messages(r), "# 경위 파일") || output(r, "read") != "ok" {
		return codex.Response{}, fmt.Errorf("mechanical memory: %s", messages(r))
	}
	return c.answer(1, report("done", "kept the record")), nil
}

func (c *compactionPieces) answerInstructions(r codex.Request) (codex.Response, error) {
	if isMemo(r) {
		c.instructionMemos = append(c.instructionMemos, r)
		if len(c.instructionMemos) == 1 {
			var ids [4]int
			_, raw, ok := strings.Cut(r.Items[len(r.Items)-1].Text, "지시 번호: [")
			if !ok {
				return codex.Response{}, errors.New("memo lacks instruction numbers")
			}
			if _, err := fmt.Sscanf(raw, "%d %d %d %d]", &ids[0], &ids[1], &ids[2], &ids[3]); err != nil {
				return codex.Response{}, err
			}
			c.active = ids[3]
			return c.answer(1, memoItem("first compact plan", []map[string]any{
				{"id": ids[0], "status": "끝남"}, {"id": ids[1], "status": "취소"}, {"id": ids[2], "status": "바뀜", "replacement": ids[3]}, {"id": ids[3], "status": "유효"},
			})), nil
		}
		if len(c.instructionMemos) == 3 {
			return c.answer(1, codex.Item{Kind: "message", Role: "assistant", Text: `{"history":"missing work memo"}`}), nil
		}
		return c.answer(1, memoItem("second compact plan", []map[string]any{{"id": c.active, "status": "끝남"}})), nil
	}
	c.following = append(c.following, r)
	switch n := len(c.following); n {
	case 1, 2, 3, 4, 5:
		input := 10
		if n == 4 {
			input = 65
		} // Prefetch before the fifth answer arrives.
		if n == 5 {
			input = 81
		}
		return c.answer(input, call("ask", "question", fmt.Sprintf("instruction %d?", n))), nil
	case 6:
		section := regexp.MustCompile(`recall\(section=(\d+)\)`).FindStringSubmatch(messages(r))
		if section == nil {
			return codex.Response{}, fmt.Errorf("missing section in %s", messages(r))
		}
		id, err := strconv.Atoi(section[1])
		if err != nil {
			return codex.Response{}, err
		}
		return c.answer(10, tool("recall", map[string]int{"section": id})), nil
	case 7:
		return c.answer(81, call("read", "path", "base")), nil
	case 8:
		return c.answer(81, call("read", "path", "base")), nil
	case 9:
		return c.answer(1, report("done", "instructions followed")), nil
	default:
		return codex.Response{}, fmt.Errorf("unexpected ordinary request %d", n)
	}
}

func (c *compactionPieces) checkInstructionHistory(t *testing.T, dir string) {
	t.Helper()
	if len(c.instructionMemos) != 3 || len(c.following) != 9 {
		t.Fatal(len(c.instructionMemos), len(c.following))
	}
	checkMemoPrefix(t, c.instructionMemos[0], c.following[4])
	memory := messages(c.following[5])
	for _, want := range []string{"# 작업 메모", "# 지시 장부", "# 경위 파일", "first compact plan", "check output encoding", "끝남", "취소", "바뀜", "유효", coordinatorInstructions[3], coordinatorInstructions[4]} {
		if !strings.Contains(memory, want) {
			t.Fatalf("missing %q in %s", want, memory)
		}
	}
	recalled := output(c.following[6], "recall")
	for _, retired := range coordinatorInstructions[:3] {
		if strings.Contains(memory, retired) || !strings.Contains(recalled, retired) {
			t.Fatalf("retired instruction %q: live=%s history=%s", retired, memory, recalled)
		}
	}
	last := messages(c.following[7])
	if !strings.Contains(last, "second compact plan") || strings.Contains(last, "first compact plan") || strings.Contains(last, coordinatorInstructions[3]) || !strings.Contains(last, coordinatorInstructions[4]) {
		t.Fatal("old memory or wrong active instruction", last)
	}
	if !strings.Contains(messages(c.following[8]), "second compact plan") {
		t.Fatal("partial memo erased the last complete plan")
	}
	checkHistoryFile(t, dir, last, coordinatorInstructions[0], "long-form evidence for second compact plan")
	checkHistoryFile(t, dir, messages(c.failed[3]), "saved", nudgeText)
}

func checkMemoPrefix(t *testing.T, first, ordinary codex.Request) {
	t.Helper()
	if first.RunID != ordinary.RunID || !reflect.DeepEqual(first.Items[:len(first.Items)-1], ordinary.Items) || !reflect.DeepEqual(first.Tools, ordinary.Tools) || first.Instructions != ordinary.Instructions {
		t.Fatal("prefetch lost the ordinary request prefix")
	}
}

func checkHistoryFile(t *testing.T, dir, memory string, expected ...string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.history.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		if !strings.Contains(memory, path) {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range expected {
			if !strings.Contains(string(data), want) {
				t.Fatalf("missing %q in %s", want, path)
			}
		}
		return
	}
	t.Fatal("history path was not in the work memo", files, memory)
}

func (c *compactionPieces) answerRecallWork(r codex.Request) (codex.Response, error) {
	if isMemo(r) {
		c.memos = append(c.memos, r)
		return c.answer(1, memoItem(fmt.Sprintf("plan %d", len(c.memos)), nil)), nil
	}
	c.ordinary = append(c.ordinary, r)
	switch len(c.ordinary) {
	case 1:
		return c.answer(10, write("note", "kept-in-transcript")), nil
	case 2:
		return c.answer(81, tool("read", map[string]string{"path": "base"})), nil
	case 3:
		if err := checkMemory(r, "plan 1", "kept-in-transcript"); err != nil {
			return codex.Response{}, err
		}
		return c.answer(20, tool("recall", map[string]string{"word": "kept-in-transcript"})), nil
	case 4:
		match := regexp.MustCompile(`#(\d+) `).FindStringSubmatch(output(r, "recall"))
		if match == nil {
			return codex.Response{}, fmt.Errorf("recall search %q", output(r, "recall"))
		}
		c.found = match[1]
		return c.answer(20, recallID(c.found)), nil
	case 5:
		if !strings.Contains(output(r, "recall"), `kept-in-transcript`) {
			return codex.Response{}, fmt.Errorf("recalled item %q", output(r, "recall"))
		}
		return codex.Response{}, codex.ErrContextOverflow
	case 6:
		if err := checkMemory(r, "plan 2", `"id":`+c.found); err != nil {
			return codex.Response{}, fmt.Errorf("retry after overflow: %v", err)
		}
		return c.answer(10, report("done", "compacted twice")), nil
	}
	return codex.Response{}, fmt.Errorf("extra request %d", len(c.ordinary))
}

// A memo request every account refuses ends the Task as all_blocked, even
// while the ordinary request is still waiting.
func checkBlockedMemo(t *testing.T, g taskloop.Task, o options) {
	t.Helper()
	g.ID = ""
	addTask(t, &g, o)
	o.Orchestrator = &script{turns: []codex.Response{reply(spawn("blocked memo"), call("wait"))}}
	// The provider kept the window of 50 it learned in the first Task, so 35
	// tokens start a memo ahead of the 40-token limit.
	o.Implementer = &script{window: 50, answer: func(ctx context.Context, r codex.Request) (codex.Response, error) {
		switch {
		case isMemo(r):
			return codex.Response{}, &testdir.HTTPError{Status: 401, Body: `{"error":{"message":"key revoked"}}`}
		case output(r, "read") == "":
			r := reply(tool("read", map[string]string{"path": "base"}))
			r.Usage.Input = 35
			return r, nil
		}
		select {
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		case <-time.After(time.Minute):
			return codex.Response{}, errors.New("blocked memo did not stop the session")
		}
	}}
	res, err := run(t.Context(), g.ID, o)
	if err == nil || res.Reason != "all_blocked" || !strings.Contains(res.Detail, "API key rejected") {
		t.Fatalf("%+v %v", res, err)
	}
}

// checkMemory finds the compacted turns summarized in a memory section and
// their text gone from the request itself.
func checkMemory(r codex.Request, plan, compacted string) error {
	raw, err := json.Marshal(r.Items)
	if err != nil {
		return err
	}
	memory := strings.Contains(messages(r), "# 작업 메모") && strings.Contains(messages(r), "# 경위 파일") && strings.Contains(messages(r), plan)
	if !memory || strings.Contains(string(raw), compacted) {
		return fmt.Errorf("request without a memory section: %s", raw)
	}
	return nil
}
