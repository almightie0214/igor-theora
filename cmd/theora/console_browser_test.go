package main

import (
	"os/exec"
	"testing"
)

func runConsoleBrowser(t *testing.T, dir, script string, args ...string) {
	cmd := exec.CommandContext(contractContext(t), "node", append([]string{script}, args...)...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatalf("%s: %v", script, err)
	}
}
