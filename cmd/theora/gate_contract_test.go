package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func caseGateCommandWithoutFile(t *testing.T) {
	t.Run("native GOROOT", checkNativeGoRoot)
	t.Run("native GOROOT failures", checkNativeGoRootFailures)
	testHome(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := t.TempDir()
	code, out, stderr := invoke(t, dir, "gate")
	if code != 0 || out != "theora.gate.json 없음: 검사 없음\n" || stderr != "" {
		t.Fatalf("absent gate: %d %q %q", code, out, stderr)
	}
	for _, data := range []string{`{`, `{"commands":[]}`} {
		writeTestFile(t, filepath.Join(dir, "theora.gate.json"), data)
		code, out, stderr = invoke(t, dir, "gate")
		if code != 2 || out != "" || !strings.Contains(stderr, "parse theora.gate.json") {
			t.Fatalf("invalid gate: %d %q %q", code, out, stderr)
		}
	}
}
