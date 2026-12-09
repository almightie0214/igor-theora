package main_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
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

type consoleNotice struct {
	ID                 int64
	Task, Kind, Choice string
	Read               bool
}

func consoleInbox(c *testConsole, query string) []consoleNotice {
	c.t.Helper()
	var notices []consoleNotice
	c.get("/api/inbox"+query, &notices)
	return notices
}

func consoleRecords(c *testConsole, id string) []consoleNotice {
	var d struct{ Decisions []consoleNotice }
	c.get("/api/tasks/"+id, &d)
	return d.Decisions
}

// Stop at the next model request so the counts can be observed before the first stop notice.
func stopAfterDecision(t *testing.T, j *consoleJob, c *testConsole) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	run := taskRunner(t, j.home, j.profile, j.id, func(r *http.Request, q codex.Request) (codex.Response, error) {
		if !testdir.HasTool(q, "decide") {
			return j.answer(r, q)
		}
		if !slices.ContainsFunc(q.Items, func(i codex.Item) bool { return i.Name == "decide" }) {
			return testdir.Reply(consoleChoice()), nil
		}
		<-r.Context().Done()
		return codex.Response{}, r.Context().Err()
	})
	events := c.events(ctx, "")
	result := make(chan error, 1)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	wg.Go(func() { result <- run(ctx) })
	waitConsole(t, events, editionChoice, func() bool {
		return slices.ContainsFunc(consoleRecords(c, j.id), func(n consoleNotice) bool { return n.Choice == editionChoice })
	})

	// Behavior K3: a decision alone adds no news to the sidebar count or status list.
	t.Run("decision-only counts", func(t *testing.T) {
		var tasks []struct {
			ID     string
			Unread *int
		}
		c.get("/api/tasks", &tasks)
		if len(tasks) != 1 || tasks[0].ID != j.id || tasks[0].Unread == nil || *tasks[0].Unread != 0 {
			t.Fatalf("unread after decide: %+v", tasks)
		}
		out, err := childCLI(t, j.home, j.profile, "", "status").CombinedOutput()
		if err != nil || !slices.ContainsFunc(strings.Split(string(out), "\n"), func(line string) bool {
			return strings.HasPrefix(line, j.id+" ") && strings.HasSuffix(strings.TrimSpace(line), "새 소식 0")
		}) {
			t.Fatalf("status after decide: %s (%v)", out, err)
		}
	})
	c.call("POST", "/api/tasks/"+j.id+"/stop", nil, http.StatusOK)
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("stop: %v", err)
	}
}

func TestConsoleInbox(t *testing.T) {
	t.Parallel()
	j := consoleNewJob(t)
	c := startConsole(t, j.home, j.profile, "")
	stopAfterDecision(t, j, c)
	j.finish()

	// Behavior K1: the inbox shows intervention, landing and stop, excluding ordinary decisions.
	t.Run("inbox news", func(t *testing.T) {
		news := consoleInbox(c, "")
		var kinds []string
		for _, n := range news {
			kinds = append(kinds, n.Kind)
		}
		slices.Sort(kinds)
		if !slices.Equal(slices.Compact(kinds), []string{"intervention", "landing", "stop"}) {
			t.Fatalf("inbox after resuming and landing: %+v", news)
		}
	})

	// Behavior K2: the Task record retains the coordinator's choice alongside all three news kinds.
	t.Run("task record", func(t *testing.T) {
		seen := map[string]bool{}
		for _, n := range consoleRecords(c, j.id) {
			if n.Kind != "decision" || n.Choice == editionChoice {
				seen[n.Kind] = true
			}
		}
		for _, kind := range []string{"decision", "intervention", "landing", "stop"} {
			if !seen[kind] {
				t.Errorf("missing %s in the Task record", kind)
			}
		}
	})

	// Behavior 74: the project filter and the before cursor select only that project's older news.
	t.Run("project history", func(t *testing.T) {
		other := consoleAddJob(t, j.home, j.profile, projectRepo(t))
		other.finish()
		project := "?project=" + url.QueryEscape(fileio.NormalizedPath(j.repo))
		page := consoleInbox(c, project)
		if len(page) < 2 || slices.ContainsFunc(page, func(n consoleNotice) bool { return n.Task != j.id }) {
			t.Fatalf("project news: %+v", page)
		}
		older := consoleInbox(c, fmt.Sprintf("%s&before=%d", project, page[0].ID))
		if !slices.Equal(older, page[1:]) {
			t.Fatalf("news before %d: %+v", page[0].ID, older)
		}
	})

	// Behavior 75: reading one notification keeps the rest unread.
	t.Run("read one", func(t *testing.T) {
		before := consoleInbox(c, "?unread=1")
		if len(before) < 2 {
			t.Fatalf("expected multiple unread notifications: %+v", before)
		}
		c.call("POST", "/api/inbox/read", map[string]any{"ids": []int64{before[0].ID}}, http.StatusOK)
		if after := consoleInbox(c, "?unread=1"); !slices.Equal(after, before[1:]) {
			t.Fatalf("unread news after reading %d: %+v", before[0].ID, after)
		}
		before[0].Read = true
		if all := consoleInbox(c, ""); !slices.Equal(all, before) {
			t.Fatalf("individual read markers: %+v", all)
		}
	})
}
