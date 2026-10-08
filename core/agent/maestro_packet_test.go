package agent

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestMaestroPacketOrderAndBounds(t *testing.T) {
	t.Parallel()
	packet := BuildMaestroPacket(MaestroPacketInput{GoalTitle: "Goal title", GoalSpec: "Goal spec", GoalJSON: `{"id":"g","tasks":[]}`,
		TaskID: "t", TaskTitle: "Task", TaskSpec: "Task spec", Status: "blocked", Attempt: 2, BlockedReason: "budget_exhausted",
		History: "history", LastFailure: strings.Repeat("질문", 20000), Salvage: strings.Repeat("변경", 50000), Usage: "usage", OperatorMessages: "message", MaestroSoFar: "result"})
	headings := []string{"# Goal", "# Task", "# History", "# Last failure", "# Salvage", "# Usage", "# Operator messages", "# Maestro so far", "# Finish"}
	previous := -1
	for _, heading := range headings {
		at := strings.Index(packet, heading)
		if at <= previous {
			t.Fatalf("section order broken at %s", heading)
		}
		previous = at
	}
	for _, section := range []struct {
		start, end string
		limit      int
	}{{"# Last failure\n\n", "\n\n# Salvage", 64 * 1024}, {"# Salvage\n\n", "\n\n# Usage", 200 * 1024}} {
		at := strings.Index(packet, section.start) + len(section.start)
		text := packet[at : at+strings.Index(packet[at:], section.end)]
		if len(text) > section.limit || !utf8.ValidString(text) || !strings.HasSuffix(text, "[truncated]") {
			t.Fatalf("section %s: bytes=%d valid=%v", section.start, len(text), utf8.ValidString(text))
		}
	}
	if !strings.Contains(packet, `{"id":"g","tasks":[]}`) {
		t.Fatal("full Goal JSON missing")
	}
	packet = BuildMaestroPacket(MaestroPacketInput{Status: "running", LastFailure: "old failure"})
	if strings.Contains(packet, "# Last failure") || strings.Contains(packet, "# Salvage") {
		t.Fatal("unexpected optional sections")
	}
}
