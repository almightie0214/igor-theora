package gate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// tailOutput is how much of a cancelled command's interleaved output a stopped check keeps.
const tailOutput = 4 << 10

// StoppedCheck is where a human stopped a command: its argv, elapsed time, output tail and open units.
// A command that ended normally contributes nothing.
type StoppedCheck struct {
	Commands []StoppedCommand `json:"commands"`
}

type StoppedCommand struct {
	Argv            []string `json:"argv"`
	Seconds         float64  `json:"seconds"`
	Tail            string   `json:"tail,omitempty"`
	Units           []string `json:"units,omitempty"`
	PendingPackages []string `json:"pending_packages,omitempty"`
}

// StoppedPosition reads the commands a cancellation ended; nil means the run never stopped a command.
func StoppedPosition(report Report) *StoppedCheck {
	var stopped StoppedCheck
	for _, command := range report.Commands {
		if !command.stopped && command.Tail == nil && command.Units == nil {
			continue
		}
		argv := command.DefinitionArgv
		if len(argv) == 0 {
			argv = command.Argv
		}
		stopped.Commands = append(stopped.Commands, StoppedCommand{
			Argv:            argv,
			Seconds:         command.Duration.Seconds(),
			Tail:            string(command.Tail),
			Units:           command.Units,
			PendingPackages: command.pendingPackages,
		})
	}
	if len(stopped.Commands) == 0 {
		return nil
	}
	return &stopped
}

// unseenPackages lists affected packages that produced no result line before cancellation (reference only).
func (p *commandProgress) unseenPackages() []string {
	if !p.affected || p.Packages <= 0 || p.Done >= p.Packages {
		return nil
	}
	matchedSeen := make(map[string]bool)
	seenPkg := make(map[string]bool)
	for _, pkg := range p.packages {
		rel := strings.TrimPrefix(pkg, "./")
		if rel == "." {
			continue
		}
		for seen := range p.seen {
			if seen == rel || strings.HasSuffix(seen, "/"+rel) {
				seenPkg[pkg] = true
				matchedSeen[seen] = true
			}
		}
	}
	if len(p.seen) > len(matchedSeen) {
		seenPkg["."] = true
	}
	var pending []string
	for _, pkg := range p.packages {
		if !seenPkg[pkg] {
			pending = append(pending, pkg)
		}
	}
	return pending
}

// commandUnitFile names the file a runner appends its START/END lines to; a run without a temp directory keeps none.
func commandUnitFile(dir string, index int) string {
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, fmt.Sprintf("unit-%d.txt", index))
}

// unitFileSet owns the per-command unit files under the run's temp directory and removes them afterwards.
type unitFileSet struct {
	dir   string
	paths []string
}

func (u *unitFileSet) path(index int) string {
	if u.dir == "" {
		return ""
	}
	if err := os.MkdirAll(u.dir, 0700); err != nil {
		return ""
	}
	name := commandUnitFile(u.dir, index)
	u.paths = append(u.paths, name)
	return name
}

func (u *unitFileSet) cleanup() error {
	var err error
	for _, name := range u.paths {
		if rmErr := os.Remove(name); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			err = errors.Join(err, rmErr)
		}
	}
	return err
}

// unfinishedUnits reports the units that started and never ended, sorted; a missing file reports none.
func unfinishedUnits(path string) []string {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	started, ended := make(map[string]bool), make(map[string]bool)
	for line := range strings.SplitSeq(string(data), "\n") {
		op, id, ok := strings.Cut(strings.TrimSuffix(line, "\r"), " ")
		if !ok || id == "" {
			continue
		}
		switch op {
		case "START":
			started[id] = true
		case "END":
			ended[id] = true
		}
	}
	var open []string
	for id := range started {
		if !ended[id] {
			open = append(open, id)
		}
	}
	sort.Strings(open)
	return open
}

// tailBuffer keeps the last tailOutput bytes of a command's interleaved streams for a stopped command.
type tailBuffer struct {
	mu   sync.Mutex
	data []byte
}

func (t *tailBuffer) write(data []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(data) >= tailOutput {
		t.data = append(t.data[:0], data[len(data)-tailOutput:]...)
		return
	}
	if keep := tailOutput - len(data); len(t.data) > keep {
		t.data = t.data[len(t.data)-keep:]
	}
	t.data = append(t.data, data...)
}

func (t *tailBuffer) bytes() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]byte(nil), t.data...)
}
