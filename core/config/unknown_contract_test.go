package config

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func checkConfigRunIdleTimeout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	for _, tc := range []struct {
		data string
		want time.Duration
	}{
		{`{}`, 30 * time.Minute},
		{`{"tools":{"run_idle_timeout":"1ns"}}`, time.Nanosecond},
		{`{"tools":{"run_idle_timeout":"45m"}}`, 45 * time.Minute},
	} {
		cfg, err := Parse(path, []byte(tc.data))
		if err != nil || time.Duration(cfg.Tools.RunIdleTimeout) != tc.want {
			t.Fatalf("%s: tools=%+v err=%v", tc.data, cfg.Tools, err)
		}
	}
}

// An unknown setting key is a load error, not a warning, wherever it appears.
func checkConfigUnknownKeysRejected(t *testing.T) {
	shared := configHome(t)
	project := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	writeSettingsFile(t, project, `{"project":{"branch":"main"}}`)
	for _, tc := range []struct {
		name, data, field string
	}{
		{"top level", `{"typo":1}`, "typo"},
		{"nested", `{"limits":{"no_progress_window":7,"typo":1}}`, "typo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeSettingsFile(t, shared, tc.data)
			if cfg, err := Load(project); err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("%s: load=%+v err=%v", tc.data, cfg, err)
			}
			if cfg, err := Parse(project, []byte(tc.data)); err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("%s: parse=%+v err=%v", tc.data, cfg, err)
			}
		})
	}
	// A project file carries the project member alone; the shared file stays valid here.
	writeSettingsFile(t, shared, `{}`)
	for _, tc := range []struct{ name, data, field string }{
		{"project file top level key", `{"limits":{"no_progress_window":7}}`, "limits"},
		{"project file nested key", `{"project":{"branch":"main","landing":"pr"}}`, "landing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeSettingsFile(t, project, tc.data)
			if cfg, err := Load(project); err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("%s: load=%+v err=%v", tc.data, cfg, err)
			}
			if cfg, err := ParseWith(project, []byte(tc.data), nil); err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("%s: parse=%+v err=%v", tc.data, cfg, err)
			}
		})
	}
}

func checkParseGateDefinition(t *testing.T) {
	for _, tc := range []struct {
		name, data string
		want       Gate
	}{
		{"commands", `{"commands":[["go","build","./..."],["go","test","./...","-count=1"]]}`, Gate{Commands: []GateCommand{{Argv: []string{"go", "build", "./..."}}, {Argv: []string{"go", "test", "./...", "-count=1"}}}}},
		{"affected", `{"affected":["go","run","./cmd/affected"],"commands":[["go","test","{affected}"]]}`, Gate{Affected: []string{"go", "run", "./cmd/affected"}, Commands: []GateCommand{{Argv: []string{"go", "test", "{affected}"}}}}},
		{"object commands and paths", `{"affected":["go","run","./cmd/affected"],"commands":[["go","build","./..."],{"argv":["go","test","{affected}"]},{"argv":["npm","--prefix","web","run","gate","--","lint","{changed-file}"],"paths":["web/**","!web/**/*.md","docs/"]}]}`, Gate{
			Affected: []string{"go", "run", "./cmd/affected"},
			Commands: []GateCommand{
				{Argv: []string{"go", "build", "./..."}},
				{Argv: []string{"go", "test", "{affected}"}},
				{Argv: []string{"npm", "--prefix", "web", "run", "gate", "--", "lint", "{changed-file}"}, Paths: []string{"web/**", "!web/**/*.md", "docs/"}},
			},
		}},
		{"junit commands", `{"commands":[{"argv":["npm","--prefix","web","run","gate","--","test","{changed-file}"],"junit":{"path":"web/test-results/junit/vitest.xml","root":"web"}},{"argv":["npm","--prefix","web","run","gate","--","browser","{changed-file}"],"paths":["web/**"],"junit":{"path":"web/test-results/junit/browser.xml","root":"web"}},{"argv":["check"],"junit":{"path":"junit.xml"}},{"argv":["check"],"junit":{"path":"out/junit.xml","root":"."}}]}`, Gate{
			Commands: []GateCommand{
				{Argv: []string{"npm", "--prefix", "web", "run", "gate", "--", "test", "{changed-file}"}, JUnit: &GateJUnit{Path: "web/test-results/junit/vitest.xml", Root: "web"}},
				{Argv: []string{"npm", "--prefix", "web", "run", "gate", "--", "browser", "{changed-file}"}, Paths: []string{"web/**"}, JUnit: &GateJUnit{Path: "web/test-results/junit/browser.xml", Root: "web"}},
				{Argv: []string{"check"}, JUnit: &GateJUnit{Path: "junit.xml"}},
				{Argv: []string{"check"}, JUnit: &GateJUnit{Path: "out/junit.xml", Root: "."}},
			},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseGate([]byte(tc.data))
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParseGate = %#v, %v; want %#v", got, err, tc.want)
			}
			encoded, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			roundTrip, err := ParseGate(encoded)
			if err != nil || !reflect.DeepEqual(roundTrip, tc.want) {
				t.Fatalf("round-trip ParseGate(%s) = %#v, %v; want %#v", encoded, roundTrip, err, tc.want)
			}
		})
	}
	for _, tc := range invalidGateDefinitions() {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := ParseGate([]byte(tc.data)); err == nil {
				t.Fatalf("ParseGate(%s) succeeded: %#v", tc.data, got)
			}
		})
	}
}

