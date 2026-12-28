package session

import (
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

type shellCommand struct {
	Network     []string     `json:"network,omitempty"`
	At          string       `json:"at"`
	NotRun      string       `json:"not_run,omitempty"`
	Error       string       `json:"error,omitempty"` // the worker failed around a command that returned an exit code or stop
	Cut         bool         `json:"cut,omitzero"`
	StopText    string       `json:"stop_text,omitempty"`
	ID          int          `json:"id"`
	Command     string       `json:"command"`
	Exit        *int         `json:"exit_code"`
	Stopped     string       `json:"stopped"`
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
		s.shellCall(row.ID, row.At, item)
		return
	}
	bg := s.polls[item.CallID]
	if item.Kind == "function_call_output" {
		delete(s.polls, item.CallID)
	}
	f := row.Work
	if f != nil && f.Action == "shell" {
		bg = f.Background
	} else if item.Kind != "function_call_output" {
		return
	}
	index, ok := s.requested[item.CallID]
	delete(s.requested, item.CallID)
	if !ok && bg != 0 {
		index, ok = s.background[bg]
	}
	if !ok {
		return
	}
	if bg != 0 {
		s.background[bg] = index
	}
	s.Commands[index].result(row, item, bg)
}

func (c *shellCommand) result(row entry[json.RawMessage], item codex.Item, bg uint64) {
	f := row.Work
	if row.Cut {
		c.Cut = true
		c.addOutput(cmp.Or(item.Output, item.Text))
		return
	}
	// A refused call never reached the worker.
	if bg == 0 && f == nil {
		first, _, _ := strings.Cut(item.Output, "\n")
		c.NotRun = strings.TrimPrefix(first, "error: ")
		c.addOutput(item.Output)
		return
	}
	// Without an exit code the command may not have started or its end was
	// lost; either way it has no result, and the output says why.
	if f != nil && f.Exit == nil && f.Error != "" {
		c.Cut = true
		c.addOutput(cmp.Or(item.Output, item.Text))
		return
	}
	if f != nil {
		c.Exit, c.Stopped, c.Error = f.Exit, f.Stopped, f.Fault()
		if why := sandbox.StopText(f.Stopped); why != nil {
			c.StopText = why.Error()
		}
	}
	c.collectOutput(item, row)
}
func (s *inspection) shellCall(id int, at string, item codex.Item) {
	if item.Name == "shell" {
		var args struct{ Command string }
		_ = json.Unmarshal([]byte(item.Arguments), &args)
		command := args.Command
		if command == "" {
			command = "shell"
		}
		s.requested[item.CallID] = len(s.Commands)
		s.Commands = append(s.Commands, shellCommand{At: at, Tail: []string{}, ID: id, Command: command})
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
	if result == "" && (row.Source == "status" || isCompletion(row.Work)) {
		result = item.Text
	}
	head, out, ok := strings.Cut(result, "\nstdout:\n")
	if !ok {
		return
	}
	for line := range strings.SplitSeq(head, "\n") {
		// WorkFact has no network field. Only the generated header precedes stdout.
		if slices.ContainsFunc(blockedHeaders, func(prefix string) bool { return strings.HasPrefix(line, prefix) }) && !slices.Contains(c.Network, line) {
			c.Network = append(c.Network, line)
		}
	}
	stdout, stderr, _ := strings.Cut(out, "\nstderr:\n")
	c.addOutput(stdout)
	// The worker's error is shown on its own, not as the command's output.
	if f != nil && f.Error != "" {
		stderr = strings.TrimSuffix(stderr, "\nerror: "+f.Error)
	}
	c.addOutput(stderr)
}

// The saved command has no network field, so its header is recognized in every language.
var blockedHeaders = func() (prefixes []string) {
	for _, l := range lang.Languages() {
		before, _, _ := strings.Cut(l.Say("네트워크 막힘: %s — %s", "\x00", ""), "\x00")
		prefixes = append(prefixes, before)
	}
	return prefixes
}()

var outputMarker = regexp.MustCompile(`\n\[\.\.\. truncated: ([0-9]+) bytes; (?:(?:full output|head and tail) in ([^\r\n]+)|full output not saved: [^\r\n]+) \.\.\.\]\n`)

// OutputPaths lists the saved files linked from a tool result.
func OutputPaths(output string) []string {
	var paths []string
	for _, m := range outputMarker.FindAllStringSubmatch(output, -1) {
		if m[2] != "" {
			paths = append(paths, m[2])
		}
	}
	return paths
}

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
			if m[4] >= 0 {
				c.Files = append(c.Files, outputFile{strings.Clone(data[m[4]:m[5]]), n})
			}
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
