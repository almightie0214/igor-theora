package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

func toolSpecs(role string, acceptsChoices ...bool) []codex.ToolSpec {
	tools := []codex.ToolSpec{
		toolSchema("read_file", "Read numbered text lines; offset is one based, limit defaults to 2000 (maximum 2000). Use path or paths (1-20 files); offset and limit apply to each file. 절대 경로는 worktree 밖을 읽기 전용으로 읽되 ~/.theora/secrets/(링크 포함)는 거부한다. ~/.theora/config/ 등 나머지 밖 경로는 읽는다.", "", map[string]any{"path": field("string"), "paths": map[string]any{"type": "array", "items": field("string"), "minItems": 1, "maxItems": 20}, "offset": field("integer"), "limit": field("integer")}),
		toolSchema("read_output", "Read stored tool output by call_id, execution reference <run_id>/<engine-issued-call-id>, literal output:<escaped-ID> or owned output-file:<hash> when supplied, or gate-<run>-<n>; offset is one based, limit defaults to 2000 (maximum 2000). Long output lines are split into UTF-8 chunks.", "call_id", map[string]any{"call_id": field("string"), "offset": field("integer"), "limit": field("integer")}),
		toolSchema("list_dir", "List one directory level. 절대 경로는 worktree 밖을 읽기 전용으로 읽되 ~/.theora/secrets/(링크 포함)는 거부한다. ~/.theora/config/ 등 나머지 밖 경로는 읽으며 이름을 거르지 않는다.", "path", map[string]any{"path": field("string")}),
		toolSchema("search", "Search Go regexp in files, respecting .gitignore; max defaults to 200. 절대 경로는 worktree 밖의 Git checkout을 읽기 전용으로 검색한다. ~/.theora/secrets/(링크 포함)는 Git 실행 전 검색 루트를 거부하고 후보에서도 제외하며 제외 개수를 표시한다. ~/.theora/config/ 등 나머지 밖 경로는 읽는다.", "pattern", map[string]any{"pattern": field("string"), "path": field("string"), "glob": field("string"), "max": field("integer")}),
	}
	if role == "advisor" {
		return append(tools, adviceSchema())
	}
	if role == "retro" {
		return append([]codex.ToolSpec{tools[0], tools[2], tools[3]}, retroSchema())
	}
	if role == "designer" {
		return append(pcSchemas(), designerSchemas(acceptsChoices...)...)
	}
	if role == "reviewer" || role == "cause" {
		end := reviewSchema()
		if role == "cause" {
			end = toolSchema("submit_cause", "Judge exactly the checked fixed finding numbers once. Unresolved reasons start with 증상만 막음. No verdict or new findings.", "prior", map[string]any{"prior": array(priorSchema())})
		}
		return append(tools, toolSchema("diff", "Read from..to diff, optionally one path (512 KiB cap). Without to, compare to candidate; from defaults to base. Explicit from/to must be an authorized packet pair.", "", map[string]any{"from": field("string"), "to": field("string"), "path": field("string")}), end)
	}
	switch role {
	case "implementer", "checker", "librarian":
	default:
		return nil
	}
	tools = append(tools,
		toolSchema("write_file", "Create or overwrite a text file.", "path content", map[string]any{"path": field("string"), "content": field("string")}),
		toolSchema("edit_file", "Replace old text only when it occurs exactly once; return the changed lines with five lines of context on each side. Use path/old/new or edits (1-20 items of old/new with an optional path, applied in order, stops at the first failure). path may be given once at the top level for all items.", "", map[string]any{"path": field("string"), "old": field("string"), "new": field("string"), "edits": map[string]any{"type": "array", "minItems": 1, "maxItems": 20, "items": object("old new", map[string]any{"path": field("string"), "old": field("string"), "new": field("string")})}}),
		toolSchema("delete_file", "Delete a file, never a directory.", "path", map[string]any{"path": field("string")}),
		toolSchema("run", "Execute argv in the worktree with a 64 KiB output cap; direct risky Git, gh and theora commands are rejected.", "argv", map[string]any{"argv": array(field("string"))}),
	)
	if role == "librarian" {
		return append([]codex.ToolSpec{tools[0], tools[2], tools[3], tools[4], tools[5], tools[6]}, toolSchema("submit_wiki", "Submit the wiki changes for validation; correct rejections and submit again.", "summary", map[string]any{"summary": field("string")}))
	}
	if role == "checker" {
		tools = append([]codex.ToolSpec{tools[0], tools[2], tools[3]}, tools[4:]...)
		tools = append(tools, checkSchema())
	} else {
		tools = append(tools, submitSchema())
	}
	if role == "implementer" {
		tools = append(tools, assetSchemas()...)
		tools = append(tools, toolSchema("ask_reviewer", "검토자에게 비동기 질문을 보내고 요청 ID를 즉시 받는다. allowed 밖 경로 승인 요청은 paths에 저장소 상대 경로를 적는다(각 200바이트 이하, {tmp} 불가). 점유 충돌이면 요청을 만들지 않고 엔진이 attempt를 끝낸다. 그 밖에는 다른 작업을 계속하며 답은 Task 입력으로 받는다.", "question", map[string]any{"question": field("string"), "context": field("string"), "source_decision": decisionReferenceSchema(), "paths": map[string]any{"type": "array", "maxItems": 16, "items": map[string]any{"type": "string", "minLength": 1, "maxLength": 200}}}), decisionSchema(), toolSchema("wait_answer", "대기 중인 답을 기다린다. 입력이 도착하면 다음 요청에서 읽고, 사람 답 기한이 지나면 자리를 내준다.", "", map[string]any{}))
		lanes := array(object("paths brief", map[string]any{"paths": array(field("string")), "brief": field("string")}))
		lanes["minItems"], lanes["maxItems"] = 1, 4
		tools = append(tools, toolSchema("delegate", "Start independent lanes and continue working outside their paths. Results arrive at submit before termination.", "lanes", map[string]any{"lanes": lanes}))
	}
	for i := range tools {
		switch tools[i].Name {
		case "read_file", "list_dir", "write_file", "edit_file", "delete_file":
			tools[i].Description += " Paths {tmp} and {tmp}/... use this run's temp directory."
		case "run":
			tools[i].Description = runDescription(role)
		}
	}
	return tools
}

