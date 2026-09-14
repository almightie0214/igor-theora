package main

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestConsoleSupervisesRealBridge(t *testing.T) {
	name := "bridge"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binary := filepath.Join(t.TempDir(), name)
	if output, err := exec.Command("go", "build", "-o", binary, "../bridge").CombinedOutput(); err != nil {
		t.Fatalf("build Bridge: %v: %s", err, output)
	}
	t.Setenv("THEORA_LOG_FORMAT", "text")
	var output bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if code := runWithContext(ctx, []string{"--bridge-bin", binary, "--data-dir", t.TempDir()}, &output); code != 0 {
		t.Fatalf("exit %d: %s", code, output.String())
	}
	text := output.String()
	for _, want := range []string{"[maestro]", "[bridge] Bridge ready", "Bridge stopped"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q: %s", want, text)
		}
	}
	for _, unwanted := range []string{"Bridge heartbeat", "Bridge log rejected", `{"time":`, "\x1b["} {
		if strings.Contains(text, unwanted) {
			t.Errorf("unexpected %q: %s", unwanted, text)
		}
	}
	t.Log(text)
}
