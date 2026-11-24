package agent

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestSkipRecord(t *testing.T) {
	t.Run("deduplicates repeated skips and records changes", checkSkipRecordDedup)
	t.Run("records planned target with default provider", checkSkipRecordPlanned)
	t.Run("records skips on all-blocked error", checkSkipRecordOnError)
	t.Run("propagates sink error", checkSkipRecordSinkError)
}

func checkSkipRecordDedup(t *testing.T) {
	reset1 := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	reset2 := time.Date(2026, 11, 24, 16, 0, 0, 0, time.UTC)
	reset3 := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	kst := time.FixedZone("KST", 9*3600)

	skipCodex := codex.Skipped{Provider: "codex", Model: "gpt-6.1-sol", Account: "codex", Reason: "quota", Window: "1주", ResetsAt: reset1}
	skipAgy := codex.Skipped{Provider: "agy", Model: "claude-opus", Account: "agy", Reason: "cooldown", ResetsAt: reset2}
	skipAgyCredit := codex.Skipped{Provider: "agy", Model: "claude-opus", Account: "agy", Reason: "credit"}
	skipCodexWindow := codex.Skipped{Provider: "codex", Model: "gpt-6.1-sol", Account: "codex", Reason: "quota", Window: "5h", ResetsAt: reset3}

	turn1 := response(call("list_dir", `{"path":"."}`))
	turn1.Provider, turn1.Model, turn1.Account = "hive", "deepseek", "hive"
	turn1.Usage = codex.Usage{Input: 100, Output: 10, Known: codex.UsageKnown{Input: true, Output: true}}
	turn1.Skipped = []codex.Skipped{skipCodex, skipAgy}

	// Same skips with a different timezone representation of the same instant must not re-emit.
	turn2 := response(call("list_dir", `{"path":"."}`))
	turn2.Provider, turn2.Model, turn2.Account = "hive", "deepseek", "hive"
	turn2.Usage = codex.Usage{Input: 120, Output: 12, Known: codex.UsageKnown{Input: true, Output: true}}
	turn2.Skipped = []codex.Skipped{
		{Provider: "codex", Model: "gpt-6.1-sol", Account: "codex", Reason: "quota", Window: "1주", ResetsAt: reset1.In(kst)},
		{Provider: "agy", Model: "claude-opus", Account: "agy", Reason: "cooldown", ResetsAt: reset2.In(kst)},
	}

	// Changing reason on one target and window/reset on another emits only the changed targets.
	turn3 := response(call("list_dir", `{"path":"."}`))
	turn3.Provider, turn3.Model, turn3.Account = "hive", "deepseek", "hive"
	turn3.Usage = codex.Usage{Input: 140, Output: 14, Known: codex.UsageKnown{Input: true, Output: true}}
	turn3.Skipped = []codex.Skipped{skipCodex, skipAgyCredit}

	turn4 := response(roleEnd("implementer"))
	turn4.Provider, turn4.Model, turn4.Account = "hive", "deepseek", "hive"
	turn4.Usage = codex.Usage{Input: 160, Output: 16, Known: codex.UsageKnown{Input: true, Output: true}}
	turn4.Skipped = []codex.Skipped{skipCodexWindow, skipAgyCredit}

	s, _ := testSpec(t, turn1, turn2, turn3, turn4)
	events := cliEvents(&s)
	res, err := Run(t.Context(), s)
	loopEqual(t, err, nil)
	loopEqual(t, res.Kind, "submit")
	loopEqual(t, res.Usage, codex.Usage{Input: 520, Output: 52})

	gotNotes := skippedNotes(t, *events)
	wantNotes := [][]codex.Skipped{
		{skipCodex, skipAgy},
		{skipAgyCredit},
		{skipCodexWindow},
	}
	if !reflect.DeepEqual(gotNotes, wantNotes) {
		t.Fatalf("provider_skipped notes = %+v, want %+v", gotNotes, wantNotes)
	}
	for _, ev := range *events {
		if ev.Kind == Note && strings.Contains(ev.Payload, `"provider_tried"`) {
			t.Fatalf("unexpected provider_tried note: %s", ev.Payload)
		}
		if ev.Kind == ModelResponse && strings.Contains(ev.Payload, `"Skipped"`) {
			t.Fatalf("model_response should not repeat Skipped: %s", ev.Payload)
		}
	}
}

