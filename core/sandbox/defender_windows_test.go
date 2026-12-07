package sandbox_test

import (
	"bytes"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/sandbox"
)

// Real detections cannot be triggered, so recorded and hand-made Operational events go
// through the production path: parse the rendered event, then ask whether it concerns
// a task's workspace or one of its commands.
func TestDefenderDetections(t *testing.T) {
	fixture := func(name string) string {
		data, err := os.ReadFile(filepath.Join("testdata", "defender-"+name+".xml"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	event := func(path string) string {
		var b bytes.Buffer
		xml.EscapeText(&b, []byte(path))
		return `<Event><EventData><Data Name="Detection ID">{0}</Data><Data Name="Path">` + b.String() + `</Data></EventData></Event>`
	}
	ps, cmdEvent, file := fixture("cmdline-powershell"), fixture("cmdline-cmd"), fixture("file-process")

	// Defender logs a long script truncated after its first lines, with LF line ends.
	d, err := sandbox.ParseDefenderEvent(ps)
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(d.Path, "\n")
	if !ok || rest == "" {
		t.Fatal("expected the truncated multiline script")
	}
	script := "powershell -Command try { [Console]::OutputEncoding=[System.Text.Encoding]::UTF8 } catch {}\r\n" +
		strings.ReplaceAll(rest, "\n", "\r\n") + "ion)\r\n'@ | python -"
	recorded, err := sandbox.ParseDefenderEvent(file)
	if err != nil {
		t.Fatal(err)
	}

	const cmd = `CmdLine:_C:\Windows\System32\cmd.exe /d /v:off /s /c `
	const line = "echo %SRT_TEST_VALUE%&cd&echo err 1>&2&exit /b 7"
	const exe = `I:\project\igor-theora\.theora\runtime\theora-1fb3dc9d4474.exe`
	unrelated, unrelatedCmds := []string{"", `I:\unrelated`}, []string{"dir"}
	for _, tc := range []struct {
		name, event      string
		detection        sandbox.Detection // Path is a prefix; zero skips the field check
		dirs, commands   []string
		concerns, broken bool
	}{
		{"powershell unrelated", ps, sandbox.Detection{ID: "{44EC9070-1A75-4F47-A216-EDE91777E04A}", Threat: "Trojan:Win32/ClickFix.GGW!MTB",
			Path: `CmdLine:_C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe `, Process: "Unknown"}, unrelated, unrelatedCmds, false, false},
		{"powershell longer CRLF command", ps, sandbox.Detection{}, nil, []string{script}, true, false},
		{"cmd unrelated", cmdEvent, sandbox.Detection{ID: "{7D265F5F-3F82-4A50-9F58-11E0E960B62D}", Threat: "Trojan:Win32/WebShellTerminal.B",
			Path: cmd, Process: "Unknown"}, unrelated, unrelatedCmds, false, false},
		{"cmd recorded", cmdEvent, sandbox.Detection{}, nil, []string{strings.ToUpper(line)}, true, false},
		{"cmd quoted", event(cmd + `"` + line + `"`), sandbox.Detection{}, nil, []string{strings.ToUpper(line)}, true, false},
		{"cmd upper case quoted exe", event(`CMDLINE:_"C:\Program Files\cmd.exe" /D /V:OFF /S /C "` + line + `"`), sandbox.Detection{}, nil, []string{strings.ToUpper(line)}, true, false},
		{"cmd empty arguments", event(cmd + `""`), sandbox.Detection{}, nil, []string{line}, false, false},
		{"file unrelated", file, sandbox.Detection{ID: "{0FF0B086-A21D-44DA-8821-5EC9F1F428FF}", Threat: "Trojan:Win32/Bearfoos.B!ml",
			Path: "file:_" + exe + "; process:_pid:36828,", Process: exe}, unrelated, unrelatedCmds, false, false},
		{"file in workspace", file, sandbox.Detection{}, []string{`i:\project\IGOR-THEORA\.theora\runtime`}, nil, true, false},
		{"file path is no command", file, sandbox.Detection{}, nil, []string{recorded.Path}, false, false},
		{"missing detection ID", "<Event/>", sandbox.Detection{}, nil, nil, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := sandbox.ParseDefenderEvent(tc.event)
			if (err != nil) != tc.broken {
				t.Fatalf("err %v, want broken %v", err, tc.broken)
			}
			want := tc.detection
			if want.ID != "" && (d.ID != want.ID || d.Threat != want.Threat || !strings.HasPrefix(d.Path, want.Path) || d.Process != want.Process) {
				t.Fatalf("unexpected detection: %+v", d)
			}
			if err == nil && d.Concerns(tc.dirs, tc.commands) != tc.concerns {
				t.Fatalf("concerns %v, want %v: %+v", !tc.concerns, tc.concerns, d)
			}
		})
	}
}
