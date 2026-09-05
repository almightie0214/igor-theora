package bridge

import (
	"path/filepath"
	"testing"
)

func TestResolveConfigRequiresAndNormalizesChildArguments(t *testing.T) {
	config, err := ResolveConfig("relative-data", "0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatalf("ResolveConfig() error = %v", err)
	}
	wantData, _ := filepath.Abs("relative-data")
	if config.DataDir != filepath.Clean(wantData) {
		t.Fatalf("DataDir = %q, want %q", config.DataDir, filepath.Clean(wantData))
	}
	if config.SpawnID != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("SpawnID = %q", config.SpawnID)
	}
}

func TestResolveConfigRejectsInvalidChildArguments(t *testing.T) {
	tests := []struct {
		name    string
		dataDir string
		spawnID string
	}{
		{name: "missing data directory", spawnID: "0123456789abcdef0123456789abcdef"},
		{name: "missing spawn identity", dataDir: "data"},
		{name: "uppercase spawn identity", dataDir: "data", spawnID: "0123456789ABCDEF0123456789ABCDEF"},
		{name: "short spawn identity", dataDir: "data", spawnID: "0123456789abcdef"},
		{name: "non hexadecimal identity", dataDir: "data", spawnID: "gggggggggggggggggggggggggggggggg"},
		{name: "nul data path", dataDir: "bad\x00path", spawnID: "0123456789abcdef0123456789abcdef"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := ResolveConfig(test.dataDir, test.spawnID); err == nil {
				t.Fatal("ResolveConfig() accepted invalid arguments")
			}
		})
	}
}
