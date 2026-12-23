package main_test

import (
	"os"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

const editionChoice = "Use the short title"

func consoleChoice() codex.Item {
	return testdir.Call("decide", "situation", "Editing the note", "choice", editionChoice, "reason", "Match the house style")
}

// Behavior 73: only news gets a new marker, and only successful status output consumes it.
func TestConsoleStatusReadsDecisions(t *testing.T) {
	t.Parallel()
	j := consoleNewJob(t)
	j.plan = []codex.Item{consoleChoice()}
	j.finish()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := writer.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	cmd := childCLI(t, j.home, j.profile, "", "status", j.id)
	cmd.Stdout = writer
	if err := cmd.Run(); err == nil {
		t.Fatal("status reported success writing to a closed pipe")
	}
	for _, wantNew := range []bool{true, false} {
		out, err := childCLI(t, j.home, j.profile, "", "status", j.id).CombinedOutput()
		if err != nil {
			t.Fatalf("status: %v: %s", err, out)
		}
		var decision, landing bool
		for line := range strings.SplitSeq(string(out), "\n") {
			if strings.Contains(line, editionChoice) {
				decision = !strings.Contains(line, "[새]")
			}
			if strings.Contains(line, "착륙 →") {
				landing = strings.Contains(line, "[새]") == wantNew
			}
		}
		if !decision || !landing {
			t.Fatalf("expected only landing to have new=%v: %s", wantNew, out)
		}
	}
}
