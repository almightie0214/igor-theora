package main

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

// Execute the served functions, not a second implementation of their formatting.
// This is not a browser geometry or OS input-method check.
func runDesignJS(t *testing.T, script string) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal("design JS checks require node:", err)
	}
	cmd := exec.Command(node, "--input-type=module")
	cmd.Stdin = strings.NewReader(script)
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
}

func TestConsoleDesignMetadata(t *testing.T) {
	start := time.Date(2026, 10, 15, 10, 0, 0, 0, time.UTC)
	turn := store.DesignTurn{ID: 7, Text: "question", CreatedAt: start, AnsweredAt: start.Add(83 * time.Second), Answer: "saved answer", AnsweredModel: "claude/observed", Uncached: 1200, Cached: 300, Output: 42, ContextUsed: 1500, ContextWindow: 10000}
	row, err := designTurnRow(turn, false)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	d := mustConsoleAsset(t, "design.js")
	top := consoleTextSection(t, d, "const goalLink=", "// One console")
	runDesignJS(t, `import assert from 'node:assert/strict';
const V={icons:{panel:'panel',clip:'clip',send:'send',square:'square',zap:'zap',x:'x',down:'down'},esc:s=>String(s??''),md:s=>'<p>'+s+'</p>',stamp:s=>s};
`+top+`
const t=`+string(body)+`;
// Requested model must never replace the actual answered model.
t.model={provider:'codex',model:'requested'};
const chat={title:'metadata',uncached:4000,cached:1000,output:142};
const rendered=thread({chat,turns:[t]},'running');
for(const text of ['saved answer','소요 1분 23초','claude/observed','입력 1.5k (캐시 300) · 출력 42','1.5k / 10.0k (15%)','datetime="2026-10-15T10:01:23Z"'])assert.ok(rendered.messages.includes(text),text);
assert.ok(!rendered.messages.includes('requested'));
assert.ok(rendered.heading.includes('누적 사용량 · 입력 5.0k (캐시 1.0k) · 출력 142'));
assert.ok(thread({chat,turns:[{...t,context_window:0}]}).messages.includes('창 크기 미확인'));
assert.ok(thread({chat,turns:[{...t,answered_model:'',context_used:0,context_window:0}]}).messages.includes('측정값 없음'));
const pending={...t,answer:'',answered_model:'',uncached:0,cached:0,output:0,answered_at:'0001-01-01T00:00:00Z'};
assert.ok(!thread({chat,turns:[pending]}).messages.includes('<small>'));
const old=thread({chat,turns:[{...pending,answer:'old answer'}]}).messages;
assert.ok(!old.includes('소요 '));assert.ok(!old.includes('datetime="0001'));
assert.ok(old.includes('실제 모델 미측정'));
for(const error of ['provider failed','사용자가 생성을 정지했습니다.']) {
 const failed=thread({chat,turns:[{...t,answer:'',error}]}).messages;
 assert.ok(failed.includes(error));assert.ok(failed.includes('claude/observed'));assert.ok(failed.includes('출력 42'));
}
assert.ok(inputPanel({goal_id:'registered'}).includes('등록된 대화입니다.'));
assert.ok(!inputPanel({goal_id:'registered'}).includes('design-text'));
console.log('metadata: serialized completion, duration, actual model, tokens/cache/context, cumulative, missing, error/stop/read-only OK',process.version,process.platform,process.arch);
`)
	context := consoleTextSection(t, d, "function paintContext()", "function toggleDraft(")
	requireConsoleText(t, context, "choice!==c.context_model", "다음 요청에서 확인", "c.context_turn", "c.context_model")
}
