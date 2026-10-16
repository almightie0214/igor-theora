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
			if count := strings.Count(css, token); count != 2 {
				t.Fatalf("%s definitions = %d, want light and dark", token, count)
			}
		}
		for _, theme := range []struct{ selector, preview, line string }{
			{":root{", "#e2f5f7", "#0e9bb0"},
			{":root[data-theme=dark]{", "rgba(14,155,176,.22)", "#2bb8cc"},
		} {
			block := consoleTextSection(t, css, theme.selector, "}")
			value := func(name string) string {
				return strings.TrimPrefix(consoleTextSection(t, block, name+":", ";"), name+":")
			}
			preview := value("--preview")
			if preview != theme.preview || value("--preview-line") != theme.line {
				t.Fatalf("%s preview colors do not match design", theme.selector)
			}
			if preview == value("--select") || preview == value("--selected") {
				t.Fatalf("%s preview must differ from scope and selection", theme.selector)
			}
		}
	})
	t.Run("cascade", func(t *testing.T) {
		requireConsoleSequence(t, css,
			"tr.in-scope{background:var(--select)}",
			"tr.scope-preview{box-shadow:inset 4px 0 var(--preview-line);background:var(--preview)}")
		requireConsoleSequence(t, css,
			"tr[data-task]:hover{",
			"tr[data-task].scope-preview{background:var(--preview)}",
			"tr.selected,tr[data-task].selected{")
	})
}
