package main_test

import (
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"unsafe"

	"github.com/almightie0214/igor-theora/internal/testdir"
	"golang.org/x/sys/windows"
)

// A blocked child must not stop a later sibling or redirect a grant.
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
	msg, err := runGrantChild(t, c, "tree", path, grantFileID(t, path), sid)
	if err == nil || !strings.Contains(msg, "하위 일부") || (!strings.Contains(msg, one) && !strings.Contains(msg, two)) {
		t.Fatalf("partial grant: %v %s", err, msg)
	}
	checkAddedDAC(t, allowed, prior, sid, "OICIID")
	out, err := runGrantChild(t, c, "single", link, grantFileID(t, link), sid)
	if err == nil || !strings.Contains(out, "이름이 여럿인 파일이라 권한을 바꾸지 않음 · "+link) {
		t.Fatalf("hard link: %v %s", err, out)
	}
	for _, name := range external {
		if got := grantSecurity(t, name); got != before[name] {
			t.Fatalf("changed %s: %s -> %s", name, before[name], got)
		}
	}
}

var buildGrantHelper = sync.OnceValue(func() error {
	cmd := exec.Command("go", "build", "-o", binaryPath("theora-admin"), "./installer/windows")
	cmd.Dir = filepath.Join("..", "..")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build grant helper: %w: %s", err, out)
	}
	return nil
})

// Exercise the real command's OS reply channel without an elevation prompt.
// Neither standard output nor standard error is connected.
func runGrantChild(t *testing.T, c *sandboxChat, mode, path, id, sid string) (string, error) {
	t.Helper()
	nonce := rand.Text()
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;OW)(A;;GW;;;BA)")
	if err != nil {
		t.Fatal(err)
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	pipe, err := windows.CreateNamedPipe(windows.StringToUTF16Ptr(`\\.\pipe\theora-grant-`+nonce), windows.PIPE_ACCESS_INBOUND|windows.FILE_FLAG_FIRST_PIPE_INSTANCE, windows.PIPE_REJECT_REMOTE_CLIENTS|windows.PIPE_NOWAIT, 1, 0, 65536, 0, &sa)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(pipe)
	if err := buildGrantHelper(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), binaryPath("theora-admin"), "grant-folder-dac", mode, path, id, sid, nonce)
	cmd.Env = append(os.Environ(), "THEORA_HOME="+c.home, "USERPROFILE="+c.profile, "HOME="+c.profile)
	err = cmd.Run()
	if err == nil {
		return "", nil
	}
	var buf [65536]byte
	var n uint32
	if readErr := windows.ReadFile(pipe, buf[:], &n, nil); readErr != nil || n == 0 {
		t.Fatalf("missing grant result: %v, %v", err, readErr)
	}
	return string(buf[:n]), err
}
