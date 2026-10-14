package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) retroPacket(ctx context.Context, runs []store.Run, shared []string) (string, store.Metrics, error) {
	now := e.deps.Clock.Now()
	since := now.AddDate(0, 0, -7)
	for _, r := range runs {
		if r.Status == "succeeded" {
			since = r.StartedAt
		}
	}
	metrics, err := e.deps.Store.RetroMetrics(ctx, since, now, shared)
	if err != nil {
		return "", metrics, err
	}
	reviews, err := e.deps.Store.RetroReviews(ctx, since, now)
	if err != nil {
		return "", metrics, err
	}
	lessons, err := os.ReadFile(filepath.Join(e.lessonsDir(), "digest.md"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", metrics, err
	}
	cards, err := e.readRetroCards()
	if err != nil {
		return "", metrics, err
	}
	goals, err := e.retroGoals(ctx)
	if err != nil {
		return "", metrics, err
	}
	data, _ := json.Marshal(metrics)
	cardData, _ := json.Marshal(cards)
	packet := fmt.Sprintf("# Retro\nID: retro\nPeriod: %s ~ %s\n\n# Metrics\n%s\n\n# Reviews\n%s\n\n# Lessons\n%s\n\n# Cards\n%s\n\n# Goals\n%s", since.Format(time.RFC3339), now.Format(time.RFC3339), data, retroReviews(reviews), lessons, cardData, goals)
	return packet, metrics, nil
}

func (e *Engine) retroGoals(ctx context.Context) (string, error) {
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return "", err
	}
	sort.Slice(goals, func(i, j int) bool { return goals[i].Seq > goals[j].Seq })
	var b strings.Builder
	for i, g := range goals {
		tasks, err := e.deps.Store.Tasks(ctx, g.ID)
		if err != nil {
			return "", err
		}
		if i < 30 || graph.GoalStatus(tasks) != "done" {
			fmt.Fprintf(&b, "- %s: %s\n", g.ID, g.Title)
		}
	}
	return b.String(), nil
}

type retroFinding struct {
	Run      int64  `json:"run"`
	Task     string `json:"task"`
	Severity string `json:"severity"`
	File     string `json:"file"`
	Summary  string `json:"summary"`
	Reraises int    `json:"reraises"`
}

func retroReviews(runs []store.Run) string {
	runs = append([]store.Run(nil), runs...)
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].StartedAt.Before(runs[j].StartedAt) })
	var findings []retroFinding
	var lines []string
	size := 0
	for _, r := range runs {
		var review agent.Review
		if json.Unmarshal([]byte(r.Result), &review) != nil {
			continue
		}
		for _, f := range review.Findings {
			finding := retroFinding{r.ID, r.GoalID + "/" + r.TaskID, f.Severity, f.File, f.Summary, f.Reraises}
			data, _ := json.Marshal(finding)
			line := string(data) + "\n"
			findings = append(findings, finding)
			lines = append(lines, line)
			size += utf8.RuneCountInString(line)
		}
	}
	counts := map[string]int{}
	start := 0
	grouped := ""
	for size+utf8.RuneCountInString(grouped) > 60000 && start < len(lines) {
		f := findings[start]
		counts[f.File+" / "+f.Severity]++
		size -= utf8.RuneCountInString(lines[start])
		start++
		grouped = retroReviewCounts(counts)
	}
	return grouped + strings.Join(lines[start:], "")
}
func retroReviewCounts(counts map[string]int) string {
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "- %s: %d older findings\n", k, counts[k])
	}
	return b.String()
}
