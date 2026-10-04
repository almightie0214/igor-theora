package maestro

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestResolveConfigNormalizesExplicitPaths(t *testing.T) {
	bridgePath := filepath.Join(t.TempDir(), "bridge-file")
	if err := os.WriteFile(bridgePath, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	dataPath := filepath.Join("relative", "data")

	config, err := ResolveConfig(bridgePath, dataPath, DefaultPeerRequestTimeout)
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
	if config.PeerRequestTimeout != 30*time.Second {
		t.Fatalf("default peer request timeout = %v", config.PeerRequestTimeout)
	}
}

func TestResolveConfigPeerRequestTimeout(t *testing.T) {
	bridgePath := filepath.Join(t.TempDir(), "bridge-file")
	if err := os.WriteFile(bridgePath, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, duration := range []time.Duration{-time.Second, 0, 37 * time.Second} {
		config, err := ResolveConfig(bridgePath, t.TempDir(), duration)
		if duration <= 0 {
			if err == nil {
				t.Fatalf("accepted timeout %v", duration)
			}
		} else if err != nil || config.PeerRequestTimeout != duration {
			t.Fatalf("timeout = %v, error = %v", config.PeerRequestTimeout, err)
		}
	}
}

func TestResolveBridgePathUsesExecutableSibling(t *testing.T) {
	directory := t.TempDir()
	name := "IgorTheora"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	bridgePath := filepath.Join(directory, name)
	if err := os.WriteFile(bridgePath, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}

	resolved, err := resolveBridgePath("", filepath.Join(directory, "IgorTheoraMaestro"))
	if err != nil {
		t.Fatalf("resolveBridgePath() error = %v", err)
	}
	if resolved != filepath.Clean(bridgePath) {
		t.Fatalf("resolved path = %q, want %q", resolved, filepath.Clean(bridgePath))
	}
}

func TestResolveConfigRejectsNonRegularBridge(t *testing.T) {
	_, err := ResolveConfig(t.TempDir(), t.TempDir(), DefaultPeerRequestTimeout)
	if err == nil {
		t.Fatal("ResolveConfig() accepted a directory as bridge binary")
	}
}
