package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParseGate(t *testing.T) {
	for _, tc := range []struct {
		name, data string
		want       Gate
	}{
		{"explicit timeout", `{"commands":[["go","build","./..."],["go","test","./...","-count=1"]],"timeout":"7m"}`, Gate{Commands: [][]string{{"go", "build", "./..."}, {"go", "test", "./...", "-count=1"}}, Timeout: Duration(7 * time.Minute)}},
		{"affected", `{"affected":["go","run","./cmd/affected"],"commands":[["go","test","{affected}"]]}`, Gate{Affected: []string{"go", "run", "./cmd/affected"}, Commands: [][]string{{"go", "test", "{affected}"}}, Timeout: Duration(30 * time.Minute)}},
		{"default timeout", `{"commands":[["go","test","./..."]]}`, Gate{Commands: [][]string{{"go", "test", "./..."}}, Timeout: Duration(30 * time.Minute)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseGate([]byte(tc.data))
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParseGate = %#v, %v; want %#v", got, err, tc.want)
			}
		})
	}
	for _, tc := range []struct{ name, data string }{
		{"missing commands", `{}`},
		{"placeholder without selector", `{"commands":[["go","test","{affected}"]]}`},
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
		{"NUL argument", `{"commands":[["go","\u0000"]]}`},
		{"null commands", `{"commands":null}`},
		{"null argv", `{"commands":[null]}`},
		{"null argument", `{"commands":[["go",null]]}`},
		{"null timeout", `{"commands":[["go"]],"timeout":null}`},
		{"invalid timeout", `{"commands":[["go"]],"timeout":"never"}`},
		{"numeric timeout", `{"commands":[["go"]],"timeout":30}`},
		{"zero timeout", `{"commands":[["go"]],"timeout":"0s"}`},
		{"negative timeout", `{"commands":[["go"]],"timeout":"-1s"}`},
		{"null object", `null`},
		{"array", `[]`},
		{"malformed JSON", `{"commands":`},
		{"trailing JSON", `{"commands":[["go"]]} {}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := ParseGate([]byte(tc.data)); err == nil {
				t.Fatalf("ParseGate(%s) succeeded: %#v", tc.data, got)
			}
		})
	}
}

// These errors exercise the validation attached to Gate.Affected in ParseGate.
func TestParseGateAffectedErrors(t *testing.T) {
	for _, tc := range []struct {
		name, data, want string
	}{
		{"missing selector", `{"commands":[["go","build"],["go","test","{affected}"]]}`, "gate.json: {affected} without affected"},
		{"empty selector", `{"affected":[],"commands":[["go"]]}`, "gate.affected[0] must contain an executable"},
		{"blank selector", `{"affected":[" "],"commands":[["go"]]}`, "gate.affected[0] must contain an executable"},
		{"NUL selector", `{"affected":["go","\u0000"],"commands":[["go"]]}`, "gate.affected[0] must not contain NUL"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseGate([]byte(tc.data))
			if err == nil || err.Error() != tc.want {
				t.Fatalf("ParseGate(%s) = %#v, %v; want error %q", tc.data, got, err, tc.want)
			}
			if !reflect.DeepEqual(got, Gate{}) {
				t.Fatalf("invalid gate returned: %#v", got)
			}
		})
	}
}

func TestConfigRejectsGateKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{
		`{"gate":{"commands":[["go","test","./..."]],"timeout":"30m"}}`,
		`{"gate":{}}`, `{"gate":null}`, `{"gate":false}`, `{"Gate":{}}`,
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "gate는 theora.gate.json으로 옮겨졌다") {
			t.Fatalf("Load(%s) error = %v", data, err)
		}
	}
}
