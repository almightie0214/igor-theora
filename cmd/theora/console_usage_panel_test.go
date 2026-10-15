package main

import (
	"os/exec"
	"testing"
)

func TestConsoleUsagePanelJS(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal("usage panel JS requires node:", err)
	}
	cmd := exec.Command(node, "console_usage_panel_test.mjs")
	cmd.Dir = consoleModuleDir(t, "console_usage_panel_test.mjs")
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
}
