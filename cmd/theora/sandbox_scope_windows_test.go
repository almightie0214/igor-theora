package main_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/testdir"
	"golang.org/x/sys/windows"
)

func TestSRTWritePermissionNotice(t *testing.T) {
	testdir.SRT(t)
	base := testdir.New(t)
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.ToSlash(base))
	c := sandboxConsole(t)
	c.repo = filepath.Join(base, "no-change-permissions")
	if err := os.Mkdir(c.repo, 0700); err != nil {
		t.Fatal(err)
	}
	// OWNER RIGHTS suppresses the owner's implicit WRITE_DAC. Modify includes delete.
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;0x1301bf;;;OW)(A;;FA;;;SY)")
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err = windows.SetNamedSecurityInfo(c.repo, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
	c.mode = "auto"
	c.sandboxOpen()
	const reason = "권한 목록을 바꿀 권리(권한 변경)"
	for _, word := range []string{"Write", "Retry"} {
		c.sandboxSend(word, testdir.CallReply("shell", "command", "echo blocked > note.txt"))
		if got := c.sandboxResult(word); !strings.Contains(got, reason) || !strings.Contains(got, "소유자:") {
			t.Fatal(got)
		}
	}
	count := 0
	for _, item := range c.view(c.path).Items {
		if item.Kind == "notice" && strings.Contains(item.Text, reason) {
			if item.Grant == "" || !strings.Contains(item.Text, filepath.Base(c.repo)) {
				t.Fatal(item)
			}
			count++
		}
	}
	if count != 1 {
		t.Fatalf("permission notices: %d", count)
	}
	testdir.CheckGrants(t, []string{c.repo})
	c.stop()
	restarted := startConsole(t, c.home, c.profile, "")
	var health struct {
		Error string `json:"cleanup_error"`
	}
	restarted.get("/api/health", &health)
	if health.Error != "" {
		t.Fatal(health.Error)
	}
}
