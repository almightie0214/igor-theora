package studio

// LoopCommand is trusted NodeRun composition input. Context is rebuilt from the
// immutable manifest; callers cannot replace Role authority or provider routes.
type LoopCommand struct {
	cursor              *int64
	Claim               *CallExecutionClaim `json:"-"`
	CodexComposition    bool                `json:",omitempty"`
	NativeRequestDigest string              `json:",omitempty"`
	Lane                LaneRef
	Run                 AgentRunID
	MaxOutputTokens     int
	Progress            ProgressPolicy
	ProcessAuthority    *ProcessToolAuthority `json:"-"`
}

type AgentExecutor struct {
	store        *Store
	reservations ReservationPort
}

func NewAgentExecutor(s *Store, reservations ReservationPort) *AgentExecutor {
	return &AgentExecutor{s, reservations}
}
