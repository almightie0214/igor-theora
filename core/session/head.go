package session

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

// Section is a stretch of the first input, by what it came from.
type Section struct {
	Kind  string `json:"kind"`
	Name  string `json:"name,omitempty"`
	Bytes int    `json:"bytes"`
}

// LeftOut is what the first input would have held.
type LeftOut struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
	Why  string `json:"why"` // rule: a permission rule does not let it be read, person: they kept it out, by the kinds memory, skills and server
}

// HeadPart is a stretch of what every request begins with. The kinds are contract, tools for those of Theora, server for
// those of an MCP server, task, file for the instructions of the project, and those of the sections, or brief where none are told.
type HeadPart struct {
	Section
	// Text is what the model reads of it.
	Text string `json:"-"`
}

func (s *inspection) part(kind, name, text string, bytes int) {
	i := slices.IndexFunc(s.Head, func(p HeadPart) bool { return p.Kind == kind && p.Name == name })
	if i < 0 {
		s.Head = append(s.Head, HeadPart{Section: Section{Kind: kind, Name: name}})
		i = len(s.Head) - 1
	}
	s.Head[i].Text += text
	s.Head[i].Bytes += bytes
}

func (s *inspection) drop(kinds ...string) {
	s.Head = slices.DeleteFunc(s.Head, func(p HeadPart) bool { return slices.Contains(kinds, p.Kind) })
}

func (s *inspection) headRow(row inspectionRow) error {
	switch row.Source {
	case "instructions":
		var text string
		if err := json.Unmarshal(row.Item, &text); err != nil {
			return err
		}
		s.drop("contract") // The latest are in use.
		s.part("contract", "", text, len(text))
		return nil
	case "tool":
		return s.tool(row.Item)
	case "tools":
		var tools []json.RawMessage
		if err := json.Unmarshal(row.Item, &tools); err != nil {
			return err
		}
		s.drop("tools", "server")
		for _, tool := range tools {
			if err := s.tool(tool); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *inspection) firstItem(row inspectionRow) error {
	var item codex.Item
	if err := json.Unmarshal(row.Item, &item); err != nil {
		return err
	}
	switch row.Source {
	case "task_brief":
		s.drop("task")
		s.part("task", "", item.Text, len(item.Text))
	case "project_instructions":
		title, _, _ := strings.Cut(item.Text, "\n")
		s.part("file", strings.TrimPrefix(title, "# "), item.Text, len(item.Text))
	case "head":
		s.LeftOut = row.LeftOut
		rest := item.Text
		for _, section := range row.Sections {
			if section.Bytes < 0 || section.Bytes > len(rest) {
				return fmt.Errorf("transcript row %d has sections longer than its text", row.ID)
			}
			s.part(section.Kind, section.Name, rest[:section.Bytes], section.Bytes)
			rest = rest[section.Bytes:]
		}
		if rest != "" {
			s.part("brief", "", rest, len(rest))
		}
	}
	return nil
}

func (s *inspection) tool(data json.RawMessage) error {
	var spec codex.ToolSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		return err
	}
	var text bytes.Buffer
	fmt.Fprintf(&text, "%s\n%s\n", spec.Name, spec.Description)
	if err := json.Indent(&text, spec.Parameters, "", "  "); err != nil {
		return err
	}
	text.WriteString("\n\n")
	kind, name := "tools", ""
	if rest, ok := strings.CutPrefix(spec.Name, "mcp__"); ok {
		kind = "server"
		name, _, _ = strings.Cut(rest, "__")
	}
	s.part(kind, name, text.String(), len(data))
	return nil
}
