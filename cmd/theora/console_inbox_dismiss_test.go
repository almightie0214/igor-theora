package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleInboxDismiss(t *testing.T) {
	t.Parallel()
	t.Run("hide", consoleDismissHide)
	t.Run("same-stop", consoleDismissSameStop)
	t.Run("new-stop", consoleDismissNewStop)
	t.Run("prune", consoleDismissPrune)
	t.Run("invalid", consoleDismissInvalid)
	t.Run("engine-key", func(t *testing.T) {
		if key := consoleInboxKey(consoleRow{"kind": "engine_stopped", "key": "engine-stopped:A"}, "A"); key != "engine-stopped:A" {
			t.Fatal(key)
		}
	})
	t.Run("concurrent", consoleDismissConcurrent)
	t.Run("batch", consoleDismissBatch)
	t.Run("write-error", consoleDismissWriteError)
}

func newConsoleDismiss(t *testing.T) (string, *store.Store, graph.TaskRef, http.Handler, consoleRow) {
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	consoleNeedsInput(t, s, ref, "Which?", 1)
	finishConsoleMaestro(t, s, "t", `{"action":"escalate","to":"human","reason":"Human choice"}`)
	finishConsoleMaestro(t, s, "t", `{"action":"reply","text":"Waiting for human"}`)
	rows := consoleInboxOf(t, s, dir)
	if len(rows) != 1 || len(rows[0]["key"].(string)) != 16 {
		t.Fatalf("inbox: %+v", rows)
	}
	return dir, s, ref, uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1"), rows[0]
}

func dismissConsoleKeys(t *testing.T, h http.Handler, keys ...string) {
	data, err := json.Marshal(consoleRow{"keys": keys})
	if err != nil {
		t.Fatal(err)
	}
	if out := consolePost(h, "/inbox/dismiss", string(data)); out.Code != 200 {
		t.Fatalf("dismiss: %d %s", out.Code, out.Body.String())
	}
}

func checkConsoleDismissFile(t *testing.T, dir string, want []string) {
	data, err := os.ReadFile(consoleInboxPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	if err := json.Unmarshal(data, &keys); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("dismissed %v, want %v", keys, want)
	}
}

func consoleDismissHide(t *testing.T) {
	dir, s, ref, h, row := newConsoleDismiss(t)
	key := row["key"].(string)
	dismissConsoleKeys(t, h, key)
	if rows := consoleInboxOf(t, s, dir); len(rows) != 0 {
		t.Fatal(rows)
	}
	checkConsoleDismissFile(t, dir, []string{key})
	dismissConsoleKeys(t, h, key, "unknown")
	checkConsoleDismissFile(t, dir, []string{key})
	// A fresh handler sees the durable hide, without changing the blocked Task.
	h = uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	out := httptest.NewRecorder()
	h.ServeHTTP(out, httptest.NewRequest("GET", "http://localhost:1234/api/snapshot", nil))
	var d consoleData
	if err := json.Unmarshal(out.Body.Bytes(), &d); err != nil || out.Code != 200 || len(d.Inbox) != 0 {
		t.Fatal(out.Code, out.Body.String(), err)
	}
	task, err := s.Task(context.Background(), ref)
	if err != nil || task.Status != graph.Blocked || task.BlockedReason != "needs_input: Which?" {
		t.Fatal(task, err)
	}
}

func consoleDismissSameStop(t *testing.T) {
	dir, s, _, h, row := newConsoleDismiss(t)
	key := row["key"].(string)
	dismissConsoleKeys(t, h, key)
	for _, failure := range []graph.Failure{"", graph.ProviderUnavailable} {
		id, err := s.StartRun(context.Background(), store.Run{GoalID: "g", TaskID: "t", Attempt: 1, Round: 1, Stage: "maestro", StartedAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		status := "succeeded"
		if failure != "" {
			status = "failed"
		}
		if err := s.FinishRun(context.Background(), id, status, failure, `{}`, store.Usage{}, time.Now()); err != nil {
			t.Fatal(err)
		}
		if rows := consoleInboxOf(t, s, dir); len(rows) != 0 {
			t.Fatal(rows)
		}
	}
	// Use an unkeyed row, so this assertion exercises the hash, not key passthrough.
	delete(row, "key")
	before := consoleInboxKey(row, int64(1))
	row["at"] = "a later edit"
	if after := consoleInboxKey(row, int64(1)); after != before {
		t.Fatalf("edit changed key: %s -> %s", before, after)
	}
}

func consoleDismissNewStop(t *testing.T) {
	dir, s, ref, h, row := newConsoleDismiss(t)
	key := row["key"].(string)
	dismissConsoleKeys(t, h, key)
	if err := s.Answer(context.Background(), ref, "use text", "human"); err != nil {
		t.Fatal(err)
	}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	consoleFailRun(t, s, "t", "implement", 2, graph.NeedsInput)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "Which?", MaxAttempts: 1})
	finishConsoleMaestro(t, s, "t", `{"action":"escalate","to":"human","reason":"Human choice"}`)
	finishConsoleMaestro(t, s, "t", `{"action":"reply","text":"Waiting for human"}`)
	rows := consoleInboxOf(t, s, dir)
	if len(rows) != 1 || rows[0]["key"] == key || rows[0]["text"] != row["text"] {
		t.Fatalf("new stop: %+v, old: %+v", rows, row)
	}
}

