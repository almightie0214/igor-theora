package main

import (
	"os/exec"
	"testing"
)

func TestConsoleProjectNavigation(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal("project navigation JS requires node:", err)
	}
	cmd := exec.Command(node, "console_project_route_test.mjs")
	cmd.Dir = consoleModuleDir(t, "console_project_route_test.mjs")
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
}
