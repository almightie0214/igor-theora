package session

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

type reportLine struct {
	At    string `json:"at"`
	Text  string `json:"text"`
	Final bool   `json:"final"`
}

func ReadReports(ctx context.Context, path string) ([]reportLine, error) {
	lines := []reportLine{}
	pending := map[string]int{}
	err := inspectRows(ctx, path, func(row inspectionRow) error {
		if row.Source != "model" && row.Source != "agent_words" && row.Source != "agent_call" && row.Source != "tool_output" {
			return nil
		}
		var item codex.Item
		if err := json.Unmarshal(row.Item, &item); err != nil {
			return err
		}
		switch {
		case item.Kind == "message" && item.Role == "assistant" && item.Text != "":
			lines = append(lines, reportLine{At: row.At, Text: item.Text})
		case item.Name == "report" && item.Kind == "function_call":
			var report Report
			if json.Unmarshal([]byte(item.Arguments), &report) == nil {
				pending[item.CallID] = len(lines)
				lines = append(lines, reportLine{At: row.At, Text: report.Text()})
			}
		case item.Kind == "function_call_output":
			if i, ok := pending[item.CallID]; ok {
				if item.Output == "ok" {
					lines[i].Final = true
				} else {
					lines[i].Text = ""
				}
				delete(pending, item.CallID)
			}
		}
		return nil
	})
	for _, i := range pending {
		lines[i].Text = ""
	}
	return slices.DeleteFunc(lines, func(l reportLine) bool { return l.Text == "" }), err
}

// Text is the report as a person reads it.
func (r Report) Text() string {
	var lines []string
	if r.Summary != "" {
		lines = append(lines, r.Summary)
	}
	if r.Findings != nil && len(r.Findings) == 0 {
		lines = append(lines, lang.Say("지적 없음"))
	}
	for _, f := range r.Findings {
		lines = append(lines, lang.Say("#%d %s\n관찰 · %s\n기대 · %s", f.Number, f.Location, f.Observation, f.Expected))
	}
	for _, d := range r.Dispositions {
		action := lang.Say("수정")
		if d.Action == "rejected" {
			action = lang.Say("거절")
		}
		line := fmt.Sprintf("#%d %s · %s", d.Number, action, d.Reason)
		if d.Cause != "" {
			line += "\n" + lang.Say("원인 · %s", d.Cause)
		}
		lines = append(lines, line)
	}
	for _, c := range r.Checks {
		result := lang.Say("미해결")
		if c.Closed {
			result = lang.Say("해결")
		}
		lines = append(lines, fmt.Sprintf("#%d %s · %s", c.Number, result, c.Reason))
	}
	return strings.Join(lines, "\n\n")
}
