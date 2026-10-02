// Package flow owns Goal, Task, Graph, WorkUnit, WorkDependency, and execution lifecycle.
// It does not own agents, rooms, provider execution, or Bridge process control.
package flow

// Root is the typed Flow bootstrap boundary.
type Root struct{ store *store }

// Shutdown closes mutation admission and waits for admitted transactions. Running
// executions remain durable for recovery; the borrowed database stays caller-owned.
func (r Root) Shutdown() {
	if r.store == nil {
		return
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	r.store.writer.Lock()
	defer r.store.writer.Unlock()
	r.store.closed = true
	r.store.closeMetadataChanges()
}

// New constructs the Flow bootstrap root.
func New() Root {
	return Root{}
}
