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

func (e *Engine) retroPacket(ctx context.Context, tree string, runs []store.Run, shared []string) (string, store.Metrics, error) {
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
	duplicates, err := e.duplicatePacket(tree, metrics)
	if err != nil {
		return "", metrics, err
	}
	structure, err := e.structurePacket(tree, metrics)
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
	packet := fmt.Sprintf("# Retro\nID: retro\nPeriod: %s ~ %s\n\n# Metrics\n%s\n\n%s%s# Reviews\n%s\n\n# Lessons\n%s\n\n# Cards\n%s\n\n# Goals\n%s", since.Format(time.RFC3339), now.Format(time.RFC3339), data, duplicates, structure, retroReviews(reviews), lessons, cardData, goals)
	return packet, metrics, nil
}

// duplicatePacket adds the two tree metrics and their packet section. A
// measurement failure fails the run instead of reporting an unmeasured zero.
func (e *Engine) duplicatePacket(tree string, metrics store.Metrics) (string, error) {
	if e.deps.MeasureDuplicates == nil {
		return "", nil
	}
	groups, err := e.deps.MeasureDuplicates(tree)
	if err != nil {
		return "", err
	}
	for name, value := range DuplicateValues(groups) {
		metrics.Values[name] = store.Metric{Value: value, Runs: []int64{}}
	}
	section := "# Duplicates\nFunctions whose normalized bodies are identical (body ≥ 6 lines); evidence metrics dup_groups, dup_lines.\n"
	for _, group := range groups[:min(50, len(groups))] {
		section += fmt.Sprintf("%d lines: %s\n", group.Lines, strings.Join(group.Functions, ", "))
	}
	if len(groups) > 50 {
		section += fmt.Sprintf("(+%d more)\n", len(groups)-50)
	}
	return section + "\n", nil
}

// structurePacket adds the current tree's production Go line counts and their
// packet section. A measurement failure fails the run instead of reporting an
// unmeasured zero.
func (e *Engine) structurePacket(tree string, metrics store.Metrics) (string, error) {
	if e.deps.MeasureLines == nil {
		return "", nil
	}
	count, err := e.deps.MeasureLines(tree)
	if err != nil {
		return "", err
	}
	metrics.Values["core_lines"] = store.Metric{Value: float64(count.CoreLines), Runs: []int64{}}
	metrics.Values["cmd_theora_lines"] = store.Metric{Value: float64(count.CmdTheoraLines), Runs: []int64{}}
	entries := []lineEntry{{"cmd/theora", count.CmdTheoraLines}}
	for name, lines := range count.PackageLines {
		metrics.Values["package_lines@"+name] = store.Metric{Value: float64(lines), Runs: []int64{}}
		entries = append(entries, lineEntry{name, lines})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].lines == entries[j].lines {
			return entries[i].name < entries[j].name
		}
		return entries[i].lines > entries[j].lines
	})
	section := "# Structure\nProduction Go lines per package (tests excluded); evidence metrics core_lines, cmd_theora_lines, package_lines@<package>.\n"
	for _, entry := range entries {
		section += fmt.Sprintf("%s %d\n", entry.name, entry.lines)
	}
	return section + "\n", nil
}

type lineEntry struct {
	name  string
	lines int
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
