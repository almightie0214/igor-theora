package sandbox_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/sandbox"
)

func readDetection(t *testing.T, fixture, id, threat, prefix, process string) sandbox.Detection {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "defender-"+fixture+".xml"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := sandbox.ParseDefenderEvent(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if d.ID != id || d.Threat != threat || !strings.HasPrefix(d.Path, prefix) || d.Process != process {
		t.Fatalf("unexpected detection: %+v", d)
	}
	if d.Concerns([]string{"", `I:\unrelated`}, []string{"dir"}) {
		t.Fatal("matched an unrelated task")
	}
	return d
}

func TestDefenderPowerShell(t *testing.T) {
	d := readDetection(t, "cmdline-powershell", "{44EC9070-1A75-4F47-A216-EDE91777E04A}",
		"Trojan:Win32/ClickFix.GGW!MTB", `CmdLine:_C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe `, "Unknown")
	_, rest, ok := strings.Cut(d.Path, "\n")
	if !ok || !strings.HasSuffix(rest, "?.descript") {
		t.Fatal("expected the truncated multiline script")
	}
	command := "powershell -Command try { [Console]::OutputEncoding=[System.Text.Encoding]::UTF8 } catch {}\r\n" +
		strings.ReplaceAll(rest, "\n", "\r\n") + "ion)\r\n'@ | python -"
	if !d.Concerns(nil, []string{command}) {
		t.Fatal("did not match the longer CRLF command")
	}
}

func TestDefenderCmd(t *testing.T) {
	const cmd = `CmdLine:_C:\Windows\System32\cmd.exe /d /v:off /s /c `
	const line = "echo %SRT_TEST_VALUE%&cd&echo err 1>&2&exit /b 7"
	d := readDetection(t, "cmdline-cmd", "{7D265F5F-3F82-4A50-9F58-11E0E960B62D}",
		"Trojan:Win32/WebShellTerminal.B", cmd, "Unknown")
	for _, path := range []string{d.Path, cmd + `"` + line + `"`, `CMDLINE:_"C:\Program Files\cmd.exe" /D /V:OFF /S /C "` + line + `"`} {
		d.Path = path
		if !d.Concerns(nil, []string{strings.ToUpper(line)}) {
			t.Fatalf("did not match %q", path)
		}
	}
	d.Path = cmd + `""`
	if d.Concerns(nil, []string{line}) {
		t.Fatal("matched empty arguments")
	}
}

func TestDefenderFile(t *testing.T) {
	const exe = `I:\project\igor-theora\.theora\runtime\theora-1fb3dc9d4474.exe`
	d := readDetection(t, "file-process", "{0FF0B086-A21D-44DA-8821-5EC9F1F428FF}",
		"Trojan:Win32/Bearfoos.B!ml", "file:_"+exe+"; process:_pid:36828,", exe)
	if !d.Concerns([]string{`i:\project\IGOR-THEORA\.theora\runtime`}, nil) || d.Concerns(nil, []string{d.Path}) {
		t.Fatal("expected only the runtime directory to match")
	}
}

func TestDefenderMissingID(t *testing.T) {
	if _, err := sandbox.ParseDefenderEvent("<Event/>"); err == nil {
		t.Fatal("accepted an event without a detection ID")
	}
}

func TestWatchDefender(t *testing.T) {
	stop, err := sandbox.WatchDefender(func(_ sandbox.Detection, err error) {
		if err != nil {
			t.Error(err)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("stop did not return")
	}
}
