package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestCompactionProtectsLatestInstructionPerKind(t *testing.T) {
	t.Parallel()
	items := compactionPacket()
	for _, heading := range []string{"# Round 1", "# Restart", "# Operator answer"} {
		items = append(items, codex.Item{Kind: "message", Role: "user", Text: heading + "\n" + strings.Repeat("x", 1000)})
	}
	items = append(items, compactionExchange("old", 1000)...)
	protectedStart := len(items)
	for _, heading := range []string{"# Round 2", "# Restart", "# Operator answer"} {
		items = append(items, codex.Item{Kind: "message", Role: "user", Text: heading + "\ncurrent instructions"})
	}
	items = append(items, compactionExchange("complete", 10)...)
	items = append(items, codex.Item{Kind: "function_call", CallID: "pending", Name: "search", Arguments: `{}`})
	before := copyCompactionItems(items)
	plan, err := planCompaction(items, 1500, 2.4)
	if err != nil {
		t.Fatal(err)
	}
	want := make([]int, protectedStart-1)
	for index := range want {
		want[index] = index + 1
	}
	assertCheckpointValue(t, "outdated groups removed", plan.Removed, want)
	assertCheckpointValue(t, "all latest instruction kinds and groups retained", plan.Suffix, items[protectedStart:])
	assertCheckpointValue(t, "input unchanged", items, before)
	assertCompactionPairs(t, items, plan)
}

func TestCompactionDeltaStatusFailures(t *testing.T) {
	t.Parallel()
	for _, entry := range []struct {
		status, code, failure string
	}{
		{"incomplete", "", "compaction_failed"},
		{"incomplete", "max_output_tokens", "compaction_failed"},
		{"incomplete", "context_length_exceeded", "budget_exhausted"},
		{"failed", "context_length_exceeded", "budget_exhausted"},
		{"failed", "invalid_model", "provider_rejected"},
	} {
		t.Run(entry.status+"_"+entry.code, func(t *testing.T) {
			delta := deltaResponse(`{}`)
			delta.Status, delta.ErrorCode = entry.status, entry.code
			s, p := compactionSpec(t, 500000, 610000, delta)
			s.RoundMessage = "# Round 2\n\nContinue the Task."
			r, err := Run(context.Background(), s)
			var runErr *RunError
			if !errors.As(err, &runErr) || runErr.Failure != entry.failure || len(p.requests) != 1 {
				t.Fatalf("requests=%d error=%v", len(p.requests), err)
			}
			wantItems := append(copyCompactionItems(s.Prior.Items), codex.Item{Kind: "message", Role: "user", Text: s.RoundMessage})
			if !reflect.DeepEqual(r.Conversation.Items, wantItems) {
				t.Fatal("failed delta changed conversation")
			}
		})
	}
}

func TestCompactionMechanicalReadFailures(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"status", "diff", "read_output", "canceled"} {
		t.Run(kind, func(t *testing.T) {
			s, p := compactionSpec(t, 500000, 610000)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			want := "compaction_failed"
			switch kind {
			case "status":
				s.Worktree = t.TempDir()
			case "diff":
				s.BaseCommit = "does-not-exist"
			default:
				s.Prior.Items[3].Output = "[elided: old output]"
				s.Prior.Items = append(s.Prior.Items, codex.Item{Kind: "message", Role: "user", Text: strings.Repeat("x", 610000)})
				s.ReadOutput = func(string) (string, error) {
					if kind == "canceled" {
						cancel()
					}
					return "", errors.New("stored output unavailable")
				}
				if kind == "canceled" {
					want = "interrupted"
				}
			}
			_, err := Run(ctx, s)
			var runErr *RunError
			if !errors.As(err, &runErr) || runErr.Failure != want || len(p.requests) != 0 {
				t.Fatalf("requests=%d error=%v want=%s", len(p.requests), err, want)
			}
		})
	}
}

func assertCheckpointHistoryCounts(t *testing.T, value checkpoint, commands, rounds, outputs int) {
	assertCheckpointValue(t, "command total", checkpointHistoryCount(value.Commands), commands)
	assertCheckpointValue(t, "round total", checkpointHistoryCount(value.Rounds), rounds)
	assertCheckpointValue(t, "output total", checkpointHistoryCount(value.RetiredOutputs), outputs)
}

func checkpointHistoryCount[T interface{ omittedCount() int }](entries []T) int {
	count := 0
	for _, entry := range entries {
		count += max(1, entry.omittedCount())
	}
	return count
}

func TestCheckpointCapFoldsLongCommandsAndTinyWindow(t *testing.T) {
	t.Parallel()
	for _, window := range []int{3000, 5000} {
		t.Run(fmt.Sprint(window), func(t *testing.T) {
			mechanical := checkpoint{Commands: []checkpointCommand{
				{CallID: "old", Argv: []string{"go", strings.Repeat("界", 10000)}},
				{CallID: "new", Argv: []string{"go", "test"}},
			}, Rounds: []checkpointRound{{Round: 1, Kind: "gate"}, {Round: 2, Kind: "review"}},
				RetiredOutputs:  []checkpointOutput{{CallID: "old", Tool: "run", Args: strings.Repeat("x", 80)}, {CallID: "new", Tool: "run"}},
				checkpointDelta: checkpointDelta{Notes: []string{"keep note"}},
			}
			items := append(compactionPacket(), compactionExchange("old", 15000)...)
			items = append(items, compactionExchange("latest", 10)...)
			plan, err := planCompaction(items, window, 2.4)
			if err != nil {
				t.Fatal(err)
			}
			next, merged, err := buildCompactedItems(items, plan, mechanical, deltaResponse(`{"notes":["keep note"]}`), window, 2.4)
			if err != nil {
				t.Fatal(err)
			}
			if float64(utf8.RuneCountInString(next[1].Text)) > float64(window)*checkpointWater*2.4 {
				t.Fatal("checkpoint exceeds role window cap")
			}
			assertCheckpointHistoryCounts(t, merged, 2, 2, 2)
			if merged.Commands[0].Count == 0 || mechanical.Commands[0].CallID != "old" {
				t.Fatal("long command was not folded or input changed")
			}
			assertCheckpointValue(t, "model note kept", merged.Notes, []string{"keep note"})
			data, _ := json.Marshal(merged)
			parsed, err := parseCheckpoint("# Checkpoint\n" + string(data))
			if err != nil || !reflect.DeepEqual(parsed, merged) {
				t.Fatalf("count-only checkpoint roundtrip: %v", err)
			}
		})
	}
}

func TestCheckpointCapStillRejectsModelAndChangedFiles(t *testing.T) {
	t.Parallel()
	for _, value := range []checkpoint{
		{ChangedFiles: []string{strings.Repeat("x", 1000)}},
		{checkpointDelta: checkpointDelta{Notes: []string{strings.Repeat("x", 1000)}}},
	} {
		if _, err := trimCheckpoint(&value, 3000, 2.4); err == nil {
			t.Fatal("accepted oversized model or changed_files checkpoint")
		}
	}
}
