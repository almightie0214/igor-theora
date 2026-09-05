// Package studio owns rooms, agent lanes, model invocation, tools, and workspaces.
// It does not decide Graph lifecycle or modify Crew authority.
package studio

// Root is the typed Studio bootstrap boundary.
type Root struct{}

// New constructs the Studio bootstrap root.
func New() Root {
	return Root{}
}
