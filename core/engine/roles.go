package engine

import "github.com/almightie0214/igor-theora/core/codex"

type Role struct {
	Fallback                             []codex.Target
	Provider, Model, Effort, ServiceTier string
	ContextTokens                        int
}
type Roles struct{ Implementer, Reviewer, Curator, Retro, Checker, Librarian Role }
