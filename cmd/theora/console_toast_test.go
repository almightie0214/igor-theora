package main

import (
	"os/exec"
	"testing"
)

func TestConsoleToastJS(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal("toast JS requires node:", err)
	}
	cmd := exec.Command(node, "console_toast_test.mjs")
	cmd.Dir = consoleModuleDir(t, "console_toast_test.mjs", "console_project_route_test.mjs")
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
}
