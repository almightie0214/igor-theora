package sandbox_test

import (
	"fmt"
	"testing"

	"github.com/almightie0214/igor-theora/core/sandbox"
)

func TestSandboxDefenderDetection(t *testing.T) {
	t.Parallel()
	event := func(path, process string) string {
		return fmt.Sprintf(`<Event><EventData><Data Name="Detection ID">sample</Data><Data Name="Threat Name">Example</Data><Data Name="Path">%s</Data><Data Name="Process Name">%s</Data></EventData></Event>`, path, process)
	}
	const worker = `C:\tools\worker.exe`
	dirs := []string{`C:\work\task-2`}
	// Keep the recorded command's path outside dirs so only the command can match.
	commands := []string{`powershell -File "build report.ps1"`, `type D:\work\task-20`}
	for _, tc := range []struct {
		name, xml         string
		concerns, invalid bool
	}{
		{"project file", event(`file:_c:/WORK/TASK-2/output.txt; process:_pid:1`, worker), true, false},
		{"task directory with unknown process", event(`file:_C:\work\task-2`, "Unknown"), true, false},
		{"other task on same host", event(`file:_C:\work\task-20\output.txt`, worker), false, false},
		{"parent traversal to other task", event(`file:_C:\work\task-2\..\task-20\output.txt`, worker), false, false},
		{"unrelated file", event(`file:_D:\downloads\file.txt`, "Unknown"), false, false},
		{"quoted powershell", event(`CmdLine:_"C:\Program Files\PowerShell\pwsh.exe" -FILE   "build report.ps1"`, worker), true, false},
		{"quoted path in task", event(`CmdLine:_cmd.exe /c type "C:/work/task-2/output file.txt"`, worker), true, false},
		{"quoted path in other task", event(`CmdLine:_cmd.exe /c type "C:/work/task-20/output file.txt"`, worker), false, false},
		{"command prompt with recorded path", event(`cmdline:_cmd.exe /d /v:off /s /c "TYPE  d:/WORK/TASK-20"`, worker), true, false},
		{"no arguments", event(`cmdline:_"C:\Windows\System32\cmd.exe"`, worker), false, false},
		{"command path is prefix of recorded path", event(`cmdline:_cmd.exe /d /v:off /s /c "type D:\work\task-2"`, worker), false, false},
		{"truncated XML", `<Event><EventData>`, false, true},
		{"missing detection ID", `<Event><EventData><Data Name="Path">file:_C:\work\task-2\report.txt</Data></EventData></Event>`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := sandbox.ParseDefenderEvent(tc.xml)
			if tc.invalid {
				if err == nil {
					t.Fatal("accepted incomplete detection")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := d.Concerns(dirs, commands); got != tc.concerns {
				t.Errorf("concerns this task = %t, want %t", got, tc.concerns)
			}
			if tc.name == "project file" && (d.Process != worker || d.Threat != "Example" || d.ID != "sample") {
				t.Errorf("parsed detection: %+v", d)
			}
		})
	}
}