func invalidGateDefinitions() []struct{ name, data string } {
	return []struct{ name, data string }{
		{"missing commands", `{}`},
		{"placeholder without selector", `{"commands":[["go","test","{affected}"]]}`},
		{"object placeholder without selector", `{"commands":[{"argv":["go","test","{affected}"]}]}`},
		{"empty selector", `{"affected":[],"commands":[["go"]]}`},
		{"blank selector", `{"affected":[" "],"commands":[["go"]]}`},
		{"null selector", `{"affected":null,"commands":[["go"]]}`},
		{"NUL selector", `{"affected":["go","\u0000"],"commands":[["go"]]}`},
		{"empty commands", `{"commands":[]}`},
		{"empty argv", `{"commands":[[]]}`},
		{"empty second argv", `{"commands":[["go"],[]]}`},
		{"empty executable", `{"commands":[[""]]}`},
		{"blank executable", `{"commands":[[" "]]}`},
		{"unknown key", `{"commands":[["go"]],"unknown":1}`},
		{"object unknown key", `{"commands":[{"argv":["go"],"unknown":1}]}`},
		{"object missing argv", `{"commands":[{"paths":["web/**"]}]}`},
		{"object empty argv", `{"commands":[{"argv":[]}]}`},
		{"object empty paths", `{"commands":[{"argv":["go"],"paths":[]}]}`},
		{"object null paths", `{"commands":[{"argv":["go"],"paths":null}]}`},
		{"object blank path", `{"commands":[{"argv":["go"],"paths":[" "]}]}`},
		{"object bare negation", `{"commands":[{"argv":["go"],"paths":["!"]}]}`},
		{"object double negation", `{"commands":[{"argv":["go"],"paths":["!!web/**"]}]}`},
		{"object absolute path", `{"commands":[{"argv":["go"],"paths":["/web/**"]}]}`},
		{"object backslash path", `{"commands":[{"argv":["go"],"paths":["web\\**"]}]}`},
		{"object parent segment", `{"commands":[{"argv":["go"],"paths":["web/../other"]}]}`},
		{"object bad glob", `{"commands":[{"argv":["go"],"paths":["web/[a-"]}]}`},
		{"junit empty", `{"commands":[{"argv":["go"],"junit":{}}]}`},
		{"junit null", `{"commands":[{"argv":["go"],"junit":null}]}`},
		{"junit unknown key", `{"commands":[{"argv":["go"],"junit":{"path":"a.xml","extra":1}}]}`},
		{"junit missing path", `{"commands":[{"argv":["go"],"junit":{"root":"web"}}]}`},
		{"junit blank path", `{"commands":[{"argv":["go"],"junit":{"path":" "}}]}`},
		{"junit abs path", `{"commands":[{"argv":["go"],"junit":{"path":"/a.xml"}}]}`},
		{"junit backslash path", `{"commands":[{"argv":["go"],"junit":{"path":"a\\b.xml"}}]}`},
		{"junit parent path", `{"commands":[{"argv":["go"],"junit":{"path":"../a.xml"}}]}`},
		{"junit trailing slash path", `{"commands":[{"argv":["go"],"junit":{"path":"dir/"}}]}`},
		{"junit drive path", `{"commands":[{"argv":["go"],"junit":{"path":"C:/a.xml"}}]}`},
		{"junit blank root", `{"commands":[{"argv":["go"],"junit":{"path":"a.xml","root":" "}}]}`},
		{"junit abs root", `{"commands":[{"argv":["go"],"junit":{"path":"a.xml","root":"/web"}}]}`},
		{"junit parent root", `{"commands":[{"argv":["go"],"junit":{"path":"a.xml","root":"web/.."}}]}`},
		{"junit backslash root", `{"commands":[{"argv":["go"],"junit":{"path":"a.xml","root":"web\\e2e"}}]}`},
		{"junit trailing slash root", `{"commands":[{"argv":["go"],"junit":{"path":"a.xml","root":"web/"}}]}`},
		{"junit null root", `{"commands":[{"argv":["go"],"junit":{"path":"a.xml","root":null}}]}`},
		{"string command", `{"commands":["go"]}`},
		{"NUL argument", `{"commands":[["go","\u0000"]]}`},
		{"null commands", `{"commands":null}`},
		{"null argv", `{"commands":[null]}`},
		{"null argument", `{"commands":[["go",null]]}`},
		{"timeout key", `{"commands":[["go"]],"timeout":"30m"}`},
		{"null object", `null`},
		{"array", `[]`},
		{"malformed JSON", `{"commands":`},
		{"trailing JSON", `{"commands":[["go"]]} {}`},
	}
}
