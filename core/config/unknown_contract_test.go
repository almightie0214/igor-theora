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

// An unknown setting key is ignored wherever it appears and listed by the file that supplied it.
func checkConfigUnknownKeysIgnored(t *testing.T) {
	shared := configHome(t)
	project := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	writeSettingsFile(t, project, `{"project":{"branch":"main"}}`)
	writeSettingsFile(t, shared, `{
 "typo":1,
 "limits":{"no_progress_window":7,"typo":1},
 "roles":{
  "reviewer":{"provider":"codex","model":"chosen","effort":"high","extra":1},
  "implementer":[{"provider":"codex","model":"first","effort":"high"},{"provider":"claude","model":"second","effort":"low","extra":2}]
 },
 "models":{"capabilities":{"codex:gpt":{"context_tokens":1000,"extra":3}}}
}`)
	wantHome := []string{"typo", "limits.typo", "roles.reviewer.extra", "roles.implementer[1].extra", "models.capabilities.codex:gpt.extra"}
	own, home := readSettingsFile(t, project), readSettingsFile(t, shared)
	loaded, err := Load(project)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseWith(project, own, home)
	if err != nil || !reflect.DeepEqual(parsed, loaded) {
		t.Fatalf("ParseWith = %+v, %v; want %+v", parsed, err, loaded)
	}
	entries := loaded.Roles.Implementer.Entries()
	if loaded.Limits.NoProgressWindow != 7 || loaded.Roles.Reviewer.Model != "chosen" || len(entries) != 2 || entries[1].Model != "second" || loaded.Models.Capabilities["codex:gpt"].ContextTokens != 1000 {
		t.Fatalf("known values not applied: %+v", loaded)
	}
	if !reflect.DeepEqual(loaded.Ignored, IgnoredKeys{Home: wantHome}) {
		t.Fatalf("Ignored = %#v; want home %#v", loaded.Ignored, wantHome)
	}
	if single, err := Parse(project, home); err != nil || !reflect.DeepEqual(single.Ignored, IgnoredKeys{Home: wantHome}) {
		t.Fatalf("Parse ignored = %#v, %v", single.Ignored, err)
	}
	for _, data := range []string{`{"typo":1`, `{"typo":null}`, `{"limits":{"typo":null}}`} {
		writeSettingsFile(t, shared, data)
		if cfg, err := Load(project); err == nil {
			t.Fatalf("%s: accepted %+v", data, cfg)
		}
	}
	checkProjectFileUnknownKeys(t, shared, project)
}

// Project file members other than project are ignored and listed as project keys, but still refuse null.
func checkProjectFileUnknownKeys(t *testing.T, shared, project string) {
	writeSettingsFile(t, shared, `{}`)
	for _, tc := range []struct{ name, data, key string }{
		{"project file top level key", `{"project":{"branch":"main"},"limits":{"no_progress_window":7}}`, "limits"},
		{"project file nested key", `{"project":{"branch":"main","landing":"pr"}}`, "project.landing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeSettingsFile(t, project, tc.data)
			cfg, err := Load(project)
			if err != nil || !reflect.DeepEqual(cfg.Ignored, IgnoredKeys{Project: []string{tc.key}}) || cfg.Limits.NoProgressWindow != 4 {
				t.Fatalf("%s: ignored=%#v limits=%+v err=%v", tc.data, cfg.Ignored, cfg.Limits, err)
			}
		})
	}
	for _, data := range []string{`{"project":{"branch":"main"},"limits":null}`, `{"project":{"branch":"main"},"limits":{"extra":null}}`} {
		writeSettingsFile(t, project, data)
		if cfg, err := Load(project); err == nil || !strings.Contains(err.Error(), "null") {
			t.Fatalf("%s: load=%+v err=%v", data, cfg.Ignored, err)
		}
		if cfg, err := ParseWith(project, []byte(data), nil); err == nil || !strings.Contains(err.Error(), "null") {
			t.Fatalf("%s: parse=%+v err=%v", data, cfg.Ignored, err)
		}
	}
}