func consoleDismissPrune(t *testing.T) {
	dir, s, _, h, row := newConsoleDismiss(t)
	key := row["key"].(string)
	dismissConsoleKeys(t, h, key)
	if err := os.WriteFile(consoleInboxPath(dir), []byte(`["stale"]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if rows := consoleInboxOf(t, s, dir); len(rows) != 1 || rows[0]["key"] != key {
		t.Fatal(rows)
	}
	dismissConsoleKeys(t, h, key)
	checkConsoleDismissFile(t, dir, []string{key})
}

func consoleDismissInvalid(t *testing.T) {
	dir, s, _, h, row := newConsoleDismiss(t)
	for _, body := range []string{`{"keys":[]}`, `{"keys":["x"],"extra":1}`} {
		if out := consolePost(h, "/inbox/dismiss", body); out.Code != 400 {
			t.Fatal(out.Code, out.Body.String())
		}
	}
	dismissConsoleKeys(t, h, row["key"].(string))
	if err := os.WriteFile(consoleInboxPath(dir), []byte(`{`), 0o600); err != nil {
		t.Fatal(err)
	}
	out := httptest.NewRecorder()
	h.ServeHTTP(out, httptest.NewRequest("GET", "http://localhost:1234/api/snapshot", nil))
	var d consoleData
	if err := json.Unmarshal(out.Body.Bytes(), &d); err != nil || out.Code != 200 || len(d.Inbox) != 1 || d.Inbox[0]["key"] != row["key"] {
		t.Fatal(out.Code, out.Body.String(), err)
	}
	dismissConsoleKeys(t, h, row["key"].(string))
	if rows := consoleInboxOf(t, s, dir); len(rows) != 0 {
		t.Fatal(rows)
	}
}

func consoleDismissConcurrent(t *testing.T) {
	dir, s, _, h, row := newConsoleDismiss(t)
	body := fmt.Sprintf(`{"keys":[%q]}`, row["key"])
	codes := make(chan int, 8)
	for i := 0; i < 8; i++ {
		go func(offset int) {
			code := 200
			for j := 0; j < 20; j++ {
				out := httptest.NewRecorder()
				if (offset+j)%2 == 0 {
					h.ServeHTTP(out, httptest.NewRequest("GET", "http://localhost:1234/api/snapshot", nil))
				} else {
					out = consolePost(h, "/inbox/dismiss", body)
				}
				if out.Code != 200 {
					code = out.Code
				}
			}
			codes <- code
		}(i)
	}
	for i := 0; i < 8; i++ {
		if code := <-codes; code != 200 {
			t.Errorf("concurrent status: %d", code)
		}
	}
	if rows := consoleInboxOf(t, s, dir); len(rows) != 0 {
		t.Fatal(rows)
	}
	checkConsoleDismissFile(t, dir, []string{row["key"].(string)})
}

func consoleDismissBatch(t *testing.T) {
	dir, s, _, h, _ := newConsoleDismiss(t)
	finishConsoleMaestro(t, s, "t", `{"action":"escalate","reason":"Human choice"}`)
	rows := consoleInboxOf(t, s, dir)
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	keys := []string{rows[0]["key"].(string), rows[1]["key"].(string)}
	dismissConsoleKeys(t, h, keys[0], keys[1], keys[0], "unknown")
	checkConsoleDismissFile(t, dir, keys)
	if rows := consoleInboxOf(t, s, dir); len(rows) != 0 {
		t.Fatal(rows)
	}
}

func consoleDismissWriteError(t *testing.T) {
	dir, s, _, h, row := newConsoleDismiss(t)
	// A directory at the temporary filename makes persistence fail on all platforms.
	if err := os.MkdirAll(consoleInboxPath(dir)+".tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	out := consolePost(h, "/inbox/dismiss", fmt.Sprintf(`{"keys":[%q]}`, row["key"]))
	if out.Code != 500 {
		t.Fatal(out.Code, out.Body.String())
	}
	if rows := consoleInboxOf(t, s, dir); len(rows) != 1 {
		t.Fatal(rows)
	}
}

func TestConsoleInboxKey(t *testing.T) {
	t.Parallel()
	row := consoleRow{"kind": "needs_input", "goal": "g", "task": "t", "text": "Which?"}
	key := consoleInboxKey(row, int64(1))
	if len(key) != 16 || consoleInboxKey(row, int64(1)) != key || consoleInboxKey(row, int64(2)) == key {
		t.Fatal("occurrence keys", key)
	}
	row["text"] = "Another question?"
	if consoleInboxKey(row, int64(1)) == key {
		t.Fatal("text must distinguish keys")
	}
}

func TestConsoleInboxDismissAssets(t *testing.T) {
	t.Parallel()
	css := mustConsoleAsset(t, "console.css")
	requireConsoleText(t, css,
		".inbox-item{display:grid;gap:8px;width:100%;text-align:left;",
		".inbox-row{display:grid;grid-template-columns:minmax(0,1fr) auto;",
		".inbox-dismiss.icon-btn.icon-btn{width:24px;min-width:24px;height:24px;min-height:24px;")
	if strings.Contains(css, ".inbox-item{display:grid;gap:2px;") {
		t.Fatal("inbox cards still center their content")
	}
	js := mustConsoleAsset(t, "console.js")
	paint := consoleTextSection(t, js, "function paintInbox", "\nfunction ")
	requireConsoleSequence(t, paint,
		"const items=d.inbox.map(n=>{",
		`data-action="inbox-dismiss" data-key="${V.esc(d.inbox[i].key)}" aria-label="알림 지우기"`,
		`data-action="inbox-dismiss-all">${V.icons.checkcheck}모두 읽음</button>`,
		":V.empty('볼 것이 없습니다')")
	send := consoleTextSection(t, js, "async function sendAction", "\ndocument.addEventListener('click'")
	requireConsoleText(t, send,
		"post('/inbox/dismiss',{keys:[button.dataset.key]})",
		"post('/inbox/dismiss',{keys:state.snapshot.inbox.map(n=>n.key)})")
}
