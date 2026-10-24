package main

import (
	"context"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/engine"
)

type hostSwitchEngine interface {
	LockSwitch()
	CanSwitch(context.Context) (bool, error)
	CancelSwitch()
	UnlockSwitch()
}

type hostReplace struct {
	mu      sync.Mutex
	now     func() time.Time
	wake    func()
	source  string
	head    string
	pending bool
	since   time.Time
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
	r.head = head
	if !r.pending {
		r.since = r.now()
		r.pending = true
	}
	r.mu.Unlock()
	if r.wake != nil {
		r.wake()
	}
}

func (p hostProjectSwitch) Pending() bool {
	r := p.host
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pending
}

func (r *hostReplace) deadline() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.pending {
		return time.Time{}
	}
	return r.since.Add(3 * time.Minute)
}

func (r *hostReplace) decide(ctx context.Context, projects []hostSwitchEngine) (bool, error) {
	r.mu.Lock()
	pending := r.pending
	forced := pending && !r.now().Before(r.since.Add(3*time.Minute))
	r.mu.Unlock()
	if !pending {
		return false, nil
	}
	// Engine callbacks also take mu; never hold it while acquiring engine locks.
	for _, project := range projects {
		project.LockSwitch()
	}
	defer func() {
		for i := len(projects) - 1; i >= 0; i-- {
			projects[i].UnlockSwitch()
		}
	}()
	if !forced {
		safe := true
		for _, project := range projects {
			ok, err := project.CanSwitch(ctx)
			if err != nil {
				return false, err
			}
			safe = safe && ok
		}
		if !safe {
			return false, nil
		}
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	for _, project := range projects {
		project.CancelSwitch()
	}
	return true, nil
}
