package implement

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

type segmentText struct {
	work   []workFact
	people strings.Builder
	note   *memo
}

func (s *conversation) render(segments []segment, event *Compaction) (codex.Item, error) {
	var contents segmentText
	for _, seg := range segments {
		if err := s.readSegment(seg, &contents, event); err != nil {
			return codex.Item{}, err
		}
	}
	event.First, event.Last = segments[0].first, segments[len(segments)-1].last
	var text strings.Builder
	text.WriteString("# 작업 기록\n")
	facts := workRecords(contents.work, event.Merged)
	for _, f := range facts {
		data, err := json.Marshal(f)
		if err != nil {
			return codex.Item{}, err
		}
		fmt.Fprintf(&text, "%s\n", data)
	}
	text.WriteString(contents.people.String())
	if n := contents.note; n != nil {
		raw, err := json.Marshal(n)
		if err != nil {
			return codex.Item{}, err
		}
		fmt.Fprintf(&text, "# 모델 메모\n%s\n", raw)
		for _, id := range n.Keep {
			e, err := s.log.get(id)
			if err != nil {
				return codex.Item{}, err
			}
			fmt.Fprintf(&text, "#%d\n%s\n", id, e.Item)
		}
	}
	item := message(text.String())
	event.SegmentBytes = len(item.Text)
	return item, nil
}

func (s *conversation) readSegment(seg segment, contents *segmentText, event *Compaction) error {
	for id := seg.first; id <= seg.last; id++ {
		e, err := s.log.get(id)
		if err != nil {
			return err
		}
		if e.Source == "tool_output" && e.Work != nil {
			contents.work = append(contents.work, *e.Work)
		}
		if e.Source == "human" || e.Source == "coordinator" {
			var item codex.Item
			if err := json.Unmarshal(e.Item, &item); err != nil {
				return err
			}
			fmt.Fprintf(&contents.people, "# %s #%d\n%s\n", e.Source, id, item.Text)
		}
	}
	for _, id := range seg.backgroundIDs {
		e, err := s.log.get(id)
		if err != nil {
			return err
		}
		if e.Work != nil {
			contents.work = append(contents.work, *e.Work)
		}
	}
	note, err := s.originalMemo(seg)
	if err != nil || note == nil {
		return err
	}
	mergeMemo(contents, note, seg.maxID, event)
	return nil
}

func mergeMemo(contents *segmentText, n *memo, maxID int, e *Compaction) {
	keep := n.Keep
	n.Keep = []int{}
	if n.Discarded == nil {
		n.Discarded = []string{}
	}
	if prev := contents.note; prev != nil {
		for _, d := range n.Discarded {
			if !slices.Contains(prev.Discarded, d) {
				prev.Discarded = append(prev.Discarded, d)
			}
		}
		n.Discarded, n.Keep = prev.Discarded, prev.Keep
	}
	for _, id := range keep {
		if id < 1 || id > maxID {
			e.Dropped = append(e.Dropped, id)
			continue
		}
		if !slices.Contains(n.Keep, id) {
			n.Keep = append(n.Keep, id)
		}
	}
	if !e.Merged {
		for _, f := range []struct {
			name  string
			empty bool
		}{
			{"plan", strings.TrimSpace(n.Plan) == ""}, {"discarded", len(n.Discarded) == 0},
			{"hypothesis", strings.TrimSpace(n.Hypothesis) == ""}, {"next", strings.TrimSpace(n.Next) == ""}, {"keep", len(n.Keep) == 0},
		} {
			if f.empty {
				e.Empty = append(e.Empty, f.name)
			}
		}
	}
	contents.note = n
}

// Keep final outcomes in transcript order, including separate live processes
// that happen to run the same command.
func workRecords(all []workFact, merge bool) []workFact {
	slices.SortStableFunc(all, func(a, b workFact) int { return cmp.Compare(a.Item, b.Item) })
	seen := map[string]bool{}
	paths := map[string]int{}
	live := map[uint64]bool{}
	var kept []workFact
	for i := len(all) - 1; i >= 0; i-- {
		f := all[i]
		if merge && f.Path != "" {
			index, ok := paths[f.Path]
			if !ok {
				index = len(kept)
				paths[f.Path] = index
				kept = append(kept, f)
				kept[index].Action = "file"
			}
			row := &kept[index]
			if f.Action == "read" {
				row.ReadItem = cmp.Or(row.ReadItem, f.Item)
			} else {
				row.ChangedItem = cmp.Or(row.ChangedItem, f.Item)
			}
			continue
		}
		if f.Background != 0 && live[f.Background] {
			continue
		}
		running := f.Background != 0 && f.Exit == nil
		if !merge || !seen[f.Command] || running {
			kept = append(kept, f)
		}
		seen[f.Command] = true
		live[f.Background] = true
	}
	slices.Reverse(kept)
	return kept
}
