package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

const (
	compactionLowWater = 0.25
	checkpointWater    = 0.05
)

// Protected older groups can make Suffix noncontiguous in the original input.
type compactionPlan struct {
	Removed  []int
	Suffix   []codex.Item
	Previous *checkpoint
}

type causalGroup struct {
	indices   []int
	chars     int
	pending   int
	response  bool
	protected bool
}

// Loop guidance can appear between parallel call outputs, so pair by call ID, not adjacency.
func planCompaction(items []codex.Item, window int, ratio float64) (compactionPlan, error) {
	if window <= 0 || ratio <= 0 || len(items) == 0 {
		return compactionPlan{}, errors.New("compaction needs a packet and positive context window and measure")
	}
	groups, previous, err := compactionGroups(items)
	if err != nil {
		return compactionPlan{}, err
	}
	protectCompactionGroups(groups, items)
	remaining, protected := inputChars(items[:1]), inputChars(items[:1])
	for _, group := range groups {
		remaining += group.chars
		if group.protected {
			protected += group.chars
		}
	}
	if !CompactionFits(protected, window, ratio) {
		return compactionPlan{}, errors.New("protected compaction input exceeds low-water")
	}
	removed := make([]bool, len(items))
	count := 0
	for _, group := range groups {
		if group.protected {
			continue
		}
		for _, index := range group.indices {
			removed[index] = true
			count++
		}
		remaining -= group.chars
		if CompactionFits(remaining, window, ratio) {
			break
		}
	}
	if count == 0 {
		return compactionPlan{}, errors.New("no complete group available for compaction")
	}
	if !CompactionFits(remaining, window, ratio) {
		return compactionPlan{}, errors.New("compaction input cannot reach low-water")
	}
	return assembleCompactionPlan(items, removed, previous), nil
}

func CompactionFits(chars, window int, ratio float64) bool {
	if window <= 0 || ratio <= 0 {
		return false
	}
	return float64(chars)/ratio+float64(window)*checkpointWater <= float64(window)*compactionLowWater
}

// InitialRequestFits reports whether a spec's initial protected items fit inside
// compaction low-water after deducting fixed prompt overhead (instructions and tools).
func InitialRequestFits(spec Spec, window int, ratio float64) (fits bool, protectedChars int, itemWin int, err error) {
	if window <= 0 || ratio <= 0 {
		return false, 0, 0, nil
	}
	probe := spec
	probe.Without = append([]string(nil), spec.Without...)
	probe.Prior = nil
	probe.SelectSkills = nil
	probe.SkillVersions = nil
	probe.Sink = nil
	probe.Logger = slog.New(slog.DiscardHandler)
	_, req, err := requestFrame(probe)
	if err != nil {
		return false, 0, 0, err
	}
	base := itemWindow(req, window, ratio)
	protected := inputChars(req.Items)
	if base <= 0 {
		return false, protected, base, nil
	}
	return CompactionFits(protected, base, ratio), protected, base, nil
}

func compactionGroups(items []codex.Item) ([]causalGroup, *checkpoint, error) {
	var groups []causalGroup
	var previous *checkpoint
	paired, err := toolOutputCalls(items)
	if err != nil {
		return nil, nil, err
	}
	calls := make(map[int]int)
	current := -1
	for index := 1; index < len(items); index++ {
		item := items[index]
		if checkpointMessage(item) {
			if previous != nil {
				return nil, nil, errors.New("multiple checkpoint messages")
			}
			parsed, err := parseCheckpoint(item.Text)
			if err != nil {
				return nil, nil, err
			}
			previous = &parsed
			current = -1
			continue
		}
		if item.Kind == "function_call_output" {
			group := calls[paired[index]]
			groups[group].pending--
			addGroupItem(&groups[group], index, items)
			current = -1
			continue
		}
		if item.Kind == "message" && item.Role == "user" {
			groups = append(groups, causalGroup{})
			addGroupItem(&groups[len(groups)-1], index, items)
			current = -1
			continue
		}
		if !responseItem(item) {
			return nil, nil, fmt.Errorf("unsupported compaction item %q", item.Kind)
		}
		if current < 0 {
			groups = append(groups, causalGroup{response: true})
			current = len(groups) - 1
		}
		if item.Kind == "function_call" {
			calls[index] = current
			groups[current].pending++
		}
		addGroupItem(&groups[current], index, items)
	}
	return groups, previous, nil
}

func responseItem(item codex.Item) bool {
	return item.Kind == "reasoning" || item.Kind == "function_call" || (item.Kind == "message" && item.Role == "assistant")
}

func addGroupItem(group *causalGroup, index int, items []codex.Item) {
	group.indices = append(group.indices, index)
	group.chars += inputChars(items[index : index+1])
}

func protectCompactionGroups(groups []causalGroup, items []codex.Item) {
	latestResponse := -1
	latestInstructions := make(map[string]int)
	for index, group := range groups {
		if group.pending > 0 || pendingLook(items[group.indices[0]]) {
			groups[index].protected = true
		}
		if group.response && group.pending == 0 {
			latestResponse = index
		}
		if !group.response && compactionInstruction(items[group.indices[0]]) {
			heading, _, _ := strings.Cut(items[group.indices[0]].Text, "\n")
			if strings.HasPrefix(heading, "# Round ") {
				heading = "# Round"
			}
			latestInstructions[heading] = index
		}
	}
	// User messages after the latest response have not been read by a main turn.
	// Their order survives request restoration without a separate delivery marker.
	for index := range groups {
		if index >= latestResponse {
			groups[index].protected = true
		}
	}
	for _, index := range latestInstructions {
		groups[index].protected = true
	}
}

func compactionInstruction(item codex.Item) bool {
	if item.Kind != "message" || item.Role != "user" {
		return false
	}
	heading, _, _ := strings.Cut(item.Text, "\n")
	if heading == "# Restart" || heading == "# Direction check" || heading == "# Turn" {
		return true
	}
	if !strings.HasPrefix(heading, "# Round ") {
		return false
	}
	number, err := strconv.Atoi(strings.TrimPrefix(heading, "# Round "))
	return err == nil && number > 0
}

func checkpointMessage(item codex.Item) bool {
	heading, _, _ := strings.Cut(item.Text, "\n")
	return item.Kind == "message" && item.Role == "user" && heading == "# Checkpoint"
}

func assembleCompactionPlan(items []codex.Item, removed []bool, previous *checkpoint) compactionPlan {
	plan := compactionPlan{Previous: previous}
	for index := 1; index < len(items); index++ {
		if removed[index] {
			plan.Removed = append(plan.Removed, index)
			continue
		}
		if checkpointMessage(items[index]) {
			continue
		}
		item := items[index]
		item.Raw = append(json.RawMessage(nil), item.Raw...)
		plan.Suffix = append(plan.Suffix, item)
	}
	return plan
}
