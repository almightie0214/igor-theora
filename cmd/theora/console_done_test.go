package main

import (
	"os/exec"
	"testing"
)

func TestConsoleDoneViews(t *testing.T) {
	// Real read-only multi-project APIs: filtering before 50-row pagination,
	// closed Goals, grouped page boundaries and stable instant ordering.
	t.Run("API", TestConsoleProjectDonePage)
	runDoneScript(t, "done-views")
	// Real browser modules, HTTP and DOM, isolated store and browser profile.
	runTableConsole(t, "done")
}

func TestConsoleDoneTime(t *testing.T) {
	runDoneScript(t, "done-time")
}

func runDoneScript(t *testing.T, mode string) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "console_project_route_test.mjs", mode)
	cmd.Dir = consoleModuleDir(t, "console_project_route_test.mjs")
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
}
