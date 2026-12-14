package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/testdir"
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
	cmd := childCLI(t, c.home, c.profile, "", "grant-folder-dac", "tree", path, grantFileID(t, path), sid)
	if e, ok := cmd.Run().(*exec.ExitError); !ok || e.ExitCode() != 0x20030000 {
		t.Fatalf("partial grant: %v", e)
	}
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

func checkBackgroundDenyNotice(t *testing.T, c *sandboxChat) {
	t.Helper()
	// The worker denies writes to Git hooks. It must report both
	// junctions as one group without entering their destinations.
	hooks := filepath.Join(c.repo, ".git", "hooks")
	if err := os.MkdirAll(hooks, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"outside-a", "outside-b"} {
		linkFolder(t, filepath.Join(hooks, name), testdir.New(t))
	}
	c.sandboxSend("Background", testdir.CallReply("shell", "command", "echo scope", "background", true))
	const skipped = "재해석 지점 2개에 요청한 금지를 적용하지 못함"
	if got := c.sandboxResult("Background"); !strings.Contains(got, "id=") || strings.Count(got, "샌드박스 권한 경고") != 1 || strings.Count(got, skipped) != 1 {
		t.Fatal(got)
	}
	c.sandboxSend("Next", testdir.CallReply("shell", "command", "echo again"))
	if got := c.sandboxResult("Next"); strings.Contains(got, "샌드박스 권한 경고") {
		t.Fatal(got)
	}
	notices := 0
	for _, item := range c.view(c.path).Items {
		if item.Kind == "notice" {
			notices += strings.Count(item.Text, skipped)
		}
	}
	if notices != 1 {
		t.Fatalf("expected one deny warning, got %d", notices)
	}
}
