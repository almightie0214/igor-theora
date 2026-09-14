// Package bridge composes the application shell and its in-process subsystem roots.
// It delegates canonical state changes to each owning subsystem.
package bridge

import (
	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Root is the Bridge composition root. Each field is the active owner handle
// used for one Bridge process invocation; it does not retain placeholder roots.
type Root struct {
	flow   flow.Root
	crew   crew.Root
	studio *studio.Store
}
