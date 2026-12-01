package engine

import "github.com/almightie0214/igor-theora/core/codex"

type Role struct {
	Fallback                             []codex.Target
	Provider, Model, Effort, ServiceTier string
	ContextTokens                        int
}
type Roles struct{ Implementer, Reviewer, Librarian Role }

// Relevant selection retains its reserved-task predicate without a curator runtime.
func curatorTask(string) bool { return false }