func checkParseGateDefinition(t *testing.T) {
	for _, tc := range []struct {
		name, data string
		want       Gate
	}{
		{"commands", `{"commands":[["go","build","./..."],["go","test","./...","-count=1"]]}`, Gate{Commands: []GateCommand{{Argv: []string{"go", "build", "./..."}}, {Argv: []string{"go", "test", "./...", "-count=1"}}}}},
		{"object commands and paths", `{"commands":[["go","build","./..."],{"argv":["go","vet","./..."]},{"argv":["npm","--prefix","web","run","gate","--","lint","{changed-file}"],"paths":["web/**","!web/**/*.md","docs/"]}]}`, Gate{
			Commands: []GateCommand{
				{Argv: []string{"go", "build", "./..."}},
				{Argv: []string{"go", "vet", "./..."}},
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
		{"sources prepare tests and after_tests", `{"sources":{"roots":[".","web"],"exclude":["dist/","**/*.generated.go"]},"prepare":[{"argv":["npm","--prefix","web","ci"],"keys":["web/package-lock.json"],"outputs":["web/node_modules"]},{"argv":["uv","sync"],"keys":["uv.lock"],"outputs":["web/node_modules_extra",".venv"]}],"tests":[{"runner":"go","dir":".","args":["-race"],"include":["core/**"],"exclude":["core/testdata/**"],"config":["go.mod","go.sum"]},{"runner":"vitest","dir":"web","include":["src/**/*.test.{ts,tsx}"],"exclude":["src/**/*.browser.test.ts"],"config":["web/vitest.config.ts"],"unread":["web/src/**/*.css"]},{"runner":"node-test","dir":"web","include":["scripts/*.test.mjs"]},{"runner":"pytest","dir":"services/api","args":["-q"],"include":["tests/**"],"config":["services/api/pyproject.toml"]}],"commands":[{"argv":["go","build","./..."],"after_tests":false},{"argv":["npm","--prefix","web","run","e2e"],"paths":["web/**"],"after_tests":true},{"argv":["playwright","test"],"after_tests":true}]}`, Gate{
			Sources: &GateSources{Roots: []string{".", "web"}, Exclude: []string{"dist/", "**/*.generated.go"}},
			Prepare: []GatePrepare{
				{Argv: []string{"npm", "--prefix", "web", "ci"}, Keys: []string{"web/package-lock.json"}, Outputs: []string{"web/node_modules"}},
				{Argv: []string{"uv", "sync"}, Keys: []string{"uv.lock"}, Outputs: []string{"web/node_modules_extra", ".venv"}},
			},
			Tests: []GateTest{
				{Runner: "go", Dir: ".", Args: []string{"-race"}, Include: []string{"core/**"}, Exclude: []string{"core/testdata/**"}, Config: []string{"go.mod", "go.sum"}},
				{Runner: "vitest", Dir: "web", Include: []string{"src/**/*.test.{ts,tsx}"}, Exclude: []string{"src/**/*.browser.test.ts"}, Config: []string{"web/vitest.config.ts"}, Unread: []string{"web/src/**/*.css"}},
				{Runner: "node-test", Dir: "web", Include: []string{"scripts/*.test.mjs"}},
				{Runner: "pytest", Dir: "services/api", Args: []string{"-q"}, Include: []string{"tests/**"}, Config: []string{"services/api/pyproject.toml"}},
			},
			Commands: []GateCommand{
				{Argv: []string{"go", "build", "./..."}},
				{Argv: []string{"npm", "--prefix", "web", "run", "e2e"}, Paths: []string{"web/**"}, AfterTests: true},
				{Argv: []string{"playwright", "test"}, AfterTests: true},
			},
		}},
		{"tests only without commands", `{"tests":[{"runner":"go"}]}`, Gate{
			Tests: []GateTest{{Runner: "go"}},
		}},
		{"tests with empty commands", `{"tests":[{"runner":"pytest"}],"commands":[]}`, Gate{
			Tests: []GateTest{{Runner: "pytest"}},
		}},
		{"sources exclude only", `{"sources":{"exclude":["generated/**"]},"tests":[{"runner":"node-test"}]}`, Gate{
			Sources: &GateSources{Exclude: []string{"generated/**"}},
			Tests:   []GateTest{{Runner: "node-test"}},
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
			if !got.Equal(roundTrip) {
				t.Fatalf("Equal returned false for round-trip %#v", roundTrip)
			}
		})
	}
	checkGateMarshalAndMethods(t)
	for _, tc := range invalidGateDefinitions() {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseGate([]byte(tc.data))
			if err == nil {
				t.Fatalf("ParseGate(%s) succeeded: %#v", tc.data, got)
			}
			if tc.wantErr != "" && !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("ParseGate(%s) err = %q; want substring %q", tc.data, err.Error(), tc.wantErr)
			}
		})
	}
}

