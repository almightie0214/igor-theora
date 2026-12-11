package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// linkCases makes the paths the file view must refuse and those it reads through a
// link to dir/sub/ok.txt: FIFOs and devices, directly and behind links, and a loop.
func linkCases(t *testing.T, dir string) (refused, readable []string) {
	t.Helper()
	if out, err := exec.Command("mkfifo", filepath.Join(dir, "pipe")).CombinedOutput(); err != nil {
		t.Fatalf("mkfifo: %v %s", err, out)
	}
	for name, target := range map[string]string{"pipe-link": "pipe", "devices": "/dev", "loop": "loop", "ok-link": "sub/ok.txt"} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	at := func(parts ...string) string { return filepath.Join(append([]string{dir}, parts...)...) }
	return []string{at("pipe"), "/dev/zero", at("pipe-link"), at("devices", "zero"), at("loop")}, []string{at("ok-link")}
}
