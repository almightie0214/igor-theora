package studio

import "encoding/json"

type InvocationScope struct {
	Provider  string `json:"provider"`
	Principal string `json:"principal"`
	Model     string `json:"model"`
	Protocol  string `json:"protocol"`
}

type InvocationPrivateRef struct {
	Scope     InvocationScope `json:"scope"`
	Reference string          `json:"reference"`
}

type InvocationToolDefinition struct {
	Name   string          `json:"name"`
	Schema json.RawMessage `json:"schema"`
}

// InvocationToolCall is observed native intent, never Crew execution authority.
// Existing ToolCall remains the broker's authorized filesystem command.
type InvocationToolCall struct {
	ID         string          `json:"id"`
	Invocation string          `json:"invocation"`
	Name       string          `json:"name"`
	Arguments  json.RawMessage `json:"arguments"`
}

type InvocationToolResult struct {
	Consumption    string                    `json:"consumption,omitempty"`
	Call           string                    `json:"call"`
	Invocation     string                    `json:"invocation"`
	Status         ToolStatus                `json:"status"`
	Output         string                    `json:"output"`
	OutputEncoding string                    `json:"output_encoding,omitempty"`
	Source         string                    `json:"source"`
	EffectReceipt  string                    `json:"effect_receipt"`
	Size           uint64                    `json:"size,omitempty"`
	Truncated      bool                      `json:"truncated,omitempty"`
	Projection     *InvocationToolProjection `json:"projection,omitempty"`
}

type InvocationSourceVisibility string

const InvocationContentRetrieval = "retrieval"

const (
	InvocationSourceInline    InvocationSourceVisibility = "inline"
	InvocationSourceExactOpen InvocationSourceVisibility = "exact_open"
)

// InvocationToolProjection identifies the durable original behind a bounded
// public Tool result. It carries no copy of the original body.
type InvocationToolProjection struct {
	OriginRun     AgentRunID                 `json:"origin_run"`
	Invocation    string                     `json:"invocation"`
	Call          string                     `json:"call"`
	Receipt       string                     `json:"receipt"`
	OutputDigest  [32]byte                   `json:"output_digest"`
	PublicDigest  [32]byte                   `json:"public_digest"`
	VisibleDigest [32]byte                   `json:"visible_digest"`
	OriginalSize  uint64                     `json:"original_size"`
	Truncated     bool                       `json:"truncated"`
	Visibility    InvocationSourceVisibility `json:"visibility"`
	ExactOpen     string                     `json:"exact_open,omitempty"`
}

// InvocationProjectionSource is owner evidence used to construct, but not
// stored alongside, an active invocation projection.
type InvocationProjectionSource struct {
	OriginRun    AgentRunID
	Invocation   string
	Call         string
	Receipt      string
	OutputDigest [32]byte
	PublicDigest [32]byte
	OriginalSize uint64
	ExactOpen    bool
}

// Content order is semantic. Private continuation is never a public content kind.
type InvocationContent struct {
	Phase  string                `json:"phase,omitempty"`
	ID     string                `json:"id"`
	Kind   string                `json:"kind"`
	Role   string                `json:"role"`
	Text   string                `json:"text,omitempty"`
	Call   *InvocationToolCall   `json:"call,omitempty"`
	Result *InvocationToolResult `json:"result,omitempty"`
}

// InvocationRetrievalBinding reauthorizes one quoted, untrusted evidence range
// immediately before its provider request becomes a durable HTTP intent.
type InvocationRetrievalBinding struct {
	ContentID        string   `json:"content_id"`
	Observation      string   `json:"observation"`
	Source           string   `json:"source"`
	Revision         [32]byte `json:"revision"`
	ProjectionDigest [32]byte `json:"projection_digest"`
	DeliveredDigest  [32]byte `json:"delivered_digest"`
	Start            int      `json:"start"`
	End              int      `json:"end"`
}

type InvocationBudget struct {
	MaxOutputTokens *uint64 `json:"max_output_tokens"`
	MonetaryCap     *uint64 `json:"monetary_cap_microusd"`
}

type InvocationRequest struct {
	Session            string                       `json:"session,omitempty"`
	ID                 string                       `json:"id"`
	Scope              InvocationScope              `json:"scope"`
	RouteRevision      string                       `json:"route_revision"`
	CapabilityRevision string                       `json:"capability_revision"`
	Effort             string                       `json:"effort,omitempty"`
	Tier               string                       `json:"tier,omitempty"`
	Required           []Capability                 `json:"required"`
	Instructions       []string                     `json:"instructions"`
	Content            []InvocationContent          `json:"content"`
	Retrieval          []InvocationRetrievalBinding `json:"retrieval,omitempty"`
	Tools              []InvocationToolDefinition   `json:"tools"`
	OutputContract     string                       `json:"output_contract"`
	Budget             InvocationBudget             `json:"budget"`
	Private            []InvocationPrivateRef       `json:"private"`
}

// Nil Value means unknown, not zero. Inclusion and source are dimension-specific.
type InvocationMeasure struct {
	Value     *uint64 `json:"value"`
	Unit      string  `json:"unit"`
	Inclusion string  `json:"inclusion"`
	Source    string  `json:"source"`
}
type InvocationUsage struct {
	Input      InvocationMeasure `json:"input"`
	Output     InvocationMeasure `json:"output"`
	CacheRead  InvocationMeasure `json:"cache_read"`
	CacheWrite InvocationMeasure `json:"cache_write"`
	Reasoning  InvocationMeasure `json:"reasoning"`
}

// Terminal reason, delivery, and remote effect are separate observations.
type InvocationTerminal struct {
	Reason   string `json:"reason"`
	Delivery string `json:"delivery"`
	Effect   string `json:"effect"`
	Evidence string `json:"evidence"`
}

type InvocationEvent struct {
	Invocation string              `json:"invocation"`
	ID         string              `json:"id"`
	Sequence   uint64              `json:"sequence"`
	Kind       string              `json:"kind"`
	Content    *InvocationContent  `json:"content,omitempty"`
	Delta      string              `json:"delta,omitempty"`
	Item       string              `json:"item,omitempty"`
	Usage      *InvocationUsage    `json:"usage,omitempty"`
	Terminal   *InvocationTerminal `json:"terminal,omitempty"`
}

type InvocationResult struct {
	Invocation string              `json:"invocation"`
	Content    []InvocationContent `json:"content"`
	Usage      InvocationUsage     `json:"usage"`
	Terminal   InvocationTerminal  `json:"terminal"`
}

// NativeCallMapping is internal adapter evidence, not a global execution key.
type NativeCallMapping struct {
	Provider   string `json:"provider"`
	Invocation string `json:"invocation"`
	NativeItem string `json:"native_item"`
	NativeCall string `json:"native_call"`
	StudioCall string `json:"studio_call"`
	NativeName string `json:"native_name,omitempty"`
}
