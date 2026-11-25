package agent

import (
	"context"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

type requestContract struct {
	instructions string
	tools        []codex.ToolSpec
}

// RequestFrame fixes the contract snapshot consumed by the loop and later checks.
func RequestFrame(spec *Spec) (codex.Request, error) {
	prepared, req, err := requestFrame(*spec)
	if err == nil {
		*spec = prepared
	}
	return req, err
}

func requestFrame(spec Spec) (Spec, codex.Request, error) {
	if spec.contract == nil {
		var err error
		spec, err = prepareSpec(spec)
		if err != nil {
			return spec, codex.Request{}, err
		}
		spec.contract = &requestContract{instructions: spec.Instructions, tools: specTools(spec)}
	}
	req := codex.Request{Provider: spec.ProviderName, Model: spec.Model, Effort: spec.Effort,
		ServiceTier: spec.ServiceTier, Fallback: spec.Fallback, Instructions: spec.contract.instructions,
		RunID: spec.RunID, CacheKey: spec.CacheKey, Tools: spec.contract.tools, ContextTokens: spec.ContextTokens}
	req.Items = []codex.Item{{Kind: "message", Role: "user", Text: spec.Packet, Images: spec.Images}}
	if spec.Prior != nil {
		req.Items = lookConversation(spec.Prior.Items)
	}
	if spec.RoundMessage != "" && !(spec.Prior != nil && spec.RoundInPrior) {
		req.Items = append(req.Items, codex.Item{Kind: "message", Role: "user", Text: spec.RoundMessage, Images: spec.RoundImages})
	}
	if spec.ResumeNote != "" {
		req.Items = append(req.Items, codex.Item{Kind: "message", Role: "user", Text: spec.ResumeNote})
	}
	return spec, req, nil
}

// ContinuationFits uses the loop's measured window requirement, including the new tail.
func ContinuationFits(spec Spec) bool {
	spec, req, err := requestFrame(spec)
	if err != nil || spec.Prior == nil {
		return false
	}
	count, size := 0, 0
	for _, item := range req.Items {
		for _, image := range item.Images {
			count++
			size += len(image.Data)
		}
	}
	if count > 20 || size > 15<<20 {
		return false
	}
	l := loop{spec: spec, result: Result{Conversation: *spec.Prior}}
	return spec.ContextTokens <= 0 || l.requestWindow(req) <= spec.ContextTokens
}

// ChangedReads probes only results still present in the inherited conversation.
// Its private loop deliberately has no sink, so probes never become run events.
func ChangedReads(ctx context.Context, spec Spec, items []codex.Item) []string {
	spec.Sink = nil
	l := loop{spec: spec}
	calls := make(map[string]codex.Item)
	seen := make(map[string]bool)
	var changed []string
	for _, item := range items {
		if item.Kind == "function_call" && (item.Name == "read_file" || item.Name == "list_dir") {
			calls[item.CallID] = item
		}
		if item.Kind != "function_call_output" {
			continue
		}
		call, ok := calls[item.CallID]
		if !ok || item.Output == unknownTool(call.Name) {
			continue
		}
		args, err := parseToolArguments(spec.Role, call)
		if err != nil {
			continue
		}
		out, failed := l.readAgain(ctx, call, args)
		if !failed && out == item.Output {
			continue
		}
		paths := args.Paths
		if paths == nil {
			paths = []string{args.Path}
		}
		for _, path := range paths {
			if !seen[path] {
				seen[path] = true
				changed = append(changed, path)
			}
		}
	}
	return changed
}

func (l *loop) readAgain(ctx context.Context, call codex.Item, args toolArguments) (string, bool) {
	if ctx.Err() != nil {
		return "", true
	}
	if l.spec.Assistant != nil {
		a := *l.spec.Assistant
		if err := prepareAssistant(&a); err != nil {
			return "", true
		}
		l.spec.Assistant = &a
	}
	if l.spec.Role != "designer" {
		out, denied, stats := executeTextTool(ctx, l.spec, call, nil)
		return clipOutput(strings.ToValidUTF8(out, "\uFFFD"), toolOutputLimit), denied || stats.failed > 0
	}
	l.trustedRead = false
	out, err := l.assistantFileTool(ctx, args, call)
	if err == nil {
		out, err = l.assistantOutput(ctx, call, out)
	}
	return clipOutput(strings.ToValidUTF8(out, "\uFFFD"), toolOutputLimit), err != nil
}
