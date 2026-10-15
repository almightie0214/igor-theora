package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

// chatBoundary ends only the current run. The accepted input belongs to a new
// engine run, not to this role's instructions or compaction delta.
func (l *loop) chatBoundary(ctx context.Context) (bool, error) {
	if l.spec.ChatBoundary == nil {
		return false, nil
	}
	steer, err := l.spec.ChatBoundary(ctx)
	if err != nil {
		return false, &RunError{Failure: "internal_error", Cause: fmt.Errorf("check chat boundary: %w", err)}
	}
	if steer {
		l.result.Kind = "steered"
		l.result.Maestro, l.result.Review = nil, nil
	}
	return steer, nil
}

func (l *loop) executeChatCall(ctx, parent context.Context, call codex.Item) (bool, error) {
	done, err := l.executeCall(ctx, parent, call)
	if err != nil {
		return done, err
	}
	steered, err := l.chatBoundary(ctx)
	return done || steered, err
}

// DraftAction requests registration review or proposes deletion for user confirmation.
type DraftAction struct {
	Action   string `json:"action"`
	Revision int64  `json:"revision"`
	Goal     string `json:"goal"`
}

// DesignActions saves a draft through the engine's Goal validation path.
type DesignActions interface {
	SaveDraft(design string, goal json.RawMessage) (string, error)
	UpdateCard(id, status, reason string, body *string) (string, error)
}

const designerToolInstructions = "Use the provided JSON tools. Paths are relative to your worktree; never access .git or .theora. Only read_file, list_dir and search read files; there are no writing, run or read_output tools. Save changed drafts with save_draft(design, goal) before reply(text, draft_action?). draft_action register requests an independent review of the current draft; after PASS the engine registers that revision without a registration confirmation phrase. Only draft_action delete requires the user to type the exact confirmation `초안삭제 r<n>`; neither proposal is execution, so never claim execution before a successful result. goal must be an object without a design key. save_draft continues the run on success or tool error. Use update_card(id, status?, reason?, body?) for retro card edits; status can only be dropped and requires the user's decision and a reason. Adoption is Goal registration, never an update_card status. End with exactly one reply."

func designerSchemas(acceptsChoices ...bool) []codex.ToolSpec {
	properties := map[string]any{"text": field("string"), "draft_action": object("action revision goal", map[string]any{"action": map[string]any{"type": "string", "enum": []string{"register", "delete"}}, "revision": map[string]any{"type": "integer", "minimum": 1}, "goal": field("string")})}
	description := "Reply and end the run. An optional draft_action proposes an operation, not execution or user confirmation."
	if len(acceptsChoices) > 0 && acceptsChoices[0] {
		properties["decision"] = designerChoiceSchema()
		description += " decision asks a blocking question and must not accompany draft_action. Recommendation is not a user choice."
	}
	return []codex.ToolSpec{
		toolSchema("save_draft", "Save a design and Goal object as a validated draft, not a registered Goal; continue the run on success or error. The Goal object must not contain design.", "design goal", map[string]any{"design": field("string"), "goal": field("object")}),
		toolSchema("update_card", "Update an existing retro card body or record the user's drop decision with a reason. Adoption happens only through Goal registration.", "id", map[string]any{"id": field("string"), "status": map[string]any{"type": "string", "enum": []string{"dropped"}}, "reason": field("string"), "body": field("string")}),
		toolSchema("reply", description, "text", properties),
	}
}

func (l *loop) designerCall(call codex.Item) (bool, string, error) {
	switch call.Name {
	case "update_card":
		var args struct {
			ID     string  `json:"id"`
			Status string  `json:"status"`
			Reason string  `json:"reason"`
			Body   *string `json:"body"`
		}
		if err := decodeArguments(call.Arguments, &args); err != nil {
			return false, "tool_error: " + err.Error(), nil
		}
		if l.spec.Design == nil {
			return false, "tool_error: design actions unavailable", nil
		}
		out, err := l.spec.Design.UpdateCard(args.ID, args.Status, args.Reason, args.Body)
		if err != nil {
			out = "tool_error: " + err.Error()
		}
		return false, out, nil
	case "reply":
		reply, err := parseDesignReply(call.Arguments, l.spec.AcceptsChoices)
		if err != nil {
			return false, "tool_error: " + err.Error(), l.stream.close()
		}
		l.result.Kind = "reply"
		l.result.Maestro = reply
		return true, "ok", nil
	case "save_draft":
		design, goal, err := parseDraftArguments(call.Arguments)
		if err != nil {
			return false, "tool_error: " + err.Error(), nil
		}
		if l.spec.Design == nil {
			return false, "tool_error: design actions unavailable", nil
		}
		out, err := l.spec.Design.SaveDraft(design, goal)
		if err != nil {
			out = "tool_error: " + err.Error()
		}
		return false, out, nil
	default:
		return false, "", nil
	}
}

func parseDesignReply(raw string, acceptsChoices ...bool) (*MaestroResult, error) {
	var args struct {
		Text        *string         `json:"text"`
		DraftAction json.RawMessage `json:"draft_action"`
		Decision    json.RawMessage `json:"decision"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if args.Text == nil || strings.TrimSpace(*args.Text) == "" {
		return nil, errors.New("text must be a nonempty string")
	}
	r := &MaestroResult{Action: "reply", Text: *args.Text}
	if args.Decision != nil {
		if len(acceptsChoices) == 0 || !acceptsChoices[0] || args.DraftAction != nil {
			return nil, errors.New("decision requires client capability and no draft_action")
		}
		var err error
		r.Decision, err = ParseDesignChoice(args.Decision)
		return r, err
	}
	if args.DraftAction == nil {
		return r, nil
	}
	var a DraftAction
	if err := decodeArguments(string(args.DraftAction), &a); err != nil {
		return nil, fmt.Errorf("draft_action: %w", err)
	}
	if a.Action != "register" && a.Action != "delete" {
		return nil, errors.New("draft_action.action must be register or delete")
	}
	if a.Revision <= 0 {
		return nil, errors.New("draft_action.revision must be a positive integer")
	}
	valid := regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`).MatchString(a.Goal)
	if !valid {
		return nil, errors.New("draft_action.goal must be a Goal id")
	}
	r.DraftAction = &a
	return r, nil
}

func designerChoiceSchema() map[string]any {
	text := func(low, high int) map[string]any {
		return map[string]any{"type": "string", "minLength": low, "maxLength": high}
	}
	id := text(1, 40)
	id["pattern"] = `^[A-Za-z0-9_-]{1,40}$`
	options := array(object("id label", map[string]any{"id": id, "label": text(1, 120), "description": text(0, 400)}))
	options["minItems"], options["maxItems"] = 2, 5
	return object("title options recommended", map[string]any{"title": text(1, 160), "description": text(0, 400), "options": options, "recommended": id})
}

func parseDraftArguments(raw string) (string, json.RawMessage, error) {
	var args struct {
		Design *string         `json:"design"`
		Goal   json.RawMessage `json:"goal"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return "", nil, err
	}
	if args.Design == nil {
		return "", nil, errors.New("design must be a string")
	}
	var goal map[string]json.RawMessage
	if err := json.Unmarshal(args.Goal, &goal); err != nil {
		return "", nil, fmt.Errorf("goal must be a JSON object: %w", err)
	}
	if goal == nil {
		return "", nil, errors.New("goal must be a JSON object")
	}
	return *args.Design, args.Goal, nil
}
