// Package bridge composes the application shell and its in-process subsystem roots.
// It delegates canonical state changes to each owning subsystem.
package bridge

import (
	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Root is the Bridge composition root.
type Root struct {
	flow   flow.Root
	crew   crew.Root
	studio studio.Root
}

// New constructs each distinct subsystem boundary.
func New() Root {
	return Root{
		flow:   flow.New(),
		crew:   crew.New(),
		studio: studio.New(),
	}
}
