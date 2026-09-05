// Package crew owns agents, roles, skills, and tool authority.
// It does not select runtime providers or write Flow or Studio state.
package crew

// Root is the typed Crew bootstrap boundary.
type Root struct{}

// New constructs the Crew bootstrap root.
func New() Root {
	return Root{}
}
