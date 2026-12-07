package taskloop_test

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func isMemo(r codex.Request) bool {
	return len(r.Items) > 0 && strings.HasPrefix(r.Items[len(r.Items)-1].Text, "작업 메모를")
}

// An implementer whose context fills up keeps working from a memory section;
// recall brings back what was compacted, and an overflow re-asks the window size.
func TestImplementerCompaction(t *testing.T) {
	g, o, _ := fixture(t, testdir.New(t))
	o.Orchestrator = &script{turns: []codex.Response{pieceCycle()}}
	o.Reviewer = &script{turns: []codex.Response{reply(report("done", "pass"))}}
	tokens := 0
	answer := func(input int, items ...codex.Item) codex.Response {
		r := reply(items...)
		r.Provider, r.Model, r.Account = "sample-provider", "sample-model", "sample-account"
		r.Usage = codex.Usage{Input: input, Output: 1}
		tokens += input + 1
		return r
	}
	recallID := func(id string) codex.Item {
		return codex.Item{Kind: "function_call", CallID: "recall", Name: "recall", Arguments: `{"id":` + id + `}`}
	}
	var ordinary, memos []codex.Request
	var found string
	impl := &script{window: 100, shrink: 50}
	impl.answer = func(_ context.Context, r codex.Request) (codex.Response, error) {
		if isMemo(r) {
			memos = append(memos, r)
			return answer(1, codex.Item{Kind: "message", Role: "assistant", Text: fmt.Sprintf(`{"plan":"plan %d","discarded":[],"next":"continue","keep":[]}`, len(memos))}), nil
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
			return codex.Response{Status: "failed", ErrorCode: "context_length_exceeded", Provider: "sample-provider", Model: "sample-model"}, nil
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
	res, err := taskloop.Run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" || len(memos) != 2 {
		t.Fatalf("%+v %v, memos %d", res, err, len(memos))
	}
	if out := ordinary[1].Items[len(ordinary[1].Items)-1].Output; !strings.HasPrefix(out, "ok\nusage: input=10/100 compact=12% session=11 cached=0% elapsed=") {
		t.Fatalf("tool output with usage line %q", out)
	}
	db := taskDB(t)
	for query, want := range map[string]int{
		"select count(*) from events where kind='compaction' and role='implementer'":                                            2,
		"select count(*) from events where kind='window_refresh' and summary='sample-provider/sample-model 100 -> 50'":          1,
		fmt.Sprintf("select count(*) from pieces where id='p1' and json_extract(report,'$.tokens')=%d", tokens):                 1,
		"select count(*) from usage where role='implementer' and account='sample-account' and input+output>0 and piece_id='p1'": 7,
	} {
		var got int
		if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %d, %v", query, got, err)
		}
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
