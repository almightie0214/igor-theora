package session

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

type instruction struct {
	ID             int
	Sender, Status string
	Replacement    int
}

type historySection struct {
	ID              int
	Title, Decision string
}

func (s *conversation) ledger(last int) []instruction {
	end := slices.IndexFunc(s.incoming, func(d instruction) bool { return d.ID > last })
	if end < 0 {
		end = len(s.incoming)
	}
	return slices.Concat(s.compacted.Instructions, s.incoming[:end])
}

// Only live instructions known at the memo's cut may change. An omitted,
// ambiguous or invalid update leaves the original instruction in force.
func (seg *segment) updateLedger(updates []instructionUpdate) []int {
	known := map[int]*instruction{}
	for i := range seg.Instructions {
		d := &seg.Instructions[i]
		known[d.ID] = d
	}
	count := map[int]int{}
	for _, u := range updates {
		count[u.ID]++
	}
	var dropped []int
	for _, u := range updates {
		d := known[u.ID]
		if d == nil || d.Status != "유효" || count[u.ID] != 1 || !u.valid(known) {
			dropped = append(dropped, u.ID)
			continue
		}
		d.Status, d.Replacement = u.Status, u.Replacement
	}
	return dropped
}

func (u instructionUpdate) valid(known map[int]*instruction) bool {
	switch u.Status {
	case "유효", "끝남", "취소":
		return u.Replacement == 0
	case "바뀜":
		return u.Replacement > u.ID && known[u.Replacement] != nil
	default:
		return false
	}
}

func (t *transcript) originalInstruction(d instruction) (codex.Item, error) {
	e, err := t.get(d.ID)
	if err != nil {
		return codex.Item{}, err
	}
	if e.Instruction != d.Sender || e.Instruction == "" {
		return codex.Item{}, lang.Errorf("invalid instruction reference #%d", d.ID)
	}
	var item codex.Item
	if err := json.Unmarshal(e.Item, &item); err != nil {
		return item, err
	}
	if item.Kind == "function_call_output" {
		return message(item.Output), nil
	}
	if stripped, ok := t.stripped[d.ID]; ok {
		return stripped, nil
	}
	return item, nil
}

func sectionHeading(id int, seg segment, n *memo) historySection {
	h := historySection{ID: id, Title: lang.Say("대화 #%d–#%d", seg.First, seg.Last), Decision: lang.Say("기록된 결정 없음")}
	if n != nil {
		h.Title = cmp.Or(oneLine(n.Title), h.Title)
		h.Decision = cmp.Or(oneLine(n.Decision), h.Decision)
	}
	return h
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func (seg *segment) includeFindings(findings []Finding) {
	for _, f := range findings {
		line := fmt.Sprintf("#%d %s · %s", f.Number, oneLine(f.Location), oneLine(f.Expected))
		if !slices.Contains(seg.Note.Findings, line) {
			seg.Note.Findings = append(seg.Note.Findings, line)
		}
	}
}

func (seg segment) summary(path string) string {
	var b strings.Builder
	b.WriteString(lang.Say("# 작업 메모\n"))
	b.WriteString(lang.Say("계획: %s\n", oneLine(seg.Note.Plan)))
	for _, part := range []struct {
		name    string
		entries []string
	}{
		{lang.Say("꼭 남길 것"), seg.Note.Keep}, {lang.Say("남은 일"), seg.Note.Remaining}, {lang.Say("안 닫힌 지적"), seg.Note.Findings}, {lang.Say("막힌 것"), seg.Note.Blockers}, {lang.Say("버린 접근"), seg.Note.Discarded}, {lang.Say("지킬 결정"), seg.Note.Decisions},
	} {
		for _, v := range part.entries {
			fmt.Fprintf(&b, "%s: %s\n", part.name, oneLine(v))
		}
	}
	b.WriteString(lang.Say("\n# 경위 파일\n%s\n", path))
	for _, h := range seg.Index {
		fmt.Fprintf(&b, "- recall(section=%d) %s · %s\n", h.ID, h.Title, h.Decision)
	}
	b.WriteString(lang.Say("\n# 지시 장부\n유효한 지시의 원문은 이 장부 순서로 뒤따릅니다.\n"))
	for _, d := range seg.Instructions {
		fmt.Fprintf(&b, "#%d %s %s", d.ID, d.Sender, d.Status)
		if d.Replacement != 0 {
			fmt.Fprintf(&b, " → #%d", d.Replacement)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// Keep the narrative and the observed operations in the file. Large tool
// payloads and image bytes remain addressable by their transcript numbers.
func (s *conversation) historyText(cut int, n *memo, background []WorkFact) (string, error) {
	var b strings.Builder
	if n != nil && n.History != "" {
		fmt.Fprintln(&b, n.History)
	}
	for i, id := range s.ids[:cut] {
		e, err := s.log.get(id)
		if err != nil {
			return "", err
		}
		item := s.tail[i]
		switch {
		case e.Instruction != "":
			text := item.Text
			if item.Kind == "function_call_output" {
				text = item.Output
				if e.Usage != "" {
					text = strings.TrimSuffix(text, "\n"+e.Usage)
				}
			}
			fmt.Fprintf(&b, "#%d %s\n%s\n", id, e.Instruction, text)
		case e.Work != nil:
			writeFact(&b, *e.Work)
		case item.Kind == "message":
			who := e.Source
			if slices.Contains([]string{"model", "agent_words"}, who) {
				who = lang.Say("모델")
			}
			fmt.Fprintf(&b, "#%d %s\n%s\n", id, who, item.Text)
		case item.Kind == "function_call":
			b.WriteString(lang.Say("#%d 호출 %s", id, item.Name))
			if s.Role == "orchestrator" {
				fmt.Fprintf(&b, " %s", item.Arguments)
			}
			b.WriteByte('\n')
		case item.Kind == "function_call_output":
			b.WriteString(lang.Say("#%d 결과 %s\n", id, item.Name))
		}
	}
	for _, f := range background {
		b.WriteString(lang.Say("백그라운드 "))
		writeFact(&b, f)
	}
	return b.String(), nil
}

func writeFact(b *strings.Builder, f WorkFact) {
	// Search references are resolved from the original entry by recall id.
	f.Search = nil
	data, _ := json.Marshal(f)
	fmt.Fprintf(b, "#%d %s\n", f.Item, data)
}
