package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Accepted input belongs to a new engine run, not this role's instructions or compaction delta.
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
		l.result.Reply, l.result.Review = nil, nil
	}
	return steer, nil
}

func (l *loop) executeChatCall(ctx, parent context.Context, call codex.Item) (bool, error) {
	if call.Name != "reply" {
		if err := l.stream.close(false); err != nil {
			return false, err
		}
	}
	done, err := l.executeCall(ctx, parent, call)
	if err != nil {
		return done, err
	}
	steered, err := l.chatBoundary(ctx)
	return done || steered, err
}

type DraftAction struct {
	Action   string `json:"action"`
	Revision int64  `json:"revision"`
	Draft    string `json:"draft"`
}

type DraftArguments struct {
	ID     string
	Design *string
	Edits  []DraftEdit
	Goal   json.RawMessage
}

type DraftEdit struct {
	Old string
	New string
}

type DesignActions interface {
	NewChat(text string, attachments []string, tainted bool) (string, error)
	ForwardChat(project, text string) (string, error)
	SaveDraft(args DraftArguments) (string, error)
	UpdateCard(id, status, reason string, body *string) (string, error)
}

func designerSchemas(acceptsChoices ...bool) []codex.ToolSpec {
	properties := map[string]any{"text": field("string"), "draft_action": object("action revision draft", map[string]any{"action": map[string]any{"type": "string", "enum": []string{"review", "register"}}, "revision": map[string]any{"type": "integer", "minimum": 1}, "draft": field("string")})}
	description := "Reply and end the run. An optional draft_action proposes an operation, not execution or user confirmation."
	if len(acceptsChoices) > 0 && acceptsChoices[0] {
		properties["decision"] = designerChoiceSchema()
		description += " decision asks one to four blocking questions; put every independent decision in one card. It must not accompany draft_action. Recommendation is not a user choice."
	}
	if len(acceptsChoices) > 1 && acceptsChoices[1] {
		properties["task_answers"] = taskAnswersSchema()
		description += " task_answers accepts confirmed Task answers when this reply ends the conversation without decision or draft_action."
	}
	return []codex.ToolSpec{
		toolSchema("save_draft", "Save a validated draft, not a registered Goal; continue on success or error. Omit id with complete design and goal to create a new draft D-<k>. Supply id (D-<k>) to update an existing draft; omitted design or goal reuses that saved draft. Use edits for changed design text, applied in order with each old matching exactly once; design and edits cannot coexist. goal is a complete object without design. null is invalid.", "", map[string]any{"id": field("string"), "design": field("string"), "edits": map[string]any{"type": "array", "minItems": 1, "items": object("old new", map[string]any{"old": map[string]any{"type": "string", "minLength": 1}, "new": field("string")})}, "goal": designerGoalSchema()}),
		toolSchema("update_card", "Update an existing retro card body or record the user's drop decision with a reason. Adoption happens only through Goal registration.", "id", map[string]any{"id": field("string"), "status": map[string]any{"type": "string", "enum": []string{"dropped"}}, "reason": field("string"), "body": field("string")}),
		toolSchema("new_chat", "Open one chat in this project only when the user chooses new-chat or requests a new chat. text must cover only that topic and stand alone; attachments names select files from this chat. No approval or action review. Continue here after linking to the returned chat id.", "text", map[string]any{"text": field("string"), "attachments": array(field("string"))}),
		toolSchema("forward_chat", "Open a chat in another running registered project only at the user's request. project is its name from theora project list; text must stand alone for the recipient. On success, link to the returned chat id using that project name.", "project text", map[string]any{"project": field("string"), "text": field("string"), "reason": field("string")}),
		toolSchema("reply", description, "text", properties),
	}
}

func designerGoalSchema() map[string]any {
	return object("title spec", map[string]any{
		"id": field("string"), "title": field("string"), "spec": field("string"),
		"summary": field("string"), "defect_of": field("string"),
		"related_goals": array(field("string")), "tasks": array(draftTaskSchema()),
	})
}

