package conversation

import (
	"crypto/rand"
	"errors"
	"maps"
	"slices"
	"sync"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

type GrantRequest struct {
	Ticket string `json:"ticket"`
	Path   string `json:"path"`
	Tree   bool   `json:"tree"`
}

type grantEntry struct {
	denied *sandbox.AccessDenied
	source string
	busy   bool
}

// Cleanup errors are replaceable, unlike historical notices. Publishing a
// retry updates the live buttons without waiting for a console restart.
type accessRequests struct {
	mu      sync.Mutex
	tickets map[string]*grantEntry
	cleanup map[string]error
}

// Joined errors may contain several denials from one invocation of acl forget.
func deniedPaths(err error, paths map[string]*sandbox.AccessDenied) {
	switch e := err.(type) {
	case *sandbox.AccessDenied:
		paths[fileio.NormalizedPath(e.Path())] = e
	case interface{ Unwrap() []error }:
		for _, inner := range e.Unwrap() {
			deniedPaths(inner, paths)
		}
	case interface{ Unwrap() error }:
		deniedPaths(e.Unwrap(), paths)
	}
}

func (a *accessRequests) update(source string, err error, cleanup bool) []string {
	paths := map[string]*sandbox.AccessDenied{}
	deniedPaths(err, paths)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.tickets == nil {
		a.tickets = make(map[string]*grantEntry)
		a.cleanup = make(map[string]error)
	}
	if cleanup {
		if err == nil {
			delete(a.cleanup, source)
		} else {
			a.cleanup[source] = err
		}
	}
	var tickets []string
	for ticket, item := range a.tickets {
		if item.source != source {
			continue
		}
		key := fileio.NormalizedPath(item.denied.Path())
		if d := paths[key]; d == nil || !d.SameTarget(item.denied) {
			delete(a.tickets, ticket)
			continue
		}
		delete(paths, key)
		tickets = append(tickets, ticket)
	}
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		ticket := rand.Text()
		a.tickets[ticket] = &grantEntry{denied: paths[path], source: source}
		tickets = append(tickets, ticket)
	}
	return tickets
}

func (item *grantEntry) request(ticket string) GrantRequest {
	return GrantRequest{ticket, item.denied.Path(), item.denied.Tree()}
}

func (a *accessRequests) active(tickets []string) []GrantRequest {
	a.mu.Lock()
	defer a.mu.Unlock()
	var grants []GrantRequest
	for _, ticket := range tickets {
		if item := a.tickets[ticket]; item != nil {
			grants = append(grants, item.request(ticket))
		}
	}
	return grants
}

func (e *Engine) CleanupStatus() (error, []GrantRequest) {
	a := &e.access
	a.mu.Lock()
	defer a.mu.Unlock()
	var problems []error
	for _, source := range slices.Sorted(maps.Keys(a.cleanup)) {
		problems = append(problems, a.cleanup[source])
	}
	byPath := map[string]GrantRequest{}
	for _, ticket := range slices.Sorted(maps.Keys(a.tickets)) {
		item := a.tickets[ticket]
		if a.cleanup[item.source] != nil {
			path := item.denied.Path()
			byPath[fileio.NormalizedPath(path)] = item.request(ticket)
		}
	}
	var grants []GrantRequest
	for _, key := range slices.Sorted(maps.Keys(byPath)) {
		grants = append(grants, byPath[key])
	}
	return errors.Join(problems...), grants
}

// Never accept a path from a browser or hold the lock during UAC.
func (e *Engine) GrantAccess(ticket string) error {
	if err := e.waitForSweep(e.ctx); err != nil {
		return err
	}
	a := &e.access
	a.mu.Lock()
	item := a.tickets[ticket]
	if item == nil || item.busy {
		a.mu.Unlock()
		return lang.Errorf("이미 처리 중이거나 만료된 권한 요청")
	}
	item.busy = true
	a.mu.Unlock()
	err := item.denied.Grant()
	a.mu.Lock()
	item.busy = false
	if err == nil {
		for key, other := range a.tickets {
			if (item.denied.Tree() || !other.denied.Tree()) && sameDirectory(item.denied.Path(), other.denied.Path()) {
				delete(a.tickets, key)
			}
		}
	}
	a.mu.Unlock()
	if err == nil {
		e.boxMu.Lock()
		if item.denied.Tree() {
			e.refreshWorkers(item.denied.Path())
		}
		e.retryCleanup(e.ctx, 0)
		e.boxMu.Unlock()
	}
	return err
}

func (a *accessRequests) cleanupTickets(err error) []string {
	paths := map[string]*sandbox.AccessDenied{}
	deniedPaths(err, paths)
	a.mu.Lock()
	defer a.mu.Unlock()
	var tickets []string
	for ticket, item := range a.tickets {
		key := fileio.NormalizedPath(item.denied.Path())
		if d := paths[key]; d != nil && a.cleanup[item.source] != nil && d.SameTarget(item.denied) {
			tickets = append(tickets, ticket)
			delete(paths, key)
		}
	}
	return tickets
}

// The caller holds boxMu. Retire only for new commands. An occupied
// worker stays alive until its last background job has finished.
func (e *Engine) refreshWorkers(path string) {
	// openBox publishes under this lock, including workers that
	// have not yet been installed as their executor's current one.
	for _, box := range e.activeRecords {
		if box == nil {
			continue
		}
		for _, root := range box.scope.Write {
			if inside(root, path) {
				box.refresh.Store(true)
				break
			}
		}
	}
}
