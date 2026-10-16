package main

import (
	"strings"
	"testing"
)

// The console tests inspect embedded assets, not a browser runtime.
func TestConsoleUntilIcon(t *testing.T) {
	t.Parallel()
	views := mustConsoleAsset(t, "views.js")
	css := mustConsoleAsset(t, "console.css")
	t.Run("placement", func(t *testing.T) {
		for _, section := range [][2]string{{"export function taskRow(", "function refLabel("}, {"export function goalTaskRow(", "export function taskMatches("}} {
			row := consoleTextSection(t, views, section[0], section[1])
			requireConsoleText(t, row, `<td data-col="actions">${untilButton(t,control,engine)}</td>`)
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
			"const icon=t.status==='running' && !heldRun(t,control,engine)?'❚❚':'▶|';",
			`aria-label="${label}"`, `">${icon}</button>`)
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
