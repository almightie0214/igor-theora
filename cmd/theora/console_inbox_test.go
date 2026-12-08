package main_test

import (
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func consoleChoice(choice string) codex.Item {
	return testdir.TaskCall("decide", "situation", "Editing the note", "choice", choice, "reason", "Match the house style")
}

// Behavior 73: a decision loses its new marker after status displays it, and keeps it when the output pipe closes first.
func TestConsoleStatusReadsDecisions(t *testing.T) {
	t.Parallel()
	j := consoleNewJob(t)
	const choice = "Use the short title"
	j.plan = []codex.Item{consoleChoice(choice)}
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
		found := false
		for line := range strings.SplitSeq(string(out), "\n") {
			if strings.Contains(line, choice) {
				found = true
				if strings.Contains(line, "[새]") != wantNew {
					t.Fatalf("want new=%v for %q", wantNew, line)
				}
			}
		}
		if !found {
			t.Fatalf("decision %q missing from status", choice)
		}
	}
}

type consoleNotice struct {
	ID           int64
	Task, Choice string
	Read         bool
}

func consoleInbox(c *testConsole, query string) []consoleNotice {
	c.t.Helper()
	var notices []consoleNotice
	c.get("/api/inbox"+query, &notices)
	return notices
}

// Behavior 74: paging through a project's inbox reveals its earlier decisions.
func TestConsoleProjectInboxHistory(t *testing.T) {
	t.Parallel()
	j := consoleNewJob(t)
	const earlier = "Keep the original title"
	j.plan = append(j.plan, consoleChoice(earlier))
	for i := range 200 {
		j.plan = append(j.plan, consoleChoice(fmt.Sprintf("Approve section %d", i+1)))
	}
	j.finish()
	other := consoleAddJob(t, j.home, j.profile, chatRepo(t))
	other.finish()
	c := startConsole(t, j.home, j.profile, "")
	project := "?project=" + url.QueryEscape(fileio.NormalizedPath(j.repo))
	page := consoleInbox(c, project)
	if len(page) == 0 || slices.ContainsFunc(page, func(n consoleNotice) bool { return n.Choice == earlier }) {
		t.Fatal("expected the original title decision on an older page")
	}
	check := func(page []consoleNotice) {
		t.Helper()
		for _, n := range page {
			if n.Task != j.id {
				t.Fatalf("another project's notification: %+v", n)
			}
		}
	}
	check(page)
	older := consoleInbox(c, fmt.Sprintf("%s&before=%d", project, page[len(page)-1].ID))
	check(older)
	if !slices.ContainsFunc(older, func(n consoleNotice) bool { return n.Choice == earlier }) {
		t.Fatalf("original decision missing: %+v", older)
	}
}

// Behavior 75: marking an inbox notification as read clears its unread marker.
func TestConsoleInboxReadMarker(t *testing.T) {
	t.Parallel()
	j := consoleNewJob(t)
	const first, second = "Keep the preface", "Keep the glossary"
	j.plan = []codex.Item{consoleChoice(first), consoleChoice(second)}
	j.finish()
	c := startConsole(t, j.home, j.profile, "")
	choice := func(page []consoleNotice, text string) consoleNotice {
		t.Helper()
		for _, n := range page {
			if n.Choice == text {
				return n
			}
		}
		t.Fatalf("missing inbox decision %q", text)
		return consoleNotice{}
	}
	before := consoleInbox(c, "?unread=1")
	n := choice(before, first)
	choice(before, second)
	c.call("POST", "/api/inbox/read", map[string]any{"ids": []int64{n.ID}}, 200)
	after := consoleInbox(c, "")
	if !choice(after, first).Read || choice(after, second).Read {
		t.Fatalf("individual read markers: %+v", after)
	}
}
