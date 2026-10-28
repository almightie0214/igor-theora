package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestUsageObservation(t *testing.T) {
	for _, protocol := range []string{"responses", "completions"} {
		t.Run(protocol, func(t *testing.T) {
			checkUsageFields(t, protocol)
			checkUsageUpdates(t, protocol)
		})
	}
	t.Run("optional JSON metadata", checkUsageJSON)
}

func checkUsageFields(t *testing.T, protocol string) {
	for _, tc := range []struct {
		name, wire string
		want       Usage
		invalid    bool
	}{
		{"absent usage", "", Usage{Known: &UsageKnown{}}, false},
		{"empty usage", `{}`, Usage{Known: &UsageKnown{}}, false},
		{"cached absent", `{"input_tokens":12,"output_tokens":3}`, Usage{Input: 12, Output: 3, Known: &UsageKnown{Input: true, Output: true}}, false},
		{"cached null", `{"input_tokens":12,"output_tokens":3,"input_tokens_details":{"cached_tokens":null}}`, Usage{Input: 12, Output: 3, Known: &UsageKnown{Input: true, Output: true}}, false},
		{"cached zero", `{"input_tokens":12,"output_tokens":3,"input_tokens_details":{"cached_tokens":0}}`, Usage{Input: 12, Output: 3, Known: &UsageKnown{Input: true, Output: true, CachedInput: true}}, false},
		{"cached positive", `{"input_tokens":12,"output_tokens":3,"input_tokens_details":{"cached_tokens":5}}`, Usage{Input: 12, Output: 3, CachedInput: 5, Known: &UsageKnown{Input: true, Output: true, CachedInput: true}}, false},
		{"input absent", `{"output_tokens":3,"input_tokens_details":{"cached_tokens":5}}`, Usage{Output: 3, CachedInput: 5, Known: &UsageKnown{Output: true, CachedInput: true}}, false},
		{"output absent", `{"input_tokens":12,"input_tokens_details":{"cached_tokens":5}}`, Usage{Input: 12, CachedInput: 5, Known: &UsageKnown{Input: true, CachedInput: true}}, false},
		{"input output null", `{"input_tokens":null,"output_tokens":null,"input_tokens_details":{"cached_tokens":0}}`, Usage{Known: &UsageKnown{CachedInput: true}}, false},
		{"invalid usage", `"not an object"`, Usage{}, true},
		{"invalid input", `{"input_tokens":"12"}`, Usage{}, true},
		{"invalid output", `{"output_tokens":1.5}`, Usage{}, true},
		{"invalid cached", `{"input_tokens_details":{"cached_tokens":false}}`, Usage{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stream := usageFrame(protocol, "completed", tc.wire)
			got, err := usageClientResult(t, protocol, stream)
			if tc.invalid {
				if !errors.Is(err, ErrProviderUnavailable) {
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

func checkUsageUpdates(t *testing.T, protocol string) {
	const initial = `{"input_tokens":9,"output_tokens":4,"input_tokens_details":{"cached_tokens":2}}`
	for _, tc := range []struct {
		name, status, wire    string
		input, output, cached int
	}{
		{"later omission", "completed", "", 9, 4, 2},
		{"later partial", "completed", `{"input_tokens":11}`, 11, 4, 2},
		{"later null", "completed", `{"input_tokens":null,"output_tokens":null,"input_tokens_details":{"cached_tokens":null}}`, 9, 4, 2},
		{"later zero", "completed", `{"input_tokens":0,"output_tokens":0,"input_tokens_details":{"cached_tokens":0}}`, 0, 0, 0},
		{"terminal failed", "failed", `{"output_tokens":0}`, 9, 0, 2},
		{"terminal incomplete", "incomplete", `{"output_tokens":0}`, 9, 0, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stream := usageFrame(protocol, "in_progress", initial) + usageFrame(protocol, tc.status, tc.wire)
			got, err := usageClientResult(t, protocol, stream)
			want := Usage{Input: tc.input, Output: tc.output, CachedInput: tc.cached,
				Known: &UsageKnown{Input: true, Output: true, CachedInput: true}}
			if err != nil || got.Status != tc.status || !reflect.DeepEqual(got.Usage, want) {
				t.Fatalf("usage=%+v known=%+v status=%s err=%v; want %+v status=%s", got.Usage, got.Usage.Known, got.Status, err, want, tc.status)
			}
			if tc.status == "failed" && (got.Error != "denied" || got.ErrorCode != "denied") {
				t.Fatalf("failure lost: %+v", got)
			}
		})
	}
}

func usageFrame(protocol, status, usage string) string {
	field := ""
	if usage != "" {
		field = `"usage":` + usage + `,`
	}
	if protocol == "responses" {
		return fmt.Sprintf("data: {\"type\":\"response.%s\",\"response\":{%s\"error\":{\"code\":\"denied\",\"message\":\"denied\"}}}\n\n", status, field)
	}
	field = strings.NewReplacer("input_tokens_details", "prompt_tokens_details", "input_tokens", "prompt_tokens", "output_tokens", "completion_tokens").Replace(field)
	if status == "in_progress" {
		return "data: {" + field + "\"choices\":[]}\n\n"
	}
	if status == "failed" {
		return "data: {" + field + "\"error\":{\"code\":\"denied\",\"message\":\"denied\"}}\n\n"
	}
	reason := "stop"
	if status == "incomplete" {
		reason = "length"
	}
	return fmt.Sprintf("data: {%s\"choices\":[{\"finish_reason\":%q}]}\n\n", field, reason) + completionDone
}

func usageClientResult(t *testing.T, protocol, stream string) (Response, error) {
	calls := 0
	client, waits := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, stream)
	})
	if protocol == "completions" {
		client.opts.Encode, client.opts.Decode = completionsBody, decodeCompletions
	}
	got, err := client.Complete(context.Background(), Request{Model: "m"})
	if calls != 1 || len(*waits) != 0 {
		t.Fatalf("calls=%d waits=%v", calls, *waits)
	}
	return got, err
}

func checkUsageJSON(t *testing.T) {
	zero := 0
	for _, tc := range []struct {
		usage        Usage
		known, total bool
	}{
		{Usage{}, false, false},
		{Usage{Known: &UsageKnown{}}, true, false},
		{Usage{CacheWriteTotal: &zero}, false, true},
	} {
		raw, err := json.Marshal(tc.usage)
		var fields map[string]json.RawMessage
		if err != nil || json.Unmarshal(raw, &fields) != nil {
			t.Fatalf("JSON %s: %v", raw, err)
		}
		if (fields["Known"] != nil) != tc.known || (fields["CacheWriteTotal"] != nil) != tc.total {
			t.Fatalf("optional fields lost: %s", raw)
		}
		if tc.total && string(fields["CacheWriteTotal"]) != "0" {
			t.Fatalf("explicit aggregate zero lost: %s", raw)
		}
		var decoded Usage
		if err := json.Unmarshal(raw, &decoded); err != nil || !reflect.DeepEqual(decoded, tc.usage) {
			t.Fatalf("round trip %+v: %v", decoded, err)
		}
	}
}
