package main

import (
	"strings"
	"testing"
)

// Exercise the served inbox renderer; until-button checks inspect markup.
func TestConsoleInboxLabels(t *testing.T) {
	js := mustConsoleAsset(t, "console.js")
	runDesignJS(t, `import assert from 'node:assert/strict';
 `+consoleTextSection(t, js, "const inboxTitle=", "function quotas(")+`
 const nodes={inbox:{},'inbox-count':{}},$=id=>nodes[id];
 const V={esc:s=>String(s||''),taskLabel:t=>t.title,relative:()=>'',timeTag:()=>'',stamp:()=>'',statusName:()=> '막힘',roleName:()=> '조율자',icons:{x:'x',checkcheck:'',copy:'',alert:''},sourceBox:text=>String(text||''),actionButton:text=>text};
 for(const [kind,title,want] of [
  ['structure','📐 구조 검토','구조 검토'],['decision','🧭 Maestro 결정','조율자 결정'],['maestro','Maestro','조율자'],['decision','🧭 설계자 결정','설계자 결정'],
  ['run_request','🔧 명령 승인 T-4 | ❓ 사용자 제목','명령 승인 T-4 | ❓ 사용자 제목'],
  ['engine_stopped','🛑 엔진이 멈췄다','엔진이 멈췄다'],
  ['needs_input','❓ 사용자 제목','❓ 사용자 제목'],['blocked','🔧 사용자 제목','🔧 사용자 제목'],
  ['retro','📐 사용자 제안','📐 사용자 제안']]){
  const row={kind,title,text:'내용',key:'k'};assert.equal(inboxTitle(row),want);
  paintInbox({inbox:[row],tasks:[]});assert.ok(nodes.inbox.innerHTML.includes(want),nodes.inbox.innerHTML);
  if(title!==want)assert.ok(!nodes.inbox.innerHTML.includes(title),nodes.inbox.innerHTML);
 }
 console.log('Inbox: generated prefix removed, user emoji titles retained',process.version,process.platform);
 `)
}

func TestConsoleUntilIcon(t *testing.T) {
	t.Parallel()
	views := mustConsoleAsset(t, "views.js")
	css := mustConsoleAsset(t, "console.css")
	t.Run("placement", func(t *testing.T) {
		for _, section := range [][2]string{{"export function taskRow(", "function refLabel("}, {"export function goalTaskRow(", "export function taskMatches("}} {
			row := consoleTextSection(t, views, section[0], section[1])
			requireConsoleText(t, row, `<td data-col="actions"><span class="row-actions">${rowActions(t,control,engine)}</span></td>`)
		}
	})
	t.Run("held", func(t *testing.T) {
		held := consoleTextSection(t, views, "function heldRun(", "\nfunction ")
		requireConsoleText(t, held, "return t.status==='running' && (engine==='stopped' || !t.stage && (control.mode==='stopped' || control.mode==='until' && !(control.scope||[]).includes(taskKey(t))));")
	})
	t.Run("button", func(t *testing.T) {
		button := consoleTextSection(t, views, "function untilButton(", "export function taskRow(")
		requireConsoleText(t, button,
			"const label=engine==='stopped' || ['stopped','draining'].includes(control.mode)?'여기까지 실행':control.mode==='until' && !(control.scope||[]).includes(key)?'여기까지로 변경':'여기까지만 실행';",
			"const title=pressed?'여기까지 실행 중':label==='여기까지 실행'?`${name}까지 실행`:label==='여기까지로 변경'?`실행 범위를 ${name}까지로 변경`:`${name}까지만 실행하고 멈춤`;",
			`class="small-label until"`,
			`aria-label="${label}"`, `">${label}</button>`)
		for _, fixed := range []string{`aria-label="여기까지 실행"`, `>▶|</button>`} {
			if strings.Contains(button, fixed) {
				t.Fatalf("fixed button state remains: %q", fixed)
			}
		}
	})
	t.Run("colors", func(t *testing.T) {
		for _, token := range []string{"--preview:", "--preview-line:"} {
			if strings.Contains(css, token) {
				t.Fatal("retired preview token", token)
			}
		}
		for _, selector := range []string{":root{", ":root[data-theme=dark]{"} {
			values := cssVars(cssDeclBlock(t, css, selector))
			if values["--bg-sub"] == values["--bg-hover"] || values["--bg-hover"] == values["--accent-soft"] {
				t.Fatal("scope, preview and selection must remain distinct", selector)
			}
		}
	})
	t.Run("cascade", func(t *testing.T) {
		requireConsoleSequence(t, css,
			"tr.in-scope{background:var(--bg-sub)}",
			"tr.scope-preview{background:var(--bg-hover)}")
		requireConsoleSequence(t, css,
			"tr[data-task]:hover{",
			"tr[data-task].scope-preview{background:var(--bg-hover)}",
			"tr.selected,tr[data-task].selected{")
	})
}
