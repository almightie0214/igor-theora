package main

import (
	"os/exec"
	"testing"
)

// Execute the shipped controller and geometry against isolated project responses.
// These checks measure behavior, not browser layout or operational user results.
func TestConsoleProjectViews(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal("project view JS requires node:", err)
	}
	for _, fixture := range []string{"console_project_route_test.mjs", "console_graph_test.mjs"} {
		t.Run(fixture, func(t *testing.T) {
			cmd := exec.Command(node, fixture)
			cmd.Dir = consoleModuleDir(t, fixture)
			output, err := cmd.CombinedOutput()
			t.Log(string(output))
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
