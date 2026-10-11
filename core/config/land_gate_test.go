package config

import (
	"path/filepath"
	"testing"
)

func TestConfigLandGateDefaultTrue(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	for _, tc := range []struct {
		data string
		want bool
	}{
		{`{}`, true},
		{`{"limits":{"max_attempts":3}}`, true},
		{`{"limits":{"land_gate":true}}`, true},
		{`{"limits":{"land_gate":false}}`, false},
		{`{"limits":{"land_gate":false,"shared_paths":["docs/","theora.budget.json"]}}`, false},
	} {
		got, err := Parse(path, []byte(tc.data))
		if err != nil || got.Limits.LandGate != tc.want {
			t.Fatalf("Parse(%s) land gate = %v, %v; want %v", tc.data, got.Limits.LandGate, err, tc.want)
		}
		if len(got.Limits.SharedPaths) != 2 || got.Limits.SharedPaths[0] != "docs/" || got.Limits.SharedPaths[1] != "theora.budget.json" {
			t.Fatalf("Parse(%s) shared paths = %v", tc.data, got.Limits.SharedPaths)
		}
		if err := Save(path, got); err != nil {
			t.Fatal(err)
		}
		again, err := Load(path)
		if err != nil || again.Limits.LandGate != tc.want {
			t.Fatalf("round trip land gate = %v, %v", again.Limits.LandGate, err)
		}
		if len(again.Limits.SharedPaths) != 2 || again.Limits.SharedPaths[0] != "docs/" || again.Limits.SharedPaths[1] != "theora.budget.json" {
			t.Fatalf("round trip shared paths = %v", again.Limits.SharedPaths)
		}
	}
	for _, value := range []string{`null`, `"false"`, `0`, `[]`, `{}`} {
		if _, err := Parse(path, []byte(`{"limits":{"land_gate":`+value+`}}`)); err == nil {
			t.Fatalf("accepted land_gate=%s", value)
		}
	}
}
