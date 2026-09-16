package studio

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

// LoopCommand is trusted NodeRun composition input. Context is rebuilt from the
// immutable manifest; callers cannot replace Role authority or provider routes.
type LoopCommand struct {
	AllocationPort      *TokenAllocationPort `json:"-"`
	conductor           func(context.Context, budgetplan.Request) (budgetplan.Assessment, error)
	cursor              *int64
	Claim               *CallExecutionClaim `json:"-"`
	CodexComposition    bool                `json:",omitempty"`
	NativeRequestDigest string              `json:",omitempty"`
	Lane                LaneRef
	Run                 AgentRunID
	MaxOutputTokens     int
	Progress            ProgressPolicy
	ProcessAuthority    *ToolEffectAuthority                           `json:"-"`
	Briefing            json.RawMessage                                `json:"-"`
	BriefingPort        func(context.Context) (json.RawMessage, error) `json:"-"`
}

type AgentExecutor struct {
	store        *Store
	reservations ReservationPort
}

func NewAgentExecutor(s *Store, reservations ReservationPort) *AgentExecutor {
	return &AgentExecutor{s, reservations}
}
