package studio

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

// LoopCommand is trusted WorkExecution composition input. Context is rebuilt from the
// immutable manifest; callers cannot replace Role authority or provider routes.
type LoopCommand struct {
	OnWaiting           func(context.Context, LoopResult) error `json:"-"`
	AllocationPort      *TokenAllocationPort                    `json:"-"`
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
	store     *Store
	guard     func(context.Context, CallExecutionClaim, func() error) error
	taskInput func(context.Context, CallExecutionClaim, func(TaskInputBoundary) error) error
}

type ExecutionAuthority struct {
	Guard     func(context.Context, CallExecutionClaim, func() error) error
	TaskInput func(context.Context, CallExecutionClaim, func(TaskInputBoundary) error) error
}

func NewAgentExecutor(s *Store, authority ...ExecutionAuthority) *AgentExecutor {
	e := &AgentExecutor{store: s}
	if len(authority) == 1 {
		e.guard = authority[0].Guard
		e.taskInput = authority[0].TaskInput
	}
	return e
}
