package engine

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestBriefEventSummaryCommand(t *testing.T) {
	t.Parallel()
	cases := []struct{ payload, label, text string }{
		{`{"Argv":["go","test","./..."],"ExitCode":0,"Duration":1600000000,"Stdout":"c2VjcmV0","Stderr":"private"}`, "결과", "go test ./... · exit 0 · 2s"},
		{`{"Argv":["go","vet"],"ExitCode":2,"Duration":0}`, "실패", "go vet · exit 2"},
		{`{"Argv":["false"],"ExitCode":-1,"Duration":-1000000000}`, "실패", "false · exit -1"},
		{`{"Argv":[],"ExitCode":0,"Duration":1}`, "결과", " · exit 0 · 0s"},
		{`{"Argv":["echo"],"ExitCode":0}`, "결과", "echo · exit 0"},
		{`{"output":"line one\nline two"}`, "결과", "line one · 17자"},
	}
	for _, tc := range cases {
		label, text := BriefEventSummary(store.Event{Kind: "tool_result", Payload: tc.payload})
		if label != tc.label || text != tc.text {
			t.Fatalf("%s: %q %q; want %q %q", tc.payload, label, text, tc.label, tc.text)
		}
	}
	for _, payload := range []string{
		`{`, `null`, `{"Argv":["go"]}`, `{"ExitCode":0}`,
		`{"Argv":null,"ExitCode":0}`, `{"Argv":[null],"ExitCode":0}`,
		`{"Argv":[1],"ExitCode":0}`, `{"Argv":"go test","ExitCode":0}`,
		`{"Argv":["go"],"ExitCode":null}`, `{"Argv":["go"],"ExitCode":"0"}`,
		`{"Argv":["go"],"ExitCode":0.5}`, `{"result":{"Argv":["go"],"ExitCode":0}}`,
	} {
		label, text := BriefEventSummary(store.Event{Kind: "tool_result", Payload: payload})
		old := briefToolText(payload)
		if label != "결과" || text != briefCut(strings.SplitN(old, "\n", 2)[0], 160)+" · "+strconv.Itoa(utf8.RuneCountInString(old))+"자" {
			t.Fatalf("non-command changed: %s: %q %q", payload, label, text)
		}
	}
	payload, err := json.Marshal(map[string]any{"Argv": []string{strings.Repeat("한😀", 100)}, "ExitCode": 1})
	if err != nil {
		t.Fatal(err)
	}
	label, text := BriefEventSummary(store.Event{Kind: "tool_result", Payload: string(payload)})
	if label != "실패" || !utf8.ValidString(text) || utf8.RuneCountInString(text) > 160 || !strings.HasSuffix(text, "…") {
		t.Fatal(label, text)
	}
}
