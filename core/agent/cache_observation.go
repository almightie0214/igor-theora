package agent

import (
	"bytes"
	"encoding/json"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

// Below this input size the provider has no prefix worth caching.
const cacheMinInput = 4096

const cacheHitGap, cacheLongGap = 5 * time.Minute, 60 * time.Minute

const (
	cachePrefix  = "prefix"
	cacheTarget  = "target"
	cacheGap60   = "gap_60"
	cacheGap560  = "gap_5_60"
	cacheUnknown = "unknown"
	cacheHit560  = "hit_5_60"
	cacheHit60   = "hit_60"
)

type CacheBasis struct {
	Request        codex.Request
	At             time.Time
	Response       codex.Response
	RefreshRequest *codex.Request
	RefreshTarget  codex.TargetAccount
	RefreshAt      time.Time
	Compacted      bool
}

type cacheRecord struct {
	Add            map[string]int `json:"Add"`
	Result         string         `json:"Result"`
	GapSeconds     int            `json:"GapSeconds"`
	TTL            string         `json:"TTL"`
	PrevInput      int            `json:"PrevInput"`
	PrevInputKnown bool           `json:"PrevInputKnown"`
	Kept           bool           `json:"Kept,omitempty"`
}

type responseRecord struct {
	codex.Response
	Cache         any  `json:"Cache"`
	LookDelivered bool `json:"look_delivered,omitempty"`
}

// Cache comparisons exclude compaction requests, which use a different prompt.
type cacheState struct {
	instructions string
	tools        []byte
	items        []codex.Item
	sent         time.Time
	target       codex.TargetAccount
	ttl          string
	input        int
	inputKnown   bool
	used         bool
	compacted    bool
	refresh      *cacheState
}

func (prev cacheState) judge(req codex.Request, sent time.Time, resp codex.Response) (cacheRecord, bool) {
	record := cacheRecord{}
	if kept := prev.keptTokens(req, sent, resp); kept > 0 {
		record.Add, record.Kept = map[string]int{"ka_kept_tokens": kept}, true
	}
	if !prev.used || prev.input < cacheMinInput || prev.ttl != resp.CacheTTL {
		return record, false
	}
	gap := sent.Sub(prev.sent)
	record.GapSeconds, record.TTL, record.PrevInput = int(gap/time.Second), resp.CacheTTL, prev.input
	record.PrevInputKnown = prev.inputKnown
	if resp.Usage.CachedInput*2 < prev.input {
		record.Result = prev.breakReason(req, gap, resp.Target())
	} else {
		record.Result = hitResult(gap)
	}
	return record, true
}

func (prev cacheState) breakReason(req codex.Request, gap time.Duration, target codex.TargetAccount) string {
	switch {
	case req.Instructions != prev.instructions || !bytes.Equal(toolsKey(req.Tools), prev.tools) || prev.kept(req) < len(prev.items):
		if prev.compacted {
			return "compaction"
		}
		return cachePrefix
	case target != prev.target:
		return cacheTarget
	case gap >= cacheLongGap:
		return cacheGap60
	case gap >= cacheHitGap:
		return cacheGap560
	}
	return cacheUnknown
}

// Compare against the previous complete request, not an intervening checkpoint.
func (prev cacheState) kept(req codex.Request) int {
	keep := 0
	for keep < len(req.Items) && keep < len(prev.items) && sameItem(req.Items[keep], prev.items[keep]) {
		keep++
	}
	return keep
}

// Match request-record equality even when Go-only fields differ.
func sameItem(item codex.Item, kept codex.Item) bool {
	first, err := json.Marshal(item)
	if err != nil {
		return false
	}
	second, err := json.Marshal(kept)
	return err == nil && bytes.Equal(first, second)
}

func hitResult(gap time.Duration) string {
	switch {
	case gap >= cacheLongGap:
		return cacheHit60
	case gap >= cacheHitGap:
		return cacheHit560
	}
	return ""
}

// Copy items so later conversation appends cannot change this prefix.
func cacheNext(req codex.Request, sent time.Time, resp codex.Response) cacheState {
	return cacheState{used: true, instructions: req.Instructions, tools: toolsKey(req.Tools),
		items: append([]codex.Item(nil), req.Items...), sent: sent, target: resp.Target(),
		ttl: resp.CacheTTL, input: resp.Usage.Input,
		inputKnown: resp.Usage.Known.Input}
}

func toolsKey(tools []codex.ToolSpec) []byte {
	var key []byte
	for _, tool := range tools {
		key = append(key, tool.Name...)
		key = append(key, tool.Description...)
		key = append(key, tool.Parameters...)
		key = append(key, 0)
	}
	return key
}

func storedResponse(resp codex.Response, record cacheRecord, judged bool) responseRecord {
	add := cacheCosts(resp.Usage, "")
	for key, value := range record.Add {
		add[key] = value
	}
	record.Add = add
	if !judged {
		return responseRecord{Response: resp, Cache: struct {
			Add  map[string]int
			Kept bool `json:"Kept,omitempty"`
		}{add, record.Kept}}
	}
	if record.Result != "" && record.Result != cacheHit560 && record.Result != cacheHit60 {
		record.Add["reinput"] = resp.Usage.Input - resp.Usage.CachedInput
	}
	return responseRecord{Response: resp, Cache: record}
}

func cacheCosts(usage codex.Usage, prefix string) map[string]int {
	return map[string]int{prefix + "input": usage.Input, prefix + "cached": usage.CachedInput,
		prefix + "write": usage.CacheWrite5m + usage.CacheWrite1h}
}

func RefreshResponse(resp codex.Response) any {
	add := cacheCosts(resp.Usage, "ka_")
	add["ka_reads"] = 1
	return responseRecord{Response: resp, Cache: struct{ Add map[string]int }{add}}
}

func (b *CacheBasis) state() cacheState {
	if b == nil {
		return cacheState{}
	}
	state := cacheNext(b.Request, b.At, b.Response)
	state.compacted = b.Compacted
	if b.RefreshRequest != nil {
		refresh := cacheNext(*b.RefreshRequest, b.RefreshAt, codex.Response{})
		refresh.target = b.RefreshTarget
		state.refresh = &refresh
	}
	return state
}

func (prev cacheState) keptTokens(req codex.Request, sent time.Time, resp codex.Response) int {
	ref := prev.refresh
	if ref == nil || resp.CacheTTL != "5m" || sent.Sub(ref.sent) < 0 || sent.Sub(ref.sent) >= cacheHitGap ||
		sent.Sub(prev.sent) < cacheHitGap || resp.Target() != ref.target ||
		req.Instructions != ref.instructions || !bytes.Equal(toolsKey(req.Tools), ref.tools) || ref.kept(req) < len(ref.items) {
		return 0
	}
	return resp.Usage.CachedInput
}
