package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleDesignChoiceMark(t *testing.T) {
	testHome(t)
	t.Run("SourceSnapshotsAndClose", caseConsoleChoiceMarkSources)
	t.Run("UnreadableSource", caseConsoleChoiceMarkSourceError)
	t.Run("NavigationDOM", func(t *testing.T) {
		runConsoleBrowser(t, consoleModuleDir(t, "console_choice_mark_test.mjs", "console_dom_fixture.mjs"), "console_choice_mark_test.mjs")
	})
}

func choiceMarkQuestion(t *testing.T, s *store.Store, telegram bool) store.DesignDelivery {
	ctx, at := contractContext(t), time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	var chat int64
	var err error
	if telegram {
		chat, err = s.TelegramChat(ctx, "sandbox", nil, at)
		designOK(t, err)
	}
	q, err := s.AcceptDesignTurn(ctx, chat, store.DesignTurnInput{Text: "ask", AcceptsChoices: true}, at)
	designOK(t, err)
	card := json.RawMessage(`{"questions":[{"title":"방향","options":[{"id":"a","label":"수정"}]}]}`)
	designOK(t, s.AnswerDesignTurn(ctx, q.ID, 0, "choose", store.DesignTurnMeta{Decision: card}, at))
	return q
}

func choiceMarkChats(t *testing.T, s *store.Store) []store.DesignDelivery {
	ctx, at := contractContext(t), time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	first := choiceMarkQuestion(t, s, false)
	answered := choiceMarkQuestion(t, s, false)
	_, err := s.AnswerDesignChoice(ctx, answered.ChatID, answered.ID, []store.DesignAnswer{{OptionID: "a"}}, store.DesignTurnInput{RequestID: "mark-answer"}, at)
	designOK(t, err)
	closed := choiceMarkQuestion(t, s, false)
	designOK(t, s.CloseDesignChoice(ctx, closed.ChatID, closed.ID, at))
	choiceMarkQuestion(t, s, true)
	_, _, err = s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "no card"}, at)
	designOK(t, err)
	last := choiceMarkQuestion(t, s, false)
	return []store.DesignDelivery{first, last}
}

func caseConsoleChoiceMarkSources(t *testing.T) {
	testHome(t)
	home := projectHome(t)
	a, sa := executionTestProject(t)
	b, sb := executionTestProject(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b, Name: "Beta"}})
	sources := consoleProjectSources(a).Sources
	h := designFresh(a, sa)
	if got := designRead(t, h, "/api/snapshot")["design_choices"]; !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("empty snapshot choices = %#v, want []", got)
	}
	qa, qb := choiceMarkChats(t, sa), choiceMarkChats(t, sb)
	wantA := []any{float64(qa[0].ChatID), float64(qa[1].ChatID)}
	wantB := []any{float64(qb[0].ChatID), float64(qb[1].ChatID)}
	if got := designRead(t, h, "/api/snapshot")["design_choices"]; !reflect.DeepEqual(got, wantA) {
		t.Fatalf("startup choices = %#v, want %#v", got, wantA)
	}
	signals := screenSignals(t.Context(), a)
	events := openScreen(t, signals, a, "?project="+sources[0].ID+","+sources[1].ID)
	checkChoiceMarkBase(t, nextScreen(t, events), sources, [][]any{wantA, wantB})
	for i, q := range qb {
		body := fmt.Sprintf(`{"chat":%d,"source_turn_id":%d}`, q.ChatID, q.ID)
		designStatus(t, consolePost(h, "/design/choice/close?project="+sources[1].ID, body), 200, "")
		signals.hub.commit(filepath.Join(b, ".theora", "data", "core.sqlite3"), []string{"design_turns"})
		rows := screenFind(t, screenBatch(t, events), "rows").data
		wantB = wantB[1:]
		if rows["project"] != sources[1].ID || !reflect.DeepEqual(rows["design_choices"], wantB) || rows["removed"] != nil {
			t.Fatalf("close %d rows = %#v, want replacement %#v", i, rows, wantB)
		}
	}
	checkChoiceMarkBase(t, nextScreen(t, openScreen(t, signals, a, "?project="+sources[0].ID+","+sources[1].ID)), sources, [][]any{wantA, {}})
}

func checkChoiceMarkBase(t *testing.T, base screenWire, sources []consoleProjectSource, want [][]any) {
	if base.event != "base" {
		t.Fatal(base)
	}
	rows := base.data["sources"].([]any)
	if len(rows) != len(sources) {
		t.Fatal(base)
	}
	for i, raw := range rows {
		row := raw.(map[string]any)
		got := row["snapshot"].(map[string]any)["design_choices"]
		if row["project"] != sources[i].ID || !reflect.DeepEqual(got, want[i]) {
			t.Fatalf("source %s choices = %#v, want %#v", row["project"], got, want[i])
		}
	}
}

func caseConsoleChoiceMarkSourceError(t *testing.T) {
	testHome(t)
	home := projectHome(t)
	a, sa := executionTestProject(t)
	b, sb := executionTestProject(t)
	c, sc := executionTestProject(t)
	q := choiceMarkQuestion(t, sc, false)
	designOK(t, sb.Close())
	db, err := sql.Open("sqlite", filepath.Join(b, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	_, err = db.Exec(`ALTER TABLE design_turns DROP COLUMN choice_closed_at`)
	designOK(t, err)
	designOK(t, db.Close())
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b, Name: "Missing column"}, {Path: c, Name: "Readable"}})
	h := designFresh(a, sa)
	list := designRead(t, h, "/api/projects")["projects"].([]any)
	if row := list[1].(map[string]any); row["error"] == nil || !strings.Contains(row["error"].(string), "schema") {
		t.Fatal("missing choice column was not an error source", row)
	}
	// Subscribe to the same readable-source set the navigation uses, leaving the error source visible in the registry.
	sources := consoleProjectSources(a).Sources
	if sources[1].Error == "" || sources[2].Error != "" {
		t.Fatal(sources)
	}
	readable := []consoleProjectSource{sources[0], sources[2]}
	signals := screenSignals(t.Context(), a)
	events := openScreen(t, signals, a, "?project="+readable[0].ID+","+readable[1].ID)
	checkChoiceMarkBase(t, nextScreen(t, events), readable, [][]any{{}, {float64(q.ChatID)}})
}
