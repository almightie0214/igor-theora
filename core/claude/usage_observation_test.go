package claude

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestUsageObservation(t *testing.T) {
	t.Run("fields", checkMessageUsageFields)
	t.Run("updates", checkMessageUsageUpdates)
}

func checkMessageUsageFields(t *testing.T) {
	zero, thirty, thirtyOne := 0, 30, 31
	for _, tc := range []struct {
		name, wire string
		want       codex.Usage
		invalid    bool
	}{
		{"absent", "", codex.Usage{Known: &codex.UsageKnown{}}, false},
		{"null", `null`, codex.Usage{Known: &codex.UsageKnown{}}, false},
		{"null fields", `{"input_tokens":null,"cache_read_input_tokens":null,"cache_creation_input_tokens":null,"output_tokens":null,"cache_creation":{"ephemeral_5m_input_tokens":null,"ephemeral_1h_input_tokens":null}}`, codex.Usage{Known: &codex.UsageKnown{}}, false},
		{"explicit zero", `{"input_tokens":0,"cache_read_input_tokens":0,"cache_creation_input_tokens":0,"output_tokens":0,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":0}}`, codex.Usage{Known: &codex.UsageKnown{Input: true, CachedInput: true, Output: true, CacheWrite5m: true, CacheWrite1h: true}, CacheWriteTotal: &zero}, false},
		{"aggregate only", `{"input_tokens":10,"cache_read_input_tokens":20,"cache_creation_input_tokens":30,"output_tokens":7}`, codex.Usage{Input: 60, CachedInput: 20, Output: 7, Known: &codex.UsageKnown{Input: true, CachedInput: true, Output: true}, CacheWriteTotal: &thirty}, false},
		{"only 5m split", `{"input_tokens":10,"cache_read_input_tokens":20,"output_tokens":7,"cache_creation":{"ephemeral_5m_input_tokens":5}}`, codex.Usage{Input: 30, CachedInput: 20, Output: 7, CacheWrite5m: 5, Known: &codex.UsageKnown{CachedInput: true, Output: true, CacheWrite5m: true}}, false},
		{"only 1h split", `{"input_tokens":10,"cache_read_input_tokens":20,"output_tokens":7,"cache_creation":{"ephemeral_1h_input_tokens":25}}`, codex.Usage{Input: 30, CachedInput: 20, Output: 7, CacheWrite1h: 25, Known: &codex.UsageKnown{CachedInput: true, Output: true, CacheWrite1h: true}}, false},
		{"both splits", `{"input_tokens":10,"cache_read_input_tokens":20,"output_tokens":7,"cache_creation":{"ephemeral_5m_input_tokens":5,"ephemeral_1h_input_tokens":25}}`, codex.Usage{Input: 60, CachedInput: 20, Output: 7, CacheWrite5m: 5, CacheWrite1h: 25, Known: &codex.UsageKnown{Input: true, CachedInput: true, Output: true, CacheWrite5m: true, CacheWrite1h: true}, CacheWriteTotal: &thirty}, false},
		{"aggregate mismatch", `{"input_tokens":10,"cache_read_input_tokens":20,"cache_creation_input_tokens":31,"output_tokens":7,"cache_creation":{"ephemeral_5m_input_tokens":5,"ephemeral_1h_input_tokens":25}}`, codex.Usage{Input: 61, CachedInput: 20, Output: 7, CacheWrite5m: 5, CacheWrite1h: 25, Known: &codex.UsageKnown{Input: true, CachedInput: true, Output: true, CacheWrite5m: true, CacheWrite1h: true}, CacheWriteTotal: &thirtyOne}, false},
		{"noncached absent", `{"cache_read_input_tokens":20,"cache_creation_input_tokens":30,"output_tokens":7}`, codex.Usage{Input: 50, CachedInput: 20, Output: 7, Known: &codex.UsageKnown{CachedInput: true, Output: true}, CacheWriteTotal: &thirty}, false},
		{"read absent", `{"input_tokens":10,"cache_creation_input_tokens":30,"output_tokens":7}`, codex.Usage{Input: 40, Output: 7, Known: &codex.UsageKnown{Output: true}, CacheWriteTotal: &thirty}, false},
		{"output absent", `{"input_tokens":10,"cache_read_input_tokens":20,"cache_creation_input_tokens":30}`, codex.Usage{Input: 60, CachedInput: 20, Known: &codex.UsageKnown{Input: true, CachedInput: true}, CacheWriteTotal: &thirty}, false},
		{"negative retained", `{"output_tokens":-1}`, codex.Usage{Output: -1, Known: &codex.UsageKnown{Output: true}}, false},
		{"invalid usage", `[]`, codex.Usage{}, true},
		{"invalid input", `{"input_tokens":"10"}`, codex.Usage{}, true},
		{"invalid aggregate", `{"cache_creation_input_tokens":1.5}`, codex.Usage{}, true},
		{"invalid split", `{"cache_creation":{"ephemeral_5m_input_tokens":false}}`, codex.Usage{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			field := ""
			if tc.wire != "" {
				field = `"usage":` + tc.wire
			}
			stream := "event: message_start\ndata: {\"message\":{" + field + "}}\n\n" +
				"event: message_delta\ndata: {\"delta\":{\"stop_reason\":\"end_turn\"}}\n\nevent: message_stop\ndata: {}\n\n"
			client := newStreamClient(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, stream) })
			got, err := client.Complete(context.Background(), codex.Request{Model: "claude"})
			if tc.invalid {
				if !errors.Is(err, codex.ErrProviderUnavailable) {
					t.Fatalf("invalid usage accepted: %+v, %v", got, err)
				}
				return
			}
			if err != nil || got.Status != "completed" || !reflect.DeepEqual(got.Usage, tc.want) {
				t.Fatalf("usage=%+v known=%+v status=%s err=%v; want %+v known=%+v", got.Usage, got.Usage.Known, got.Status, err, tc.want, tc.want.Known)
			}
		})
	}
}

func checkMessageUsageUpdates(t *testing.T) {
	const start = "event: message_start\ndata: {\"message\":{\"usage\":{\"input_tokens\":10,\"cache_read_input_tokens\":20,\"cache_creation_input_tokens\":30,\"output_tokens\":7}}}\n\n"
	for _, tc := range []struct {
		name, wire  string
		input, read int
		write, out  int
	}{
		{"omitted", `{}`, 60, 20, 30, 7},
		{"null", `{"input_tokens":null,"cache_read_input_tokens":null,"cache_creation_input_tokens":null,"output_tokens":null}`, 60, 20, 30, 7},
		{"explicit zero", `{"input_tokens":0,"cache_read_input_tokens":0,"cache_creation_input_tokens":0,"output_tokens":0}`, 0, 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stream := start + "event: message_delta\ndata: {\"usage\":" + tc.wire + ",\"delta\":{\"stop_reason\":\"max_tokens\"}}\n\nevent: message_stop\ndata: {}\n\n"
			got, err := Options(nil).Decode(strings.NewReader(stream), nil)
			want := codex.Usage{Input: tc.input, CachedInput: tc.read, Output: tc.out, CacheWriteTotal: &tc.write,
				Known: &codex.UsageKnown{Input: true, CachedInput: true, Output: true}}
			if err != nil || got.Status != "incomplete" || !reflect.DeepEqual(got.Usage, want) {
				t.Fatalf("usage=%+v known=%+v status=%s err=%v; want %+v", got.Usage, got.Usage.Known, got.Status, err, want)
			}
		})
	}
}
