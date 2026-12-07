package session

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

type shellCommand struct {
	CallID      string       `json:"-"`
	EventID     int64        `json:"event_id,omitzero"`
	ID          int          `json:"id"`
	Command     string       `json:"command"`
	Exit        *int         `json:"exit_code"`
	Stopped     string       `json:"stopped"`
	Background  bool         `json:"background"`
	OutputBytes int64        `json:"output_bytes"`
	Tail        []string     `json:"output_tail"`
	Files       []outputFile `json:"output_files,omitempty"`
	Truncated   bool         `json:"truncated"`
}
type outputFile struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

func (s *inspection) shellItem(row entry[json.RawMessage], item codex.Item) {
	if item.Kind == "function_call" {
		s.shellCall(row.ID, item)
		return
	}
	bg := s.polls[item.CallID]
	if item.Kind == "function_call_output" {
		delete(s.polls, item.CallID)
	}
	f := row.Work
	if f != nil && f.Action == "shell" {
		bg = f.Background
	} else if bg == 0 || item.Kind != "function_call_output" {
		return
	}
	index, ok := s.requested[item.CallID]
	delete(s.requested, item.CallID)
	if !ok && bg != 0 {
		index, ok = s.background[bg]
	}
	if !ok {
		if f == nil {
			return
		}
		index = len(s.Commands)
		s.Commands = append(s.Commands, shellCommand{CallID: item.CallID, Tail: []string{}, ID: row.ID, Command: f.Command, Background: bg != 0})
	}
	if bg != 0 {
		s.background[bg] = index
	}
	c := &s.Commands[index]
	if f != nil {
		c.Exit, c.Stopped = f.Exit, f.Stopped
	}
	c.collectOutput(item, row)
}
func (s *inspection) shellCall(id int, item codex.Item) {
	if item.Name == "shell" {
		if args, err := shell.parse(item.Arguments); err == nil {
			s.requested[item.CallID] = len(s.Commands)
			s.Commands = append(s.Commands, shellCommand{CallID: item.CallID, Tail: []string{}, ID: id, Command: args.text["command"], Background: args.background})
		}
		return
	}
	if item.Name == "shell_output" {
		var args struct{ ID uint64 }
		if json.Unmarshal([]byte(item.Arguments), &args) == nil {
			s.polls[item.CallID] = args.ID
		}
	}
}
func (c *shellCommand) collectOutput(item codex.Item, row entry[json.RawMessage]) {
	f := row.Work
	result := item.Output
	if result == "" && row.Source == "status" {
		result = item.Text
	}
	_, out, ok := strings.Cut(result, "\nstdout:\n")
	if !ok {
		return
	}
	stdout, stderr, _ := strings.Cut(out, "\nstderr:\n")
	c.addOutput(stdout)
	if f != nil && f.Error != "" {
		errText, _, _ := strings.Cut(f.Error, "\n")
		stderr = strings.TrimSuffix(stderr, "\nerror: "+errText)
	}
	c.addOutput(stderr)
}

var outputMarker = regexp.MustCompile(`\n\[\.\.\. truncated: ([0-9]+) bytes; (full output in |full output not saved: )([^\r\n]+) \.\.\.\]\n`)

var excerptMarker = regexp.MustCompile(`\n\[… truncated ([0-9]+) bytes …\]\n`)

func (c *shellCommand) addOutput(data string) {
	if data == "" {
		return
	}
	size := int64(len(data))
	if m := outputMarker.FindStringSubmatchIndex(data); m != nil {
		n, err := strconv.ParseInt(data[m[2]:m[3]], 10, 64)
		if err == nil {
			size = n
			c.Truncated = true
			if data[m[4]:m[5]] == "full output in " {
				c.Files = append(c.Files, outputFile{strings.Clone(data[m[6]:m[7]]), n})
			}
			data = data[m[1]:]
		}
	}
	if m := excerptMarker.FindStringSubmatchIndex(data); m != nil {
		n, err := strconv.ParseInt(data[m[2]:m[3]], 10, 64)
		if err == nil {
			size += n - int64(m[1]-m[0])
			c.Truncated = true
			data = data[m[1]:]
		}
	}
	c.OutputBytes += size
	for line := range strings.SplitSeq(strings.TrimSuffix(data, "\n"), "\n") {
		if len(c.Tail) == 8 {
			c.Tail = c.Tail[1:]
		}
		c.Tail = append(c.Tail, strings.Clone(strings.TrimSuffix(line, "\r")))
	}
}
