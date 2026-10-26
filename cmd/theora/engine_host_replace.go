package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/engine"
)

type hostSwitchEngine interface {
	LockSwitch()
	CanSwitch(context.Context, bool) (bool, error)
	CancelSwitch()
	UnlockSwitch()
}

type hostSwitchProject struct {
	path   string
	engine hostSwitchEngine
}

type hostReplace struct {
	logger        *slog.Logger
	mu            sync.Mutex
	now           func() time.Time
	wake          func()
	source        string
	head          string
	pending       bool
	forcedChecked bool // A deadline-mode decision has started for this pending candidate.
	since         time.Time
}

type hostProjectSwitch struct {
	host *hostReplace
	key  string
}

func (r *hostReplace) project(key string) engine.Switch {
	return hostProjectSwitch{host: r, key: key}
}

// Replacing the source replaces its engine lifetime, not just permission to start another build.
func (h *engineHost) assignSource(key string) {
	h.replace.mu.Lock()
	source := h.replace.source
	h.replace.mu.Unlock()
	if source == key {
		return
	}
	if old := h.projects[source]; old != nil {
		h.leave(source, old)
		return
	}
	h.replace.setSource(key)
	if next := h.projects[key]; next != nil {
		next.engine.Wake()
	}
}

// stateMu keeps the published path paired with the source owner's project observation.
func (h *engineHost) sourceProjectLocked() string {
	h.replace.mu.Lock()
	defer h.replace.mu.Unlock()
	return h.states[h.replace.source].Path
}

func (r *hostReplace) setSource(key string) {
	r.mu.Lock()
	r.source = key
	r.mu.Unlock()
}

func (p hostProjectSwitch) BuildEnabled() bool {
	r := p.host
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.source != "" && r.source == p.key
}

func (p hostProjectSwitch) Ready(head string) {
	r := p.host
	r.mu.Lock()
	if r.source != p.key || r.source == "" {
		r.mu.Unlock()
		return
	}
	r.offer(head)
	r.mu.Unlock()
	if r.wake != nil {
		r.wake()
	}
}

// Caller holds mu so a Ready cannot overtake a candidate inspection.
func (r *hostReplace) offer(head string) {
	changed := !r.pending || r.head != head
	r.head = head
	if !r.pending {
		r.since = r.now()
		r.pending, r.forcedChecked = true, false
	}
	if changed {
		r.logPending()
	}
}

func (h *engineHost) checkCandidate(ctx context.Context) {
	requested := false
	if h.signals != nil {
		h.signals.consumeReplace()
		requested = h.signals.takeReplace()
	}
	if h.binary == "" {
		return
	}
	h.replace.mu.Lock()
	defer h.replace.mu.Unlock()
	read := h.binaryRevision
	if read == nil {
		read = readBinaryRevision
	}
	head, err := read(ctx, h.binary+".new")
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		h.logger.Warn("read replacement candidate", "error", err)
		return
	}
	if skip := os.Getenv("THEORA_REBUILD_SKIP"); !h.candidateChecked && !requested && skip != "" && head == skip {
		h.logger.Warn("replacement candidate skipped after failure", "head", head)
		return
	}
	if head != h.revision() {
		h.replace.offer(head)
		h.Wake()
	}
}

func (p hostProjectSwitch) Pending() bool {
	r := p.host
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pending
}

func (r *hostReplace) deadline() time.Time {
	at, _ := r.deadlineState()
	return at
}

func (r *hostReplace) deadlineState() (time.Time, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.pending {
		return time.Time{}, false
	}
	return r.since.Add(3 * time.Minute), r.forcedChecked
}

func (r *hostReplace) decide(ctx context.Context, projects []hostSwitchProject) (ready bool, err error) {
	r.mu.Lock()
	pending := r.pending
	forced := pending && !r.now().Before(r.since.Add(3*time.Minute))
	if forced {
		r.forcedChecked = true
	}
	r.mu.Unlock()
	if !pending {
		return false, nil
	}
	paths, verdicts := make([]string, 0, len(projects)), []string{}
	for _, project := range projects {
		paths = append(paths, project.path)
	}
	// Engine callbacks also take mu; never hold it while acquiring engine locks.
	for _, project := range projects {
		project.engine.LockSwitch()
	}
	defer func() {
		for i := len(projects) - 1; i >= 0; i-- {
			projects[i].engine.UnlockSwitch()
		}
	}()
	// Ready runs under the project locks; its head must come from the same snapshot.
	r.mu.Lock()
	head := r.head
	r.mu.Unlock()
	defer func() {
		if !ready {
			r.logCheck(head, forced, paths, verdicts, false, err)
		}
	}()
	safe := true
	for _, project := range projects {
		ok, err := project.engine.CanSwitch(ctx, forced)
		verdicts = append(verdicts, switchVerdict(ok, err))
		if err != nil {
			return false, err
		}
		safe = safe && ok
	}
	if !safe {
		return false, nil
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	r.logCheck(head, forced, paths, verdicts, true, nil)
	for _, project := range projects {
		project.engine.CancelSwitch()
	}
	return true, nil
}