func checkGateMarshalAndMethods(t *testing.T) {
	t.Run("after_tests marshal form", func(t *testing.T) {
		short, err := json.Marshal(GateCommand{Argv: []string{"go", "build"}, AfterTests: false})
		if err != nil || string(short) != `["go","build"]` {
			t.Fatalf("marshal after_tests=false = %s, %v; want array form", short, err)
		}
		obj, err := json.Marshal(GateCommand{Argv: []string{"go", "build"}, AfterTests: true})
		if err != nil || string(obj) != `{"argv":["go","build"],"after_tests":true}` {
			t.Fatalf("marshal after_tests=true = %s, %v; want object form", obj, err)
		}
	})
	t.Run("UsesChanges and Equal", func(t *testing.T) {
		if (Gate{Commands: []GateCommand{{Argv: []string{"go", "build"}}}}).UsesChanges() {
			t.Fatal("plain command should not report UsesChanges")
		}
		if !(Gate{Tests: []GateTest{{Runner: "go"}}}).UsesChanges() {
			t.Fatal("tests-only gate must report UsesChanges")
		}
		base := Gate{
			Sources:  &GateSources{Roots: []string{"core"}, Exclude: []string{"dist/"}},
			Prepare:  []GatePrepare{{Argv: []string{"npm", "ci"}, Keys: []string{"package-lock.json"}, Outputs: []string{"node_modules"}}},
			Tests:    []GateTest{{Runner: "vitest", Dir: "web", Args: []string{"--bail"}, Include: []string{"src/**"}, Exclude: []string{"src/e2e/**"}, Config: []string{"web/vitest.config.ts"}}},
			Commands: []GateCommand{{Argv: []string{"go", "build"}, AfterTests: true}},
		}
		if !base.Equal(base) {
			t.Fatal("gate should equal itself")
		}
		for _, tc := range []struct {
			name string
			edit func(*Gate)
		}{
			{"nil sources", func(g *Gate) { g.Sources = nil }},
			{"sources roots", func(g *Gate) { g.Sources = &GateSources{Roots: []string{"web"}, Exclude: []string{"dist/"}} }},
			{"sources exclude", func(g *Gate) { g.Sources = &GateSources{Roots: []string{"core"}, Exclude: []string{"out/"}} }},
			{"prepare", func(g *Gate) {
				g.Prepare = []GatePrepare{{Argv: []string{"npm", "ci"}, Keys: []string{"lock"}, Outputs: []string{"node_modules"}}}
			}},
			{"tests runner", func(g *Gate) {
				g.Tests = []GateTest{{Runner: "node-test", Dir: "web", Args: []string{"--bail"}, Include: []string{"src/**"}, Exclude: []string{"src/e2e/**"}, Config: []string{"web/vitest.config.ts"}}}
			}},
			{"tests dir", func(g *Gate) {
				g.Tests = []GateTest{{Runner: "vitest", Dir: ".", Args: []string{"--bail"}, Include: []string{"src/**"}, Exclude: []string{"src/e2e/**"}, Config: []string{"web/vitest.config.ts"}}}
			}},
			{"tests config", func(g *Gate) {
				g.Tests = []GateTest{{Runner: "vitest", Dir: "web", Args: []string{"--bail"}, Include: []string{"src/**"}, Exclude: []string{"src/e2e/**"}}}
			}},
			{"tests unread", func(g *Gate) {
				g.Tests = []GateTest{{Runner: "vitest", Dir: "web", Args: []string{"--bail"}, Include: []string{"src/**"}, Exclude: []string{"src/e2e/**"}, Config: []string{"web/vitest.config.ts"}, Unread: []string{"web/src/**/*.css"}}}
			}},
			{"after_tests", func(g *Gate) { g.Commands = []GateCommand{{Argv: []string{"go", "build"}, AfterTests: false}} }},
		} {
			other := base
			tc.edit(&other)
			if base.Equal(other) {
				t.Fatalf("Gate.Equal returned true after changing %s", tc.name)
			}
		}
	})
}

