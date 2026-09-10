//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func (f *sessionFixture) browser(t *testing.T, phase string, input map[string]any) {
	t.Helper()
	input["phase"], input["origin"], input["token"] = phase, f.server.Origin, f.token
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", filepath.Join("..", "..", "web", "test-development-browser.mjs"))
	cmd.Stdin = bytes.NewReader(raw)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err = cmd.Run(); err != nil {
		t.Fatalf("native browser %s: %v\n%s", phase, err, stderr.String())
	}
	if !json.Valid(stdout.Bytes()) {
		t.Fatal("native browser receipt invalid")
	}
	if err = os.WriteFile(filepath.Join(os.Getenv("TASK_TMP"), "browser-"+phase+".json"), stdout.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}
