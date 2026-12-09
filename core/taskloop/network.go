package taskloop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/judge"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

type networkEntry struct {
	Host     string    `json:"host"`
	Port     int       `json:"port"`
	Commands []string  `json:"running_commands"`
	Time     time.Time `json:"time"`
	Rule     bool      `json:"rule"`
	Allow    bool      `json:"allow"`
	Reason   string    `json:"reason"`
}

type taskNetwork struct {
	memory  sandbox.NetworkMemory
	mu      sync.Mutex
	entries []networkEntry
	latest  map[string]int // Index of the last recorded decision for each host and port.
}

func (r *run) networkFile() string { return filepath.Join(r.dir, "network.jsonl") }

func (r *run) restoreNetwork(ctx context.Context) error {
	f, err := os.Open(r.networkFile())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	for {
		var row networkEntry
		err := dec.Decode(&row)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("%s: %w", f.Name(), err)
		}
		if err := r.recordNetwork(row, false); err != nil {
			return err
		}
	}
	// Rules are evaluated on each connection. Restore the latest model answer
	// so removing a rule after a restart behaves as it does during a live run.
	for _, row := range slices.Backward(r.network.entries) {
		if !row.Rule {
			r.network.memory.Decide(ctx, row.Host, row.Port, func() (bool, string) { return row.Allow, row.Reason })
		}
	}
	return nil
}

func (r *run) networkFacts() json.RawMessage {
	r.network.mu.Lock()
	defer r.network.mu.Unlock()
	data, _ := json.Marshal(r.network.entries)
	return data
}

func (r *run) recordNetwork(row networkEntry, persist bool) error {
	r.network.mu.Lock()
	defer r.network.mu.Unlock()
	key := net.JoinHostPort(row.Host, strconv.Itoa(row.Port))
	if i, ok := r.network.latest[key]; ok {
		last := r.network.entries[i]
		if last.Allow == row.Allow && last.Reason == row.Reason {
			return nil
		}
	}
	if persist {
		if err := r.appendNetwork(row); err != nil {
			return err
		}
	}
	if r.network.latest == nil {
		r.network.latest = make(map[string]int)
	}
	r.network.latest[key] = len(r.network.entries)
	r.network.entries = append(r.network.entries, row)
	return nil
}

func (r *run) appendNetwork(row networkEntry) error {
	f, err := os.OpenFile(r.networkFile(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	return errors.Join(json.NewEncoder(f).Encode(row), f.Close())
}

func (r *run) decideNetwork(ctx context.Context, raw string, port int, commands []string) (bool, string) {
	host, err := permission.NormalizeHost(raw)
	row := networkEntry{Host: host, Port: port, Commands: slices.Clone(commands), Time: time.Now().UTC()}
	if err != nil {
		row.Host = raw
		row.Reason = err.Error()
	} else {
		rules, err := permission.Load(r.opts.Home, r.opts.Profile)
		if err != nil {
			row.Reason = err.Error()
		} else {
			row.Allow, row.Reason, row.Rule = rules.Network(r.task.Repo, host)
			if !row.Rule {
				row.Allow, row.Reason = r.network.memory.Decide(ctx, host, port, func() (bool, string) {
					checker := judge.Checker{Home: r.opts.Home, Profile: r.opts.Profile, Client: r.opts.Client, Roles: r.opts.roles, Usage: r.networkUsage}
					work := jsonText(map[string]any{"outcome": r.task.Outcome, "criteria": r.task.Criteria, "out_of_scope": r.task.OutOfScope, "constraints": r.task.Constraints})
					return checker.Network(ctx, work, commands, host, port)
				})
			}
		}
	}
	if err := r.recordNetwork(row, true); err != nil {
		r.abort(err)
		return false, err.Error()
	}
	return row.Allow, row.Reason
}

func (r *run) networkUsage(resp codex.Response) error {
	r.mu.Lock()
	round := r.round
	r.mu.Unlock()
	p := usageProvider{run: r, role: "judge"}
	return p.record(round, resp, nil)
}
