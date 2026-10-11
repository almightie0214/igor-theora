package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type telegramSection struct {
	title string
	items []string
}

func telegramStatus(ctx context.Context, s *store.Store, project string, now time.Time) (string, error) {
	snapshot, err := consoleSnapshot(ctx, s, project)
	if err != nil {
		return "", err
	}
	engine := "엔진 " + snapshot.Engine["state"].(string)
	for _, key := range []string{"auth_paused", "push_failed"} {
		if v := snapshot.Engine[key]; v != nil {
			text, _ := json.Marshal(v)
			engine += "\n" + key + " " + string(text)
		}
	}
	running := telegramSection{title: "Running Tasks"}
	runs, err := s.LatestTaskRuns(ctx)
	if err != nil {
		return "", err
	}
	for _, r := range runs {
		task, err := s.Task(ctx, graph.TaskRef{GoalID: r.GoalID, ID: r.TaskID})
		if err != nil {
			return "", err
		}
		running.items = append(running.items, fmt.Sprintf("T-%d %s r%d %s", task.Seq, r.Stage, r.Round, now.Sub(r.StartedAt).Round(time.Second)))
	}
	inbox := telegramSection{title: fmt.Sprintf("받은편지함 %d개", len(snapshot.Inbox))}
	for _, n := range snapshot.Inbox {
		if n["kind"] == "needs_input" {
			inbox.items = append(inbox.items, fmt.Sprintf("T-%d %s", n["seq"], strings.SplitN(n["text"].(string), "\n", 2)[0]))
		}
	}
	quota, err := telegramQuotaStatus(ctx, s, now)
	if err != nil {
		return "", err
	}
	sections := []telegramSection{{title: engine}, running, inbox, quota}
	landing := telegramSection{title: "LANDING"}
	for _, g := range snapshot.Goals {
		if g["status"] == "landing" {
			r := g["landing"].(consoleRow)
			landing.items = append(landing.items, fmt.Sprintf("G-%d %s  %s  %s", g["seq"], g["title"], r["text"], r["step"]))
		}
	}
	if len(landing.items) > 0 {
		sections = append(sections, landing)
	}
	return telegramStatusSections(sections), nil
}

func telegramQuotaStatus(ctx context.Context, s *store.Store, now time.Time) (telegramSection, error) {
	section := telegramSection{title: "한도"}
	quotas, err := s.Quotas(ctx)
	if err != nil {
		return section, err
	}
	for _, q := range quotas {
		for _, w := range q.Windows {
			left := w.ResetsAt.Sub(now)
			if left < 0 {
				left = 0
			}
			section.items = append(section.items, fmt.Sprintf("%s %s %.1f%% · 리셋 %s · 관측 %s", q.Provider, w.Label, w.UsedPercent, left.Round(time.Second), q.ObservedAt.Format(time.RFC3339)))
		}
	}
	return section, nil
}

// Reserve the summary lines before trimming lists, so a long Running list
// cannot hide the engine, inbox count or final release result. Count items,
// not section headings, in the omission suffix.
func telegramStatusSections(sections []telegramSection) string {
	size := 0
	for i := range sections {
		sections[i].title = telegramClip(sections[i].title, 500)
		size += len([]rune(sections[i].title)) + 1
	}
	var lines []string
	omitted := 0
	for _, section := range sections {
		lines = append(lines, section.title)
		for _, item := range section.items {
			n := len([]rune(item)) + 1
			if size+n > 3960 {
				omitted++
				continue
			}
			lines = append(lines, item)
			size += n
		}
	}
	if omitted > 0 {
		lines = append(lines, fmt.Sprintf("… 외 %d개", omitted))
	}
	return strings.Join(lines, "\n")
}