type invalidGateCase struct{ name, data, wantErr string }

func invalidGateDefinitions() []invalidGateCase {
	return append(invalidGateCommandDefinitions(), invalidGateSchemaDefinitions()...)
}

func invalidGateCommandDefinitions() []invalidGateCase {
	const needCmd = "gate.commands must contain at least one command"
	return []invalidGateCase{
		{"missing commands", `{}`, needCmd},
		{"empty commands", `{"commands":[]}`, needCmd},
		{"empty argv", `{"commands":[[]]}`, ""},
		{"empty second argv", `{"commands":[["go"],[]]}`, ""},
		{"empty executable", `{"commands":[[""]]}`, ""},
		{"blank executable", `{"commands":[[" "]]}`, ""},
		{"object missing argv", `{"commands":[{"paths":["web/**"]}]}`, ""},
		{"object empty argv", `{"commands":[{"argv":[]}]}`, ""},
		{"object empty paths", `{"commands":[{"argv":["go"],"paths":[]}]}`, ""},
		{"object null paths", `{"commands":[{"argv":["go"],"paths":null}]}`, ""},
		{"object null after_tests", `{"commands":[{"argv":["go"],"after_tests":null}]}`, ""},
		{"object string after_tests", `{"commands":[{"argv":["go"],"after_tests":"true"}]}`, ""},
		{"object blank path", `{"commands":[{"argv":["go"],"paths":[" "]}]}`, ""},
		{"object bare negation", `{"commands":[{"argv":["go"],"paths":["!"]}]}`, ""},
		{"object double negation", `{"commands":[{"argv":["go"],"paths":["!!web/**"]}]}`, ""},
		{"object absolute path", `{"commands":[{"argv":["go"],"paths":["/web/**"]}]}`, ""},
		{"object backslash path", `{"commands":[{"argv":["go"],"paths":["web\\**"]}]}`, ""},
		{"object parent segment", `{"commands":[{"argv":["go"],"paths":["web/../other"]}]}`, ""},
		{"object bad glob", `{"commands":[{"argv":["go"],"paths":["web/[a-"]}]}`, ""},
		{"junit empty", `{"commands":[{"argv":["go"],"junit":{}}]}`, ""},
		{"junit null", `{"commands":[{"argv":["go"],"junit":null}]}`, ""},
		{"junit missing path", `{"commands":[{"argv":["go"],"junit":{"root":"web"}}]}`, ""},
		{"junit blank path", `{"commands":[{"argv":["go"],"junit":{"path":" "}}]}`, ""},
		{"junit abs path", `{"commands":[{"argv":["go"],"junit":{"path":"/a.xml"}}]}`, ""},
		{"junit backslash path", `{"commands":[{"argv":["go"],"junit":{"path":"a\\b.xml"}}]}`, ""},
		{"junit parent path", `{"commands":[{"argv":["go"],"junit":{"path":"../a.xml"}}]}`, ""},
		{"junit trailing slash path", `{"commands":[{"argv":["go"],"junit":{"path":"dir/"}}]}`, ""},
		{"junit drive path", `{"commands":[{"argv":["go"],"junit":{"path":"C:/a.xml"}}]}`, ""},
		{"junit blank root", `{"commands":[{"argv":["go"],"junit":{"path":"a.xml","root":" "}}]}`, ""},
		{"junit abs root", `{"commands":[{"argv":["go"],"junit":{"path":"a.xml","root":"/web"}}]}`, ""},
		{"junit parent root", `{"commands":[{"argv":["go"],"junit":{"path":"a.xml","root":"web/.."}}]}`, ""},
		{"junit backslash root", `{"commands":[{"argv":["go"],"junit":{"path":"a.xml","root":"web\\e2e"}}]}`, ""},
		{"junit trailing slash root", `{"commands":[{"argv":["go"],"junit":{"path":"a.xml","root":"web/"}}]}`, ""},
		{"junit null root", `{"commands":[{"argv":["go"],"junit":{"path":"a.xml","root":null}}]}`, ""},
		{"string command", `{"commands":["go"]}`, ""},
		{"NUL argument", `{"commands":[["go","\u0000"]]}`, ""},
		{"null commands", `{"commands":null}`, ""},
		{"null argv", `{"commands":[null]}`, ""},
		{"null argument", `{"commands":[["go",null]]}`, ""},
		{"null object", `null`, ""},
		{"array", `[]`, ""},
		{"malformed JSON", `{"commands":`, ""},
		{"trailing JSON", `{"commands":[["go"]]} {}`, ""},
	}
}

