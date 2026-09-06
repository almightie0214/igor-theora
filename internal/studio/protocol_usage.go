package studio

import "fmt"

type chatWireUsage struct {
	Input         *int64 `json:"prompt_tokens"`
	Output        *int64 `json:"completion_tokens"`
	Total         *int64 `json:"total_tokens"`
	PromptDetails *struct {
		Cached *int64 `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionDetails *struct {
		Reasoning *int64 `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

func decodeChatUsage(w *chatWireUsage) (ChatUsage, error) {
	if w == nil || w.Input == nil || w.Output == nil || w.Total == nil {
		return ChatUsage{}, fmt.Errorf("missing chat usage")
	}
	if *w.Input < 0 || *w.Output < 0 || *w.Total < *w.Input || *w.Total-*w.Input != *w.Output {
		return ChatUsage{}, fmt.Errorf("invalid chat usage")
	}
	u := ChatUsage{InputTokens: *w.Input, OutputTokens: *w.Output, TotalTokens: *w.Total, MeterRevision: UsageMeterRevision}
	var err error
	if w.PromptDetails != nil {
		u.CachedTokens, err = usageDetail(w.PromptDetails.Cached, *w.Input)
		if err != nil {
			return ChatUsage{}, err
		}
	}
	if w.CompletionDetails != nil {
		u.ReasoningTokens, err = usageDetail(w.CompletionDetails.Reasoning, *w.Output)
	}
	return u, err
}

func usageDetail(value *int64, total int64) (*uint64, error) {
	if value == nil {
		return nil, nil
	}
	if *value < 0 || *value > total {
		return nil, fmt.Errorf("invalid usage detail")
	}
	result := uint64(*value)
	return &result, nil
}

func decodeModelUsage(w *chatWireUsage, spec ModelSpec) (ChatUsage, error) {
	usage, err := decodeChatUsage(w)
	if err != nil {
		return ChatUsage{}, err
	}
	if !spec.Reasoning && usage.ReasoningTokens != nil && *usage.ReasoningTokens != 0 {
		return ChatUsage{}, fmt.Errorf("unsupported reasoning usage")
	}
	return usage, nil
}
