package main_test

import (
	"fmt"
	"os"
	"os/exec"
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
	c := actionConsole(t, testdir.Fixed(scoreReply("read_only", 0.01)))
	repo := c.repo
	driveDir := filepath.Join(base, "drive")
	c.repo = filepath.Join(base, "no-change-permissions")
	if err := os.Mkdir(c.repo, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(driveDir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{c.repo, driveDir, repo} {
		defer denyPermissionChange(t, path)()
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
	checkPermissionNotice(t, c, c.repo, false)
	root := temporaryDrive(t, driveDir)
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "default"}, 200)
	for _, tc := range []struct {
		word, dir, command, scope, path string
		tree                            bool
	}{
		{"Root", root, `mkdir new-work && echo hello > new-work\hello.txt`, "이 폴더 하나", driveDir, false},
		{"Repository", repo, "echo hello > note.txt", "상속", repo, true},
	} {
		c.sandboxSend(tc.word, testdir.CallReply("shell", "dir", tc.dir, "command", tc.command))
		p := c.sandboxPending()
		if !strings.Contains(strings.ToLower(p.Scope), strings.ToLower(tc.dir)) || !strings.Contains(p.Scope, tc.scope) {
			t.Fatal(p)
		}
		c.sandboxAnswer(p, "allow_once")
		if got := c.sandboxResult(tc.word); !strings.Contains(got, reason) || !strings.Contains(got, tc.scope) {
			t.Fatal(got)
		}
		checkPermissionNotice(t, c, tc.path, tc.tree)
	}
	testdir.CheckGrants(t, []string{c.repo, driveDir, repo})
	c.stop()
	restarted := startConsole(t, c.home, c.profile, "")
	var health struct {
		Error string `json:"cleanup_error"`
	}
	restarted.get("/api/health", &health)
	if health.Error != "" {
		t.Fatal(health.Error)
	}
	checkCleanupPermission(t)
	checkSingleFolderGrant(t, c)
}

// A crash leaves inherited entries to remove. Losing WRITE_DAC before
// restart should produce the same action as a failed session start.
func checkCleanupPermission(t *testing.T) {
	t.Helper()
	c := sandboxConsole(t)
	c.mode = "auto"
	c.sandboxOpen()
	c.sandboxSend("Before crash", testdir.CallReply("shell", "command", "echo test > file.txt"))
	if out := c.sandboxResult("Before crash"); !strings.Contains(out, "exit_code=0") {
		t.Fatal(out)
	}
	c.stop()
	func() {
		defer denyPermissionChange(t, c.repo)()
		next := startConsole(t, c.home, c.profile, "")
		defer next.stop()
		var health struct {
			Grants []struct {
				Path, Ticket string
				Tree         bool
			}
		}
		next.get("/api/health", &health)
		if len(health.Grants) != 1 || !strings.EqualFold(health.Grants[0].Path, c.repo) || !health.Grants[0].Tree || health.Grants[0].Ticket == "" {
			t.Fatalf("cleanup grants: %+v", health.Grants)
		}
	}()
	var health struct {
		Error string `json:"cleanup_error"`
	}
	startConsole(t, c.home, c.profile, "").get("/api/health", &health)
	if health.Error != "" {
		t.Fatal(health.Error)
	}
	testdir.CheckGrants(t, []string{c.repo})
}

func denyPermissionChange(t *testing.T, path string) func() {
	t.Helper()
	// OWNER RIGHTS suppresses implicit WRITE_DAC. Keep a handle for
	// restoration and change this object alone, leaving children intact.
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;0x1301bf;;;OW)(A;;FA;;;SY)")
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(path), windows.READ_CONTROL|windows.WRITE_DAC, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	old, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err == nil {
		err = windows.SetKernelObjectSecurity(h, windows.DACL_SECURITY_INFORMATION, sd)
	}
	if err != nil {
		windows.CloseHandle(h)
		t.Fatal(err)
	}
	return func() {
		if err := windows.SetKernelObjectSecurity(h, windows.DACL_SECURITY_INFORMATION, old); err != nil {
			t.Errorf("restore %s: %v", path, err)
		}
		if err := windows.CloseHandle(h); err != nil {
			t.Error(err)
		}
	}
}

func temporaryDrive(t *testing.T, driveDir string) string {
	t.Helper()
	// Use a free drive letter. The helper resolves it back to its final name.
	var drive string
	for letter := 'Z'; letter >= 'D'; letter-- {
		name := string(letter) + ":"
		if exec.Command("subst.exe", name, driveDir).Run() == nil {
			drive = name
			break
		}
	}
	if drive == "" {
		t.Fatal("cannot map a temporary drive")
	}
	t.Cleanup(func() {
		if out, err := exec.Command("subst.exe", drive, "/d").CombinedOutput(); err != nil {
			t.Errorf("release %s: %v: %s", drive, err, out)
		}
	})
	return drive + `\`
}

func checkPermissionNotice(t *testing.T, c *sandboxChat, path string, tree bool) {
	t.Helper()
	count := 0
	for _, item := range c.view(c.path).Items {
		if item.Kind != "notice" || !strings.Contains(strings.ToLower(item.Text), strings.ToLower(path)) {
			continue
		}
		if len(item.Grants) != 1 || !strings.Contains(item.Text, "권한 목록을 바꿀 권리") {
			t.Fatal(item)
		}
		g := item.Grants[0]
		if g.Ticket == "" || g.Tree != tree || !strings.EqualFold(g.Path, path) {
			t.Fatal(g)
		}
		count++
	}
	if count != 1 {
		t.Fatalf("permission notices for %s: %d", path, count)
	}
}

// Exercise the exact command used after approval on a folder owned by
// this test. No elevation is requested. Compare the OS access lists.
func checkSingleFolderGrant(t *testing.T, c *sandboxChat) {
	t.Helper()
	path := testdir.New(t)
	old, next := filepath.Join(path, "old"), filepath.Join(path, "next")
	testdir.Write(t, old, "old")
	security := func(name string) string {
		sd, err := windows.GetNamedSecurityInfo(name, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.OWNER_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		return sd.String()
	}
	before := security(old)
	folder, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer folder.Close()
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(folder.Fd()), &info); err != nil {
		t.Fatal(err)
	}
	id := fmt.Sprintf("%d:%d", info.VolumeSerialNumber, uint64(info.FileIndexHigh)<<32|uint64(info.FileIndexLow))
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sid := user.User.Sid.String()
	if out, err := childCLI(t, c.home, c.profile, "", "grant-folder-dac", path, id, sid).CombinedOutput(); err != nil {
		t.Fatalf("grant: %v %s", err, out)
	}
	testdir.Write(t, next, "new")
	if got := security(path); !strings.Contains(got, "(A;;WD;;;"+sid+")") || before != security(old) || before != security(next) {
		t.Fatalf("folder %s, before %s, old %s, next %s", got, before, security(old), security(next))
	}
}
