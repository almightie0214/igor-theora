package agent

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
)

type CheckItem struct {
	Item     string   `json:"item"`
	Result   string   `json:"result"`
	Reason   string   `json:"reason"`
	Evidence []string `json:"evidence"`
}

type Check struct {
	Items []CheckItem `json:"items"`
}

const checkerToolInstructions = "read_file·list_dir·search의 상대 경로는 worktree 기준이며 부모 탐색·.git·.theora 조각과 밖 링크는 거부한다. 절대 경로는 링크를 푼 실제 경로의 밖 자료를 읽되 ~/.theora/secrets/(링크 포함)는 거부한다. ~/.theora/config/ 등 나머지 밖 경로는 읽는다. 절대 목록은 이름을 거르지 않고 절대 검색은 Git checkout의 목록을 쓴다. 비밀 디렉터리 검색 루트는 Git 실행 전에 거부하고 비밀 대상을 가리키는 후보는 제외하여 개수를 표시한다. Task에 필요한 밖 자료만 읽는다. 허용된 자격 파일을 포함해 읽은 내용은 가림 없이 모델 대화·이벤트와 그 결과를 담은 요청 기록에 남는다. read_file·list_dir는 이 run의 임시 디렉터리 {tmp}·{tmp}/...도 읽는다. search는 {tmp}를 펼치지 않는다. Use write_file, edit_file and delete_file only under {tmp}; worktree writes are tool_denied. Use run with argv matching the packet's run_allow prefixes; cwd is the worktree and {tmp} arguments expand only after prefix validation. Commands use the run timeout and a 64 KiB output cap. Use look when provided to inspect images, and retain evidence names supplied by look or MCP screenshots. End with submit_check({items:[{item,result,reason,evidence:[...]}]}); 0 to 20 items, item 1–200 characters, result pass|fail|manual, reason 1–600 characters, evidence an array of names provided by look or MCP screenshots in this run. tool_error means correct the submission and try again. No submit, ask_user, registration or approval tools are available."

func checkSchema() codex.ToolSpec {
	item := field("string")
	item["minLength"], item["maxLength"] = 1, 200
	reason := field("string")
	reason["minLength"], reason["maxLength"] = 1, 600
	items := array(object("item result reason evidence", map[string]any{
		"item": item, "result": map[string]any{"type": "string", "enum": []string{"pass", "fail", "manual"}},
		"reason": reason, "evidence": array(field("string")),
	}))
	items["maxItems"] = 20
	return toolSchema("submit_check", "Submit 0–20 landing-check results with observed evidence.", "items", map[string]any{"items": items})
}

func validateCheckItems(items []CheckItem) error {
	if items == nil || len(items) > 20 {
		return fmt.Errorf("items must be an array of 0–20 entries")
	}
	for i, item := range items {
		for _, f := range []struct {
			name, text string
			max        int
		}{{"item", item.Item, 200}, {"reason", item.Reason, 600}} {
			if strings.TrimSpace(f.text) == "" || utf8.RuneCountInString(f.text) > f.max {
				return fmt.Errorf("item %d %s requires 1–%d characters", i+1, f.name, f.max)
			}
		}
		if item.Result != "pass" && item.Result != "fail" && item.Result != "manual" {
			return fmt.Errorf("item %d result must be pass, fail or manual", i+1)
		}
		if item.Evidence == nil {
			return fmt.Errorf("item %d evidence must be an array", i+1)
		}
	}
	return nil
}

func (l *loop) checkCall(call codex.Item) (bool, string, error) {
	if call.Name != "submit_check" {
		return false, "", nil
	}
	var value Check
	if err := decodeArguments(call.Arguments, &value); err != nil {
		return false, "tool_error: " + err.Error(), nil
	}
	if err := validateCheckItems(value.Items); err != nil {
		return false, "tool_error: " + err.Error(), nil
	}
	if l.spec.CheckItems == nil {
		return false, "tool_error: run evidence validator is required", nil
	}
	if err := l.spec.CheckItems(value.Items); err != nil {
		return false, "tool_error: " + err.Error(), nil
	}
	l.result.Kind, l.result.Check = "submit_check", &value
	return true, "check submitted", nil
}
