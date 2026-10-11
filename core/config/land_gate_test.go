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
	} {
		got, err := Parse(path, []byte(tc.data))
		if err != nil || got.Limits.LandGate != tc.want {
			t.Fatalf("Parse(%s) land gate = %v, %v; want %v", tc.data, got.Limits.LandGate, err, tc.want)
		}
		if err := Save(path, got); err != nil {
			t.Fatal(err)
		}
		again, err := Load(path)
		if err != nil || again.Limits.LandGate != tc.want {
			t.Fatalf("round trip land gate = %v, %v", again.Limits.LandGate, err)
		}
	}
	for _, value := range []string{`null`, `"false"`, `0`, `[]`, `{}`} {
		if _, err := Parse(path, []byte(`{"limits":{"land_gate":`+value+`}}`)); err == nil {
			t.Fatalf("accepted land_gate=%s", value)
		}
	}
}