func invalidGateSchemaDefinitions() []invalidGateCase {
	const needCmd = "gate.commands must contain at least one command"
	return []invalidGateCase{
		{"empty tests only", `{"tests":[]}`, needCmd},
		{"empty tests and commands", `{"tests":[],"commands":[]}`, needCmd},
		{"sources only without commands or tests", `{"sources":{"roots":["core"]}}`, needCmd},
		{"prepare only without commands or tests", `{"prepare":[{"argv":["npm","ci"],"keys":["package-lock.json"],"outputs":["node_modules"]}]}`, needCmd},
		{"empty prepare slice", `{"prepare":[],"commands":[["go"]]}`, ""},
		{"empty tests slice with commands", `{"tests":[],"commands":[["go"]]}`, ""},
		{"sources null", `{"sources":null,"commands":[["go"]]}`, ""},
		{"sources empty object", `{"sources":{},"commands":[["go"]]}`, ""},
		{"sources empty roots", `{"sources":{"roots":[]},"commands":[["go"]]}`, ""},
		{"sources empty exclude", `{"sources":{"exclude":[]},"commands":[["go"]]}`, ""},
		{"sources roots with empty exclude", `{"sources":{"roots":["core"],"exclude":[]},"commands":[["go"]]}`, ""},
		{"sources abs root", `{"sources":{"roots":["/core"]},"commands":[["go"]]}`, ""},
		{"sources parent root", `{"sources":{"roots":["../core"]},"commands":[["go"]]}`, ""},
		{"sources trailing slash root", `{"sources":{"roots":["core/"]},"commands":[["go"]]}`, ""},
		{"sources negated exclude", `{"sources":{"exclude":["!dist/**"]},"commands":[["go"]]}`, ""},
		{"sources padded negated exclude", `{"sources":{"exclude":[" !dist/**"]},"commands":[["go"]]}`, ""},
		{"sources drive exclude", `{"sources":{"exclude":["C:/dist/**"]},"commands":[["go"]]}`, ""},
		{"sources bad glob exclude", `{"sources":{"exclude":["dist/[a-"]},"commands":[["go"]]}`, ""},
		{"prepare null", `{"prepare":null,"commands":[["go"]]}`, ""},
		{"prepare empty argv", `{"prepare":[{"argv":[],"keys":["a"],"outputs":["b"]}],"commands":[["go"]]}`, ""},
		{"prepare blank executable", `{"prepare":[{"argv":[" "],"keys":["a"],"outputs":["b"]}],"commands":[["go"]]}`, ""},
		{"prepare NUL arg", `{"prepare":[{"argv":["npm","\u0000"],"keys":["a"],"outputs":["b"]}],"commands":[["go"]]}`, ""},
		{"prepare changed-file placeholder", `{"prepare":[{"argv":["npm","{changed-file}"],"keys":["a"],"outputs":["b"]}],"commands":[["go"]]}`, ""},
		{"prepare empty keys", `{"prepare":[{"argv":["npm"],"keys":[],"outputs":["b"]}],"commands":[["go"]]}`, ""},
		{"prepare empty outputs", `{"prepare":[{"argv":["npm"],"keys":["a"],"outputs":[]}],"commands":[["go"]]}`, ""},
		{"prepare dot key", `{"prepare":[{"argv":["npm"],"keys":["."],"outputs":["b"]}],"commands":[["go"]]}`, ""},
		{"prepare dot output", `{"prepare":[{"argv":["npm"],"keys":["a"],"outputs":["."]}],"commands":[["go"]]}`, ""},
		{"prepare git key", `{"prepare":[{"argv":["npm"],"keys":[".git/config"],"outputs":["b"]}],"commands":[["go"]]}`, ""},
		{"prepare theora key", `{"prepare":[{"argv":["npm"],"keys":["sub/.theora/lock"],"outputs":["b"]}],"commands":[["go"]]}`, ""},
		{"prepare git output", `{"prepare":[{"argv":["npm"],"keys":["a"],"outputs":[".git/hooks"]}],"commands":[["go"]]}`, ""},
		{"prepare theora output", `{"prepare":[{"argv":["npm"],"keys":["a"],"outputs":["sub/.theora/out"]}],"commands":[["go"]]}`, ""},
		{"prepare duplicate outputs", `{"prepare":[{"argv":["npm"],"keys":["a"],"outputs":["web/node_modules","web/node_modules"]}],"commands":[["go"]]}`, ""},
		{"prepare nested outputs same item", `{"prepare":[{"argv":["npm"],"keys":["a"],"outputs":["web","web/node_modules"]}],"commands":[["go"]]}`, ""},
		{"prepare nested outputs cross item descendant first", `{"prepare":[{"argv":["npm"],"keys":["a"],"outputs":["web/node_modules"]},{"argv":["uv"],"keys":["b"],"outputs":["web"]}],"commands":[["go"]]}`, ""},
		{"prepare nested outputs cross item ancestor first", `{"prepare":[{"argv":["npm"],"keys":["a"],"outputs":["web"]},{"argv":["uv"],"keys":["b"],"outputs":["web/node_modules"]}],"commands":[["go"]]}`, ""},
		{"tests null", `{"tests":null,"commands":[["go"]]}`, ""},
		{"tests missing runner", `{"tests":[{}]}`, ""},
		{"tests unsupported runner", `{"tests":[{"runner":"jest"}]}`, ""},
		{"tests uppercase runner", `{"tests":[{"runner":"Go"}]}`, ""},
		{"tests blank dir", `{"tests":[{"runner":"go","dir":" "}]}`, ""},
		{"tests abs dir", `{"tests":[{"runner":"go","dir":"/web"}]}`, ""},
		{"tests trailing slash dir", `{"tests":[{"runner":"go","dir":"web/"}]}`, ""},
		{"tests parent dir", `{"tests":[{"runner":"go","dir":"../web"}]}`, ""},
		{"tests empty args", `{"tests":[{"runner":"go","args":[]}]}`, ""},
		{"tests NUL args", `{"tests":[{"runner":"go","args":["-v","\u0000"]}]}`, ""},
		{"tests empty include", `{"tests":[{"runner":"go","include":[]}]}`, ""},
		{"tests empty exclude", `{"tests":[{"runner":"go","exclude":[]}]}`, ""},
		{"tests empty config", `{"tests":[{"runner":"go","config":[]}]}`, ""},
		{"tests empty unread", `{"tests":[{"runner":"vitest","unread":[]}]}`, "gate.tests[0].unread must not be empty"},
		{"tests negated include", `{"tests":[{"runner":"vitest","include":["!src/**"]}]}`, ""},
		{"tests negated exclude", `{"tests":[{"runner":"vitest","exclude":["!src/**"]}]}`, ""},
		{"tests negated config", `{"tests":[{"runner":"vitest","config":["!vitest.config.ts"]}]}`, ""},
		{"tests negated unread", `{"tests":[{"runner":"vitest","unread":["!web/src/**/*.css"]}]}`, "negation pattern"},
		{"tests bad glob include", `{"tests":[{"runner":"vitest","include":["src/[a-"]}]}`, ""},
		{"tests bad glob unread", `{"tests":[{"runner":"vitest","unread":["web/src/[a-"]}]}`, "invalid glob"},
		{"tests abs unread", `{"tests":[{"runner":"vitest","unread":["/web/src/**/*.css"]}]}`, "repository-relative"},
		{"tests null unread", `{"tests":[{"runner":"vitest","unread":null}]}`, ""},
	}
}

