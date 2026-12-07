package taskloop_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func isMemo(r codex.Request) bool {
	return len(r.Items) > 0 && strings.HasPrefix(r.Items[len(r.Items)-1].Text, "작업 메모를")
}

// An implementer whose context fills up keeps working from a memory section:
// a failed memo leaves the harness's own record, a second compaction merges
// large memories, recall brings back what was compacted, and an overflow
// re-asks the window size. A memo refused for every account stops the Task.
func TestImplementerCompaction(t *testing.T) {
	t.Parallel()
	g, o, _ := fixture(t, testdir.New(t))
	o.Orchestrator = &script{turns: []codex.Response{
		reply(spawn("failed memo"), call("wait")),
		reply(spawn("merge memory"), call("wait")),
		reply(spawn("recall work"), call("wait"), propose()),
	}}
	o.Reviewer = &script{turns: []codex.Response{reply(report("done", "pass"))}}
	tokens := 0
	answer := func(input int, items ...codex.Item) codex.Response {
		r := reply(items...)
		r.Usage = codex.Usage{Input: input, Output: 1}
		tokens += input + 1
		return r
	}
	memo := func(plan, discarded, padding string) codex.Response {
		text, _ := json.Marshal(map[string]any{"plan": plan, "discarded": []string{discarded}, "hypothesis": padding, "next": "continue", "keep": []int{}})
		return answer(1, codex.Item{Kind: "message", Role: "assistant", Text: string(text)})
	}
	recallID := func(id string) codex.Item {
		return codex.Item{Kind: "function_call", CallID: "recall", Name: "recall", Arguments: `{"id":` + id + `}`}
	}
	var failed, merging, merged, ordinary, memos []codex.Request
	var found string
	impl := &script{window: 100, shrink: 50}
	impl.answer = func(_ context.Context, r codex.Request) (codex.Response, error) {
		switch {
		case strings.Contains(messages(r), "failed memo"):
			if isMemo(r) {
				return codex.Response{}, &testdir.HTTPError{Status: 503, Body: "memo unavailable", Header: http.Header{"Retry-After": {"0"}}}
			}
			switch failed = append(failed, r); len(failed) {
			case 1:
				return answer(60, write("saved", "ok")), nil
			case 2:
				return answer(81, tool("read", map[string]string{"path": "saved"})), nil
			}
			// Without a memo the memory keeps the harness's record of the work.
			if !strings.Contains(messages(r), "# 작업 기록") || !strings.Contains(messages(r), "saved") || strings.Contains(messages(r), "# 모델 메모") || output(r, "read") != "ok" {
				return codex.Response{}, fmt.Errorf("mechanical memory: %s", messages(r))
			}
			return answer(1, report("done", "kept the record")), nil
		case strings.Contains(messages(r), "merge memory"):
			if isMemo(r) {
				merged = append(merged, r)
				n := len(merged)
				return memo(fmt.Sprintf("merge plan %d", n), fmt.Sprintf("merge-old-%d", n), strings.Repeat("padding ", 400)), nil
			}
			switch merging = append(merging, r); len(merging) {
			case 1, 3:
				return answer(10, write(fmt.Sprint("file", len(merging)), "data")), nil
			case 2, 4:
				return answer(81, tool("read", map[string]string{"path": "base"})), nil
			}
			// Memories past the merge share become one, keeping every discarded
			// approach and only the latest plan.
			text := messages(r)
			if !strings.Contains(text, "merge-old-1") || !strings.Contains(text, "merge-old-2") || !strings.Contains(text, "merge plan 2") || strings.Contains(text, "merge plan 1") {
				return codex.Response{}, fmt.Errorf("merged memory: %.2000s", text)
			}
			return answer(1, report("done", "merged")), nil
		}
		if isMemo(r) {
			memos = append(memos, r)
			return memo(fmt.Sprintf("plan %d", len(memos)), "", ""), nil
		}
		ordinary = append(ordinary, r)
		switch len(ordinary) {
		case 1:
			return answer(10, write("note", "kept-in-transcript")), nil
		case 2:
			return answer(81, tool("read", map[string]string{"path": "base"})), nil
		case 3:
			if err := checkMemory(r, "plan 1", "kept-in-transcript"); err != nil {
				return codex.Response{}, err
			}
			return answer(20, tool("recall", map[string]string{"word": "kept-in-transcript"})), nil
		case 4:
			match := regexp.MustCompile(`#(\d+) `).FindStringSubmatch(output(r, "recall"))
			if match == nil {
				return codex.Response{}, fmt.Errorf("recall search %q", output(r, "recall"))
			}
			found = match[1]
			return answer(20, recallID(found)), nil
		case 5:
			if !strings.Contains(output(r, "recall"), `kept-in-transcript`) {
				return codex.Response{}, fmt.Errorf("recalled item %q", output(r, "recall"))
			}
			return codex.Response{}, codex.ErrContextOverflow
		case 6:
			// The overflow halved the window, so the retry is compacted again.
			if err := checkMemory(r, "plan 2", `"id":`+found); err != nil || len(r.Items) >= len(ordinary[4].Items) {
				return codex.Response{}, fmt.Errorf("retry after overflow: %v", err)
			}
			return answer(10, report("done", "compacted twice")), nil
		}
		return codex.Response{}, fmt.Errorf("extra request %d", len(ordinary))
	}
	o.Implementer = impl
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" || len(memos) != 2 || len(failed) != 3 || len(merging) != 5 {
		t.Fatalf("%+v %v, memos %d, failed memo piece %d, merge piece %d", res, err, len(memos), len(failed), len(merging))
	}
	if out := ordinary[1].Items[len(ordinary[1].Items)-1].Output; !strings.HasPrefix(out, "ok\nusage: input=10/100 compact=12% session=11 cached=0% elapsed=") {
		t.Fatalf("tool output with usage line %q", out)
	}
	db := taskDB(t)
	for query, want := range map[string]int{
		"select count(*) from events where kind='compaction' and role='implementer' and piece_id='p3'":                       2,
		"select count(*) from events where kind='window_refresh' and summary='codex/implementer 100 -> 50'":                  1,
		fmt.Sprintf("select count(*) from tasks where (select sum(json_extract(report,'$.tokens')) from pieces)=%d", tokens): 1,
		"select count(*) from usage where role='implementer' and account='codex' and input+output>0 and piece_id='p3'":       7,
	} {
		var got int
		if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %d, %v", query, got, err)
		}
	}
	checkBlockedMemo(t, g, o)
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
	memory := strings.Contains(messages(r), "# 작업 기록") && strings.Contains(messages(r), "# 모델 메모") && strings.Contains(messages(r), plan)
	if !memory || strings.Contains(string(raw), compacted) {
		return fmt.Errorf("request without a memory section: %s", raw)
	}
	return nil
}