func digestSchema() codex.ToolSpec {
	return toolSchema("submit_digest", "Return the complete new digest, with the input's last log line as through.", "content", map[string]any{"content": field("string")})
}

func runDescription(role string) string {
	if role == "checker" {
		return "Execute an allowed argv prefix with the run timeout and 64 KiB output cap. After prefix checking, argv {tmp} and {tmp}/... expand to this run's temp directory."
	}
	return "이 호스트의 run PATH에는 grep·ls·cat·sed·bash 같은 POSIX 도구가 없다(rg는 있다). 파일 찾기·읽기·목록은 search·read_file·list_dir를 쓴다. run은 빌드·테스트·프로젝트 도구와 스크립트용이다. Execute argv in the worktree with a 64 KiB output cap; direct risky Git, gh and theora commands are rejected. argv {tmp} and {tmp}/... expand to this run's temp directory. 구현자·lane 실행은 시작·끝 tree와 동시 쓰기 run을 기록하고 끝줄에 tests_run에 인용할 <run_id>/<call_id>를 반환한다."
}

// OmittableTools is the implementer tool domain, excluding its required finish tool.
func OmittableTools() []string {
	var names []string
	for _, tool := range append(toolSpecs("implementer"), lookSchema(), skillSchema(nil)) {
		if tool.Name != "submit" {
			names = append(names, tool.Name)
		}
	}
	return names
}

type toolArguments struct {
	Edits   []toolEdit `json:"edits"`
	Reason  string     `json:"reason"`
	From    string     `json:"from"`
	To      string     `json:"to"`
	CallID  string     `json:"call_id"`
	Path    string     `json:"path"`
	Paths   []string   `json:"paths"`
	Lanes   []Lane     `json:"lanes"`
	Offset  int        `json:"offset"`
	Limit   int        `json:"limit"`
	Pattern string     `json:"pattern"`
	Glob    string     `json:"glob"`
	Max     int        `json:"max"`
	Content string     `json:"content"`
	Old     string     `json:"old"`
	New     string     `json:"new"`
	Argv    []string   `json:"argv"`
	Cwd     string     `json:"cwd"`
	Outside bool       `json:"outside"`
}