func checkParseGateIgnoredKeys(t *testing.T) {
	for _, tc := range []struct {
		name, data, clean string
		want              []string
	}{
		{"top-level unread", `{"unread":["*.md"],"commands":[["go"]]}`, `{"commands":[["go"]]}`, []string{"unread"}},
		{"unknown affected key", `{"affected":["go","run","./selector"],"commands":[["go"]]}`, `{"commands":[["go"]]}`, []string{"affected"}},
		{"unknown key", `{"commands":[["go"]],"unknown":1}`, `{"commands":[["go"]]}`, []string{"unknown"}},
		{"timeout key", `{"commands":[["go"]],"timeout":"30m"}`, `{"commands":[["go"]]}`, []string{"timeout"}},
		{"object unknown key", `{"commands":[{"argv":["go"],"unknown":1}]}`, `{"commands":[{"argv":["go"]}]}`, []string{"commands[0].unknown"}},
		{"junit unknown key", `{"commands":[{"argv":["go"],"junit":{"path":"a.xml","extra":1}}]}`, `{"commands":[{"argv":["go"],"junit":{"path":"a.xml"}}]}`, []string{"commands[0].junit.extra"}},
		{"sources unknown key", `{"sources":{"roots":["core"],"extra":1},"commands":[["go"]]}`, `{"sources":{"roots":["core"]},"commands":[["go"]]}`, []string{"sources.extra"}},
		{"prepare unknown key", `{"prepare":[{"argv":["npm"],"keys":["a"],"outputs":["b"],"extra":1}],"commands":[["go"]]}`, `{"prepare":[{"argv":["npm"],"keys":["a"],"outputs":["b"]}],"commands":[["go"]]}`, []string{"prepare[0].extra"}},
		{"tests unknown key", `{"tests":[{"runner":"go","extra":1}]}`, `{"tests":[{"runner":"go"}]}`, []string{"tests[0].extra"}},
		{"document order across sections", `{
			"unread": {"nested": 1},
			"sources": {"roots": ["core"], "extra_src": true},
			"prepare": [{"argv": ["npm"], "keys": ["a"], "outputs": ["b"], "extra_prep": 2}],
			"tests": [{"runner": "go", "extra_test": 3}],
			"commands": [["go", "build"], {"argv": ["go", "vet"], "extra_cmd": 4, "junit": {"path": "a.xml", "extra_junit": 5}}],
			"ignored": ["x"]
		}`, `{
			"sources": {"roots": ["core"]},
			"prepare": [{"argv": ["npm"], "keys": ["a"], "outputs": ["b"]}],
			"tests": [{"runner": "go"}],
			"commands": [["go", "build"], {"argv": ["go", "vet"], "junit": {"path": "a.xml"}}]
		}`, []string{"unread", "sources.extra_src", "prepare[0].extra_prep", "tests[0].extra_test", "commands[1].extra_cmd", "commands[1].junit.extra_junit", "ignored"}},
		{"case-different known key", `{"Commands":[{"Argv":["go"]}]}`, `{"commands":[["go"]]}`, nil},
		{"case-different known key with unknown child", `{"Commands":[{"Argv":["go"],"Extra":1}]}`, `{"commands":[["go"]]}`, []string{"Commands[0].Extra"}},
		{"no unknown keys", `{"commands":[["go"]]}`, `{"commands":[["go"]]}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseGate([]byte(tc.data))
			if err != nil {
				t.Fatalf("ParseGate(%s) err = %v", tc.data, err)
			}
			clean, err := ParseGate([]byte(tc.clean))
			if err != nil {
				t.Fatalf("ParseGate(clean %s) err = %v", tc.clean, err)
			}
			if !got.Equal(clean) {
				t.Fatalf("Gate.Equal = false; got %#v, clean %#v", got, clean)
			}
			if !reflect.DeepEqual(got.Ignored, tc.want) {
				t.Fatalf("Gate.Ignored = %#v; want %#v", got.Ignored, tc.want)
			}
		})
	}
}
