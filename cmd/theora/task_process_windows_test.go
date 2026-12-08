package main_test

import (
	"net/url"
	"os/exec"
	"strings"
	"testing"
)

// Wait on native process handles while the console still owns and reaps its children.
func taskWaitForRunExit(t *testing.T, c *testConsole, _ string) {
	t.Helper()
	addr, err := url.Parse(c.base)
	if err != nil {
		t.Error(err)
		return
	}
	const wait = `$ErrorActionPreference = 'Stop'
$listener = Get-NetTCPConnection -State Listen -LocalAddress 127.0.0.1 -LocalPort PORT
$children = Get-CimInstance Win32_Process -Filter ("ParentProcessId = {0} AND Name = 'model-theora.exe'" -f $listener.OwningProcess)
foreach ($child in $children) {
    $process = Get-Process -Id $child.ProcessId -ErrorAction SilentlyContinue
    if (!$process -or $process.HasExited) { continue }
    if ($process.Path -eq $child.ExecutablePath -and !$process.WaitForExit(15000)) {
        $process.Kill()
        $process.WaitForExit()
        throw "Detached theora run did not exit: $($child.ProcessId)"
    }
}`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", strings.Replace(wait, "PORT", addr.Port(), 1))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("wait for detached run: %v: %s", err, out)
	}
}
