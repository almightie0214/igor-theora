package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirtyWaitConfigExitsTwo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"dirty_poll_interval", "dirty_wait_limit"} {
		if err := os.WriteFile(path, []byte(`{"limits":{"`+key+`":"30s"}}`), 0600); err != nil {
			t.Fatal(err)
		}
		for _, command := range []string{"run", "status", "ui"} {
			code, _, stderr := invoke(t, dir, command)
			if code != 2 || !strings.Contains(stderr, "limits.dirty_poll_interval·dirty_wait_limit는 지운다") {
				t.Fatalf("%s: exit %d, %s", command, code, stderr)
			}
		}
	}
}
