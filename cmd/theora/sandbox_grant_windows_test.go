package main_test

import (
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/testdir"
	"golang.org/x/sys/windows"
)

// Exercise the one-way report channel used after approval, without UAC.
// Two failed branches must not prevent a later sibling from receiving the grant.
func checkGrantFailures(t *testing.T, c *sandboxChat, sid string) {
	t.Helper()
	path, outside := testdir.New(t), testdir.New(t)
	file := filepath.Join(outside, "outside.txt")
	testdir.Write(t, file, "untouched")
	link := filepath.Join(path, "linked.txt")
	if err := os.Link(file, link); err != nil {
		t.Fatal(err)
	}
	junction := filepath.Join(path, "junction")
	linkFolder(t, junction, outside)
	external := []string{junction, outside, file}
	before := map[string]string{}
	for _, name := range external {
		before[name] = grantSecurity(t, name)
	}
	one, two := filepath.Join(path, "a.txt"), filepath.Join(path, "b", "blocked.txt")
	for _, blocked := range []string{one, two} {
		testdir.Write(t, blocked, "blocked")
		defer temporaryDACL(t, blocked, "D:(A;;0x1301bf;;;OW)(A;;FA;;;SY)")()
	}
	allowed := filepath.Join(path, "z")
	if err := os.Mkdir(allowed, 0700); err != nil {
		t.Fatal(err)
	}
	defer temporaryDACL(t, allowed, "D:AIAR(D;;WD;;;BG)(A;;FA;;;"+sid+")(D;ID;WD;;;BG)")()
	prior := grantSecurity(t, allowed)
	checkPartialReport(t, c, path, sid, one, two)
	checkAddedDAC(t, allowed, prior, sid, "OICIID")
	out, err := childCLI(t, c.home, c.profile, "", "grant-folder-dac", "single", link, grantFileID(t, link), sid).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "이름이 여럿인 파일이라 권한을 바꾸지 않음 · "+link) {
		t.Fatalf("hard link: %v %s", err, out)
	}
	for _, name := range external {
		if got := grantSecurity(t, name); got != before[name] {
			t.Fatalf("changed %s: %s -> %s", name, before[name], got)
		}
	}
}

func checkPartialReport(t *testing.T, c *sandboxChat, path, sid, one, two string) {
	t.Helper()
	var nonce [16]byte
	rand.Read(nonce[:])
	key := fmt.Sprintf("%x", nonce)
	pipe, err := windows.CreateNamedPipe(windows.StringToUTF16Ptr(`\\.\pipe\theora-grant-`+key),
		windows.PIPE_ACCESS_INBOUND|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
		windows.PIPE_REJECT_REMOTE_CLIENTS|windows.PIPE_TYPE_MESSAGE|windows.PIPE_NOWAIT, 1, 0, 32768, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(pipe)
	cmd := childCLI(t, c.home, c.profile, "", "grant-folder-dac", "tree", path, grantFileID(t, path), sid, key)
	out, err := cmd.CombinedOutput()
	if e, ok := err.(*exec.ExitError); !ok || e.ExitCode() != 0x20030000 {
		t.Fatalf("partial grant: %v %s", err, out)
	}
	var client, n uint32
	buf := make([]byte, 32768)
	if err := windows.GetNamedPipeClientProcessId(pipe, &client); err != nil || client != uint32(cmd.Process.Pid) {
		t.Fatalf("grant report sender: %d %v", client, err)
	}
	if err := windows.ReadFile(pipe, buf, &n, nil); err != nil {
		t.Fatalf("grant report: %v %s", err, out)
	}
	for _, part := range []string{"하위 항목 2곳의 권한 변경 실패", one, two} {
		if !strings.Contains(string(buf[:n]), part) {
			t.Fatalf("missing %s in %s", part, buf[:n])
		}
	}
}
