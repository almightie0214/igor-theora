// Package flow owns Goal, Task, Graph, Node, Edge, and NodeRun lifecycle.
// It does not own agents, rooms, provider execution, or Bridge process control.
package flow

// Root is the typed Flow bootstrap boundary.
type Root struct{ store *store }

// New constructs the Flow bootstrap root.
func New() Root {
	return Root{}
}
