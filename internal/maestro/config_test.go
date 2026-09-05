package maestro

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestResolveConfigNormalizesExplicitPaths(t *testing.T) {
	bridgePath := filepath.Join(t.TempDir(), "bridge-file")
	if err := os.WriteFile(bridgePath, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	dataPath := filepath.Join("relative", "data")

	config, err := ResolveConfig(bridgePath, dataPath)
	if err != nil {
		t.Fatalf("ResolveConfig() error = %v", err)
	}
	wantBridge, _ := filepath.Abs(bridgePath)
	wantData, _ := filepath.Abs(dataPath)
	if config.BridgeBin != filepath.Clean(wantBridge) {
		t.Fatalf("BridgeBin = %q, want %q", config.BridgeBin, filepath.Clean(wantBridge))
	}
	if config.DataDir != filepath.Clean(wantData) {
		t.Fatalf("DataDir = %q, want %q", config.DataDir, filepath.Clean(wantData))
	}
}

func TestResolveBridgePathUsesExecutableSibling(t *testing.T) {
	directory := t.TempDir()
	name := "bridge"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	bridgePath := filepath.Join(directory, name)
	if err := os.WriteFile(bridgePath, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}

	resolved, err := resolveBridgePath("", filepath.Join(directory, "maestro"))
	if err != nil {
		t.Fatalf("resolveBridgePath() error = %v", err)
	}
	if resolved != filepath.Clean(bridgePath) {
		t.Fatalf("resolved path = %q, want %q", resolved, filepath.Clean(bridgePath))
	}
}

func TestResolveConfigRejectsNonRegularBridge(t *testing.T) {
	_, err := ResolveConfig(t.TempDir(), t.TempDir())
	if err == nil {
		t.Fatal("ResolveConfig() accepted a directory as bridge binary")
	}
}