func toolAvailable(role, name string) bool {
	switch name {
	case "read_file", "list_dir", "search":
		switch role {
		case "implementer", "reviewer", "cause", "advisor", "designer", "retro", "checker", "librarian":
			return true
		}
	case "read_output":
		return writerRole(role) || role == "reviewer" || role == "cause" || role == "advisor"
	case "write_file", "edit_file", "delete_file":
		return writerRole(role) || role == "checker" || role == "librarian"
	case "run":
		return writerRole(role) || role == "checker"
	case "diff":
		return role == "reviewer" || role == "cause"
	}
	return false
}

func submitSchema() codex.ToolSpec {
	d := object("finding action reason", map[string]any{"finding": field("integer"), "action": map[string]any{"type": "string", "enum": []string{"fixed", "rejected"}}, "reason": field("string"), "cause": field("string")})
	a := array(object("file rule reason", map[string]any{"file": field("string"), "rule": map[string]any{"type": "string", "enum": []string{"1", "2a", "2b"}}, "reason": field("string"), "check": array(field("string"))}))
	a["maxItems"] = 50
	return toolSchema("submit", "Finish implementation. Summary first line <=72 characters. In fix rounds report every numbered finding exactly once; fixed needs cause.", "summary tests_run", map[string]any{"summary": field("string"), "tests_run": array(map[string]any{"type": "string", "description": "Theora run이 발급한 실행 참조 <run_id>/<call_id>; provider ID가 아닌 엔진 실행 ID이며 같은 attempt의 기록"}), "dispositions": array(d), "notes": field("string"), "adjacent": a})
}

func reviewSchema() codex.ToolSpec {
	f := object("severity file summary reason", map[string]any{
		"severity": map[string]any{"type": "string", "enum": []string{"blocking", "minor"}},
		"file":     field("string"), "line": field("integer"), "summary": field("string"),
		"reason":  map[string]any{"type": "string", "description": "Required evidence: directly checked facts (file:line or quotes), their impact, and the violated requirement."},
		"trigger": map[string]any{"type": "string", "description": "Required for blocking, optional for minor: the allowed input or situation and the steps that expose the defect."},
		"fix":     map[string]any{"type": "string", "description": "Optional proposal: what change would close the finding. The implementer still states the cause in its own words."},
		"rule":    field("string"), "reraises": field("integer"),
	})
	p := priorSchema()
	return toolSchema("submit_review", "Finish review. Judge every prior finding exactly once; each unresolved finding must be reraised exactly once. changes_requested requires blocking findings; pass permits only minor findings; blocking needs rule and trigger. For Task and Goal reviews, findings in review scope must be blocking and file must be a repository-relative path.", "verdict findings summary prior", map[string]any{"verdict": map[string]any{"type": "string", "enum": []string{"pass", "changes_requested"}}, "findings": array(f), "summary": field("string"), "prior": array(p)})
}

func priorSchema() map[string]any {
	return object("finding resolved reason", map[string]any{"finding": field("integer"), "resolved": field("boolean"), "reason": field("string")})
}

func draftTaskSchema() map[string]any {
	return object("title spec touches", map[string]any{
		"id": field("string"), "title": field("string"), "spec": field("string"),
		"deps": array(field("string")), "touches": array(field("string")),
		"allowed": array(field("string")), "checks": array(array(field("string"))),
		"brief": object("why what how", map[string]any{"why": field("string"), "what": field("string"), "how": field("string")}),
	})
}

func splitTaskSchema() map[string]any {
	return object("title spec touches", map[string]any{
		"title": field("string"), "spec": field("string"),
		"deps": array(field("string")), "touches": array(field("string")),
		"allowed": array(field("string")), "checks": array(array(field("string"))),
		"brief": object("why what how", map[string]any{"why": field("string"), "what": field("string"), "how": field("string")}),
	})
}