func (l *loop) designerCall(ctx context.Context, call codex.Item) (bool, string, error) {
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
		if l.responseCalls > 0 {
			return false, "tool_error: reply는 다른 호출과 한 응답에 보낼 수 없다. 호출 결과를 읽고 reply만 보낸다", l.stream.close(true)
		}
		reply, err := parseDesignReply(call.Arguments, l.spec.AcceptsChoices, l.spec.CheckTaskAnswers != nil)
		if err == nil && len(reply.TaskAnswers) > 0 {
			err = l.spec.CheckTaskAnswers(ctx, reply.TaskAnswers)
			if ctx.Err() != nil {
				return false, "", ctx.Err()
			}
		}
		if err != nil {
			return false, "tool_error: " + err.Error(), l.stream.close(true)
		}
		l.result.Kind = "reply"
		l.result.Reply = reply
		return true, "ok", nil
	case "save_draft":
		args, err := parseDraftArguments(call.Arguments)
		if err != nil {
			return false, "tool_error: " + err.Error(), nil
		}
		if l.spec.Design == nil {
			return false, "tool_error: design actions unavailable", nil
		}
		out, err := l.spec.Design.SaveDraft(args)
		if err != nil {
			out = "tool_error: " + err.Error()
		}
		return false, out, nil
	default:
		return false, "", nil
	}
}

func (l *loop) newChat(call codex.Item) (string, error) {
	var args struct {
		Text        string          `json:"text"`
		Attachments json.RawMessage `json:"attachments"`
	}
	failure := "tool_error: " + lang.Text(lang.Current(), "대화를 열지 못했습니다")
	if err := decodeArguments(call.Arguments, &args); err != nil || strings.TrimSpace(args.Text) == "" || l.spec.Design == nil {
		return failure, nil
	}
	var attachments []string
	if len(args.Attachments) > 0 {
		var names []*string
		if err := json.Unmarshal(args.Attachments, &names); err != nil || names == nil {
			return failure, nil
		}
		for _, name := range names {
			if name == nil {
				return failure, nil
			}
			attachments = append(attachments, *name)
		}
	}
	return l.spec.Design.NewChat(args.Text, attachments, l.assistantTainted())
}

func (l *loop) forwardChat(ctx context.Context, call codex.Item) (string, error) {
	var args struct {
		Project string `json:"project"`
		Text    string `json:"text"`
		Reason  string `json:"reason"`
	}
	if err := decodeArguments(call.Arguments, &args); err != nil || strings.TrimSpace(args.Project) == "" || strings.TrimSpace(args.Text) == "" || l.spec.Design == nil || l.spec.Assistant == nil {
		return "tool_error: " + lang.Text(lang.Current(), "대화를 열지 못했습니다"), nil
	}
	input, err := json.Marshal(map[string]string{"project": args.Project, "text": assistantPrefix(args.Text, 2000)})
	if err != nil {
		return "", err
	}
	action := AssistantAction{Kind: "send", Tool: "forward_chat"}
	ask := AssistantAsk{Kind: "send", Tool: "forward_chat", Input: string(input), Reason: args.Reason}
	if err := l.assistantPermit(ctx, action, ask); err != nil {
		return "", err
	}
	return l.spec.Design.ForwardChat(args.Project, args.Text)
}