func checkSkipRecordPlanned(t *testing.T) {
	for _, tc := range []struct {
		name         string
		provider     string
		model        string
		wantProvider string
		wantModel    string
	}{
		{"explicit provider", "claude", "claude-opus", "claude", "claude-opus"},
		{"default provider codex", "", "gpt-6.1-sol", "codex", "gpt-6.1-sol"},
		{"empty model omits planned", "", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			turn1 := response(call("list_dir", `{"path":"."}`))
			turn1.Provider, turn1.Model, turn1.Account = tc.wantProvider, tc.wantModel, "acct"
			turn2 := response(roleEnd("implementer"))
			turn2.Provider, turn2.Model, turn2.Account = "hive", "deepseek", "hive"
			turn2.Tried = []codex.Tried{{Provider: tc.wantProvider, Model: tc.wantModel, Account: "acct", ErrorCode: "usage_limit_reached"}}
			turn2.Skipped = []codex.Skipped{{Provider: "agy", Model: "claude-opus", Account: "agy", Reason: "slot"}}

			s, _ := testSpec(t, turn1, turn2)
			s.ProviderName, s.Model = tc.provider, tc.model
			events := cliEvents(&s)
			_, err := Run(t.Context(), s)
			loopEqual(t, err, nil)

			var got []struct {
				Planned *skippedPlan    `json:"planned"`
				Skipped []codex.Skipped `json:"provider_skipped"`
			}
			for _, ev := range *events {
				if ev.Kind != Note || !strings.Contains(ev.Payload, `"provider_skipped"`) {
					continue
				}
				var note struct {
					Planned *skippedPlan    `json:"planned"`
					Skipped []codex.Skipped `json:"provider_skipped"`
				}
				loopEqual(t, json.Unmarshal([]byte(ev.Payload), &note), nil)
				got = append(got, note)
			}
			if len(got) != 1 {
				t.Fatalf("skip notes = %+v, want 1", got)
			}
			if tc.wantModel == "" {
				if got[0].Planned != nil {
					t.Fatalf("planned = %+v, want nil", got[0].Planned)
				}
				return
			}
			want := &skippedPlan{Provider: tc.wantProvider, Model: tc.wantModel}
			if !reflect.DeepEqual(got[0].Planned, want) {
				t.Fatalf("planned = %+v, want %+v", got[0].Planned, want)
			}
		})
	}
}

func checkSkipRecordOnError(t *testing.T) {
	reset := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	want := []codex.Skipped{{Provider: "codex", Model: "gpt-6.1-sol", Account: "codex", Reason: "quota", Window: "1주", ResetsAt: reset}}
	s, _ := testSpec(t)
	s.Provider = designStreamProvider(func(context.Context, codex.Request) (codex.Response, error) {
		return codex.Response{Skipped: want}, &codex.ErrQuotaReached{Quota: codex.Quota{Windows: []codex.QuotaWindow{{Label: "1주", UsedPercent: 100, ResetsAt: reset}}}}
	})
	events := cliEvents(&s)
	_, err := Run(t.Context(), s)
	assertFailure(t, err, "provider_unavailable")

	var noteKinds []string
	for _, ev := range *events {
		if ev.Kind != Note {
			continue
		}
		var fields map[string]json.RawMessage
		loopEqual(t, json.Unmarshal([]byte(ev.Payload), &fields), nil)
		for _, key := range []string{"provider_skipped", "provider_tried", "provider_error"} {
			if fields[key] != nil {
				noteKinds = append(noteKinds, key)
			}
		}
	}
	loopEqual(t, noteKinds, []string{"provider_skipped", "provider_error"})
	loopEqual(t, skippedNotes(t, *events), [][]codex.Skipped{want})
}

func checkSkipRecordSinkError(t *testing.T) {
	r := response(roleEnd("implementer"))
	r.Skipped = []codex.Skipped{{Provider: "codex", Model: "gpt-6.1-sol", Account: "codex", Reason: "credit"}}
	s, _ := testSpec(t, r)
	cause := errors.New("skip note sink failed")
	s.Sink = func(kind string, raw json.RawMessage) error {
		if kind == Note && strings.Contains(string(raw), `"provider_skipped"`) {
			return cause
		}
		return nil
	}
	_, err := Run(t.Context(), s)
	assertFailure(t, err, "internal_error")
	if !errors.Is(err, cause) {
		t.Fatalf("err = %v, want %v", err, cause)
	}
}

func skippedNotes(t *testing.T, events []EventRecord) [][]codex.Skipped {
	t.Helper()
	var out [][]codex.Skipped
	for _, ev := range events {
		if ev.Kind != Note {
			continue
		}
		var note struct {
			Skipped []codex.Skipped `json:"provider_skipped"`
		}
		if err := json.Unmarshal([]byte(ev.Payload), &note); err != nil {
			t.Fatal(err)
		}
		if len(note.Skipped) > 0 {
			out = append(out, note.Skipped)
		}
	}
	return out
}