func field(kind string) map[string]any         { return map[string]any{"type": kind} }
func array(item map[string]any) map[string]any { return map[string]any{"type": "array", "items": item} }
func object(required string, properties map[string]any) map[string]any {
	return map[string]any{"type": "object", "properties": properties, "required": strings.Fields(required), "additionalProperties": false}
}
func toolSchema(name, description, required string, properties map[string]any) codex.ToolSpec {
	data, err := json.Marshal(object(required, properties))
	if err != nil {
		panic(err)
	} // Schemas are static JSON values; an encoding error is a programming error.
	return codex.ToolSpec{Name: name, Description: description, Parameters: data}
}

func editFileArguments(values map[string]json.RawMessage) error {
	_, batch := values["edits"]
	for _, key := range []string{"old", "new"} {
		if _, present := values[key]; present == batch {
			return fmt.Errorf("edit_file takes old and new inside edits, or path/old/new without edits")
		}
	}
	top, hasPath := editText(values["path"])
	if !batch && !hasPath {
		return fmt.Errorf("edit_file requires path/old/new or edits")
	}
	if !batch {
		return nil
	}
	var entries []map[string]json.RawMessage
	if err := json.Unmarshal(values["edits"], &entries); err != nil {
		return err
	}
	if len(entries) < 1 || len(entries) > 20 {
		return fmt.Errorf("edits requires 1 through 20 items")
	}
	for _, entry := range entries {
		if err := editEntryArguments(entry, top, hasPath); err != nil {
			return err
		}
	}
	return nil
}

func editEntryArguments(entry map[string]json.RawMessage, top string, topPath bool) error {
	for key := range entry {
		if key != "path" && key != "old" && key != "new" {
			return fmt.Errorf("each edit takes only path, old, new")
		}
	}
	raw, here := entry["path"]
	path, own := editText(raw)
	_, old := editText(entry["old"])
	_, next := editText(entry["new"])
	switch {
	case !old || !next || here && !own:
		return fmt.Errorf("each edit requires old and new strings, and a path string when given")
	case !here && !topPath:
		return fmt.Errorf("each edit requires a path, here or once at the top level")
	case here && topPath && path != top:
		return fmt.Errorf("edit path %q must equal the top-level path %q", path, top)
	}
	return nil
}

func editText(raw json.RawMessage) (string, bool) {
	var value *string
	if json.Unmarshal(raw, &value) != nil || value == nil {
		return "", false
	}
	return *value, true
}

func readFileArguments(values map[string]json.RawMessage, files []string) error {
	_, path := values["path"]
	_, paths := values["paths"]
	if path == paths {
		return fmt.Errorf("read_file requires exactly one of path or paths")
	}
	if !paths {
		return nil
	}
	if len(files) < 1 || len(files) > 20 {
		return fmt.Errorf("paths requires 1 through 20 files")
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(values["paths"], &entries); err != nil {
		return err
	}
	for _, entry := range entries {
		if string(entry) == "null" {
			return fmt.Errorf("paths entries must be strings")
		}
	}
	return nil
}

func parseToolArguments(role string, call codex.Item) (toolArguments, error) {
	var args toolArguments
	var values map[string]json.RawMessage
	if err := decodeArguments(call.Arguments, &values); err != nil {
		return args, err
	}
	var schema struct {
		Properties map[string]json.RawMessage
		Required   []string
	}
	for _, tool := range toolSpecs(role) {
		if tool.Name == call.Name {
			if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
				return args, err
			}
			break
		}
	}
	for name, raw := range values {
		if _, ok := schema.Properties[name]; !ok {
			return args, fmt.Errorf("unknown argument %q", name)
		}
		if string(raw) == "null" {
			return args, fmt.Errorf("argument %q must not be null", name)
		}
	}
	for _, name := range schema.Required {
		if _, ok := values[name]; !ok {
			return args, fmt.Errorf("missing argument %q", name)
		}
	}
	if err := decodeArguments(call.Arguments, &args); err != nil {
		return args, err
	}
	if call.Name == "read_file" && role != "designer" {
		return args, readFileArguments(values, args.Paths)
	}
	if call.Name == "edit_file" && role != "designer" {
		return args, editFileArguments(values)
	}
	return args, nil
}