func parseDesignReply(raw string, acceptsChoices ...bool) (*ReplyResult, error) {
	var args struct {
		Text        *string         `json:"text"`
		DraftAction json.RawMessage `json:"draft_action"`
		Decision    json.RawMessage `json:"decision"`
		TaskAnswers json.RawMessage `json:"task_answers"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if args.Text == nil || strings.TrimSpace(*args.Text) == "" {
		return nil, errors.New("text must be a nonempty string")
	}
	r := &ReplyResult{Action: "reply", Text: *args.Text}
	if args.TaskAnswers != nil {
		var err error
		r.TaskAnswers, err = parseTaskAnswers(args.TaskAnswers, len(acceptsChoices) > 1 && acceptsChoices[1], utf8.ValidString(raw), args.Decision != nil || args.DraftAction != nil)
		if err != nil {
			return nil, err
		}
	}
	if args.Decision != nil {
		if len(acceptsChoices) == 0 || !acceptsChoices[0] || args.DraftAction != nil {
			return nil, errors.New("decision requires client capability and no draft_action")
		}
		var err error
		r.Decision, err = parseDesignerChoice(args.Decision)
		return r, err
	}
	if args.DraftAction == nil {
		return r, nil
	}
	var err error
	r.DraftAction, err = parseDesignDraftAction(args.DraftAction)
	return r, err
}

func validDraftID(id string) bool {
	if !strings.HasPrefix(id, "D-") || len(id) < 3 || id[2] == '0' {
		return false
	}
	for i := 2; i < len(id); i++ {
		if id[i] < '0' || id[i] > '9' {
			return false
		}
	}
	n, err := strconv.ParseInt(id[2:], 10, 64)
	return err == nil && n > 0
}

func parseDesignDraftAction(raw json.RawMessage) (*DraftAction, error) {
	var a DraftAction
	if err := decodeArguments(string(raw), &a); err != nil {
		return nil, fmt.Errorf("draft_action: %w", err)
	}
	if a.Action != "review" && a.Action != "register" {
		return nil, errors.New("draft_action.action must be review or register")
	}
	if a.Revision <= 0 {
		return nil, errors.New("draft_action.revision must be a positive integer")
	}
	if !validDraftID(a.Draft) {
		return nil, errors.New("draft_action.draft must be a draft id (D-<n>)")
	}
	return &a, nil
}

func designerChoiceSchema() map[string]any {
	text := func(low, high int) map[string]any {
		return map[string]any{"type": "string", "minLength": low, "maxLength": high}
	}
	id := text(1, 40)
	id["pattern"] = `^[A-Za-z0-9_-]{1,40}$`
	options := array(object("id label", map[string]any{"id": id, "label": text(1, 120), "description": text(0, 400)}))
	options["minItems"], options["maxItems"] = 2, 5
	questions := array(object("title options recommended", map[string]any{"title": text(1, 160), "description": text(0, 400), "options": options, "recommended": id}))
	questions["minItems"], questions["maxItems"] = 1, 4
	return object("questions", map[string]any{
		"kind":      map[string]any{"type": "string", "enum": []string{"draft", "revise"}, "description": "Optional draft creation or revision consent card: exactly one question with go and later options. register cards are engine-only."},
		"questions": questions,
	})
}

func parseDraftArguments(raw string) (DraftArguments, error) {
	var fields struct {
		ID     json.RawMessage `json:"id"`
		Design json.RawMessage `json:"design"`
		Edits  json.RawMessage `json:"edits"`
		Goal   json.RawMessage `json:"goal"`
	}
	var args DraftArguments
	if err := decodeArguments(raw, &fields); err != nil {
		return args, err
	}
	for key, value := range map[string]json.RawMessage{"id": fields.ID, "design": fields.Design, "edits": fields.Edits, "goal": fields.Goal} {
		if strings.TrimSpace(string(value)) == "null" {
			return args, fmt.Errorf("%s must not be null", key)
		}
	}
	if fields.ID != nil {
		id, ok := editText(fields.ID)
		if !ok || !validDraftID(id) {
			return args, errors.New("id must be a draft id (D-<n>)")
		}
		args.ID = id
	}
	if fields.Design != nil {
		design, ok := editText(fields.Design)
		if !ok {
			return args, errors.New("design must be a string")
		}
		args.Design = &design
	}
	if fields.Edits != nil {
		if fields.Design != nil {
			return args, errors.New("design and edits cannot be supplied together")
		}
		var err error
		args.Edits, err = parseDraftEdits(fields.Edits)
		if err != nil {
			return args, err
		}
	}
	return draftGoalArguments(args, fields.Goal)
}

func draftGoalArguments(args DraftArguments, raw json.RawMessage) (DraftArguments, error) {
	if raw != nil {
		var goal map[string]json.RawMessage
		if err := json.Unmarshal(raw, &goal); err != nil || goal == nil {
			return args, errors.New("goal must be a JSON object")
		}
		args.Goal = raw
	}
	if args.ID == "" && (args.Design == nil || args.Goal == nil) {
		return args, errors.New("id is required unless both design and goal are supplied for a new draft")
	}
	return args, nil
}

func parseDraftEdits(raw json.RawMessage) ([]DraftEdit, error) {
	var entries []struct {
		Old *string `json:"old"`
		New *string `json:"new"`
	}
	if err := decodeArguments(string(raw), &entries); err != nil {
		return nil, fmt.Errorf("edits: %w", err)
	}
	if len(entries) == 0 {
		return nil, errors.New("edits must contain at least one object")
	}
	edits := make([]DraftEdit, 0, len(entries))
	for i, entry := range entries {
		if entry.Old == nil || entry.New == nil || *entry.Old == "" {
			return nil, fmt.Errorf("edits[%d] requires a nonempty old string and a new string (new may be empty)", i+1)
		}
		edits = append(edits, DraftEdit{Old: *entry.Old, New: *entry.New})
	}
	return edits, nil
}
