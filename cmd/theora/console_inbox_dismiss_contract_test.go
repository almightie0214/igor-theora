package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

func caseConsoleInboxDismiss(t *testing.T) {
	testHome(t)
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
	t.Run("no-config", func(t *testing.T) {
		dir, _, _, h, row := newConsoleDismiss(t)
		if err := os.Remove(settingsFileIn("theora.json")); err != nil {
			t.Fatal(err)
		}
		dismissConsoleKeys(t, h, row["key"].(string))
		checkConsoleDismissFile(t, dir, []string{row["key"].(string)})
	})
	t.Run("large-body", func(t *testing.T) {
		dir, _, _, h, _ := newConsoleDismiss(t)
		keys := make([]string, 4000)
		for i := range keys {
			keys[i] = fmt.Sprintf("%016x", i)
		}
		dismissConsoleKeys(t, h, keys...)
		checkConsoleDismissFile(t, dir, keys)
	})
	t.Run("write-error", consoleDismissWriteError)
}

func consoleDismissProject(t *testing.T) {
	testHome(t)
	a, sa := executionTestProject(t)
	b, sb := executionTestProject(t)
	home := filepath.Join(a, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b, Name: "Beta"}})
	consoleReadyDesign(t, sa)
	consoleReadyDesign(t, sb)
	rowsA, rowsB := consoleInboxOf(t, sa, a), consoleInboxOf(t, sb, b)
	if len(rowsA) != 1 || len(rowsB) != 1 || rowsA[0]["key"] != rowsB[0]["key"] {
		t.Fatal("expected colliding inbox keys", rowsA, rowsB)
	}
	key := rowsB[0]["key"].(string)
	sources := consoleProjectSources(a).Sources
	h := designFresh(a, sa)
	out := projectRequest(h, "POST", "/inbox/dismiss?project="+sources[1].ID, "application/json", fmt.Sprintf(`{"keys":[%q]}`, key))
	designStatus(t, out, 200, `"dismissed":1`)
	checkConsoleDismissFile(t, b, []string{key})
	if _, err := os.Stat(consoleInboxPath(a)); !os.IsNotExist(err) {
		t.Fatal("dismiss wrote the console project's key file", err)
	}
	if got := consoleInboxOf(t, sa, a); len(got) != 1 || got[0]["key"] != key {
		t.Fatal("dismiss hid another project's identical key", got)
	}
	if got := consoleInboxOf(t, sb, b); len(got) != 0 {
		t.Fatal("dismiss did not hide target key", got)
	}
	for _, s := range []*store.Store{sa, sb} {
		ready, err := s.DesignReady(t.Context())
		if err != nil || len(ready) != 1 {
			t.Fatal("dismiss changed readiness", ready, err)
		}
	}
	events := openScreen(t, screenSignals(t.Context(), a), a, "?project="+sources[0].ID+","+sources[1].ID)
	base := nextScreen(t, events)
	rows := base.data["sources"].([]any)
	if len(rows) != 2 {
		t.Fatal(base)
	}
	for i, value := range rows {
		row := value.(map[string]any)
		inbox := row["snapshot"].(map[string]any)["inbox"].([]any)
		if row["project"] != sources[i].ID || len(inbox) != 1-i {
			t.Fatal("dismiss not isolated in screen base", row)
		}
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

func consoleDismissBatch(t *testing.T) {
	testHome(t)
	dir, s, _, h, _ := newConsoleDismiss(t)
	finishConsoleMaestro(t, s, "t", `{"action":"escalate","reason":"Human choice"}`)
	rows := consoleInboxOf(t, s, dir)
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	keys := []string{rows[0]["key"].(string), rows[1]["key"].(string)}
	dismissConsoleKeys(t, h, keys[0], keys[1], keys[0], "unknown")
	checkConsoleDismissFile(t, dir, append(keys, "unknown"))
	if rows := consoleInboxOf(t, s, dir); len(rows) != 0 {
		t.Fatal(rows)
	}
}

func consoleDismissConcurrent(t *testing.T) {
	testHome(t)
	dir, s, _, h, row := newConsoleDismiss(t)
	codes := make(chan int, 8)
	for i := 0; i < 8; i++ {
		go func(offset int) {
			code := 200
			for j := 0; j < 20; j++ {
				out := httptest.NewRecorder()
				if (offset+j)%2 == 0 {
					h.ServeHTTP(out, httptest.NewRequest("GET", "http://localhost:1234/api/snapshot", nil))
				} else {
					out = consolePost(h, "/inbox/dismiss", fmt.Sprintf(`{"keys":[%q,%q]}`, row["key"], fmt.Sprintf("key-%d-%d", offset, j)))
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
	want := []string{row["key"].(string)}
	for i := 0; i < 8; i++ {
		for j := 0; j < 20; j++ {
			if (i+j)%2 != 0 {
				want = append(want, fmt.Sprintf("key-%d-%d", i, j))
			}
		}
	}
	keys, err := consoleInboxRead(dir)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(keys)
	sort.Strings(want)
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("concurrent keys: %v, want %v", keys, want)
	}
}

func consoleDismissHide(t *testing.T) {
	testHome(t)
	dir, s, ref, h, row := newConsoleDismiss(t)
	key := row["key"].(string)
	dismissConsoleKeys(t, h, key)
	if rows := consoleInboxOf(t, s, dir); len(rows) != 0 {
		t.Fatal(rows)
	}
	checkConsoleDismissFile(t, dir, []string{key})
	dismissConsoleKeys(t, h, key, "unknown")
	checkConsoleDismissFile(t, dir, []string{key, "unknown"})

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

func consoleDismissInvalid(t *testing.T) {
	testHome(t)
	dir, s, _, h, row := newConsoleDismiss(t)
	for _, body := range []string{`{"keys":[]}`, `{"keys":["x"],"extra":1}`, `{"keys":`, `{"keys":[""]}`, fmt.Sprintf(`{"keys":[%q]}`, strings.Repeat("가", 85)+"ab")} {
		if out := consolePost(h, "/inbox/dismiss", body); out.Code != 400 {
			t.Fatal(out.Code, out.Body.String())
		}
	}
	dismissConsoleKeys(t, h, strings.Repeat("가", 85)+"a") // 256 bytes is accepted.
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

func consoleDismissNewStop(t *testing.T) {
	testHome(t)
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
	testHome(t)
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
	checkConsoleDismissFile(t, dir, []string{"stale", key})
}

func consoleDismissSameStop(t *testing.T) {
	testHome(t)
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

	delete(row, "key")
	before := consoleInboxKey(row, int64(1))
	row["at"] = "a later edit"
	if after := consoleInboxKey(row, int64(1)); after != before {
		t.Fatalf("edit changed key: %s -> %s", before, after)
	}
}

func consoleDismissWriteError(t *testing.T) {
	testHome(t)
	dir, s, _, h, row := newConsoleDismiss(t)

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
	if err := os.Remove(consoleInboxPath(dir) + ".tmp"); err != nil {
		t.Fatal(err)
	}
	dismissConsoleKeys(t, h, row["key"].(string))
	if err := os.Mkdir(consoleInboxPath(dir)+".tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	dismissConsoleKeys(t, h, row["key"].(string)) // No new keys must not attempt a write.
	checkConsoleDismissFile(t, dir, []string{row["key"].(string)})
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
