package main_test

import (
	"encoding/binary"
	"fmt"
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
	root := testdir.Drive(t, base)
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
		if !strings.Contains(strings.ToLower(p.Scope), strings.ToLower(tc.dir)) || strings.Contains(p.Scope, "권한 변경") {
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
	checkBlockedChildren(t)
	checkWriteWarnings(t)
	checkCleanupPermission(t, filepath.Join(base, "shared"))
	checkGrantScope(t, c)
}

// A crash leaves inherited entries to remove. Losing WRITE_DAC before
// restart should produce the same action as a failed session start.
func checkCleanupPermission(t *testing.T, shared string) {
	t.Helper()
	c := sandboxConsole(t)
	c.mode = "auto"
	c.sandboxOpen()
	c.sandboxSend("Before crash", testdir.CallReply("shell", "command", "echo test > file.txt"))
	if out := c.sandboxResult("Before crash"); !strings.Contains(out, "exit_code=0") {
		t.Fatal(out)
	}
	if err := os.Mkdir(shared, 0700); err != nil {
		t.Fatal(err)
	}
	c.sandboxSend("Share", testdir.CallReply("shell", "command", "echo shared > shared.txt", "dir", shared))
	c.sandboxAnswer(c.sandboxPending(), "allow_once")
	if out := c.sandboxResult("Share"); !strings.Contains(out, "exit_code=0") {
		t.Fatal(out)
	}
	// Keep the creation grant live in a different console. The first
	// console's cleanup must show this failure as well as the DAC denial.
	other := sandboxConsole(t)
	other.repo, other.mode = shared, "auto"
	other.sandboxOpen()
	other.sandboxSend("Hold", testdir.CallReply("shell", "command", "echo holding > held.txt"))
	if out := other.sandboxResult("Hold"); !strings.Contains(out, "exit_code=0") {
		t.Fatal(out)
	}
	c.stop()
	func() {
		defer other.stop()
		defer denyPermissionChange(t, c.repo)()
		next := startConsole(t, c.home, c.profile, "")
		defer next.stop()
		var health struct {
			Error  string `json:"cleanup_error"`
			Grants []struct {
				Path, Ticket string
				Tree         bool
			}
		}
		next.get("/api/health", &health)
		if !strings.Contains(health.Error, "still has a holder") || !strings.Contains(strings.ToLower(health.Error), strings.ToLower(shared)) {
			t.Fatalf("mixed cleanup: %s", health.Error)
		}
		if len(health.Grants) != 1 || !strings.EqualFold(health.Grants[0].Path, c.repo) || !health.Grants[0].Tree || health.Grants[0].Ticket == "" {
			t.Fatalf("cleanup grants: %+v", health.Grants)
		}
	}()
	for _, prior := range []*sandboxChat{other, c} {
		var health struct {
			Error string `json:"cleanup_error"`
		}
		startConsole(t, prior.home, prior.profile, "").get("/api/health", &health)
		if health.Error != "" {
			t.Fatal(health.Error)
		}
	}
	testdir.CheckGrants(t, []string{c.repo, shared})
}

func denyPermissionChange(t *testing.T, path string) func() {
	t.Helper()
	// OWNER RIGHTS suppresses implicit WRITE_DAC. Keep a handle for
	// restoration and change this object alone, leaving children intact.
	return temporaryDACL(t, path, "D:P(A;;0x1301bf;;;OW)(A;;FA;;;SY)")
}

func temporaryDACL(t *testing.T, path, descriptor string) func() {
	t.Helper()
	sd, err := windows.SecurityDescriptorFromString(descriptor)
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
func checkGrantScope(t *testing.T, c *sandboxChat) {
	t.Helper()
	path := testdir.New(t)
	sid := prepareGrantDirectory(t, path)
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
	var info [24]byte
	if err := windows.GetFileInformationByHandleEx(windows.Handle(folder.Fd()), windows.FileIdInfo, &info[0], uint32(len(info))); err != nil {
		t.Fatal(err)
	}
	id := fmt.Sprintf("%016x:%x", binary.LittleEndian.Uint64(info[:8]), info[8:])
	if out, err := childCLI(t, c.home, c.profile, "", "grant-folder-dac", "single", path, id, sid).CombinedOutput(); err != nil {
		t.Fatalf("grant: %v %s", err, out)
	}
	testdir.Write(t, next, "new")
	if got := security(path); !strings.Contains(got, "(A;;WD;;;"+sid+")") || before != security(old) || before != security(next) {
		t.Fatalf("folder %s, before %s, old %s, next %s", got, before, security(old), security(next))
	}
	if out, err := childCLI(t, c.home, c.profile, "", "grant-folder-dac", "tree", path, id, sid).CombinedOutput(); err != nil {
		t.Fatalf("tree grant: %v %s", err, out)
	}
	if got := security(old); got == before || !strings.Contains(got, ";WD;;;"+sid+")") {
		t.Fatalf("missing inherited right: %s", got)
	}
	replacement := testdir.New(t)
	prior := security(replacement)
	for _, scope := range []string{"single", "tree"} {
		if err := childCLI(t, c.home, c.profile, "", "grant-folder-dac", scope, replacement, id, sid).Run(); err == nil || security(replacement) != prior {
			t.Fatalf("%s: granted to replacement", scope)
		}
	}
}

func checkBlockedChildren(t *testing.T) {
	t.Helper()
	c := sandboxConsole(t)
	c.mode = "auto"
	c.sandboxOpen()
	locked := filepath.Join(c.repo, "locked")
	file := filepath.Join(c.repo, "blocked.txt")
	testdir.Write(t, filepath.Join(locked, "old.txt"), "old")
	testdir.Write(t, file, "old")
	defer denyPermissionChange(t, locked)()
	defer denyPermissionChange(t, file)()
	c.sandboxSend("Existing files", testdir.CallReply("shell", "command", `echo changed > locked\old.txt`))
	result := c.sandboxResult("Existing files")
	if !strings.Contains(result, "blocked.txt") || !strings.Contains(result, "locked") {
		t.Fatal(result)
	}
	for _, item := range c.view(c.path).Items {
		if item.Kind != "notice" || len(item.Grants) != 2 {
			continue
		}
		seen := map[string]bool{}
		for _, g := range item.Grants {
			if g.Ticket != "" && g.Tree != g.File {
				seen[strings.ToLower(g.Path)] = g.Tree
			}
		}
		if tree, ok := seen[strings.ToLower(file)]; ok && !tree && seen[strings.ToLower(locked)] {
			return
		}
	}
	t.Fatal("missing directory and file actions")
}

func prepareGrantDirectory(t *testing.T, path string) string {
	t.Helper()
	// The workspace itself may already inherit the user's WRITE_DAC.
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sid := user.User.Sid.String()
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;0x1301bf;;;AU)(A;OICI;FA;;;SY)")
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err = windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
	return sid
}

// An unreadable ACL and an inheritance boundary limit only their own
// subtrees. Other writes must run, with one actionable diagnostic.
func checkWriteWarnings(t *testing.T) {
	t.Helper()
	c := sandboxConsole(t)
	protected := filepath.Join(c.repo, "private-data")
	unreadable := filepath.Join(c.repo, "unreadable")
	for _, path := range []string{protected, unreadable} {
		testdir.Write(t, filepath.Join(path, "original.txt"), "original")
	}
	defer temporaryDACL(t, protected, "D:P(A;;FA;;;OW)(A;;FA;;;SY)")()
	defer temporaryDACL(t, unreadable, "D:P(D;;RC;;;OW)(A;;0x1301bf;;;OW)(A;;FA;;;SY)")()
	c.mode = "auto"
	c.sandboxOpen()
	c.sandboxSend("Other files", testdir.CallReply("shell", "command", "echo scope > sibling.txt"))
	if got := c.sandboxResult("Other files"); !strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	checkScopeFile(t, c.repo, "sibling.txt")
	count := 0
	for _, item := range c.view(c.path).Items {
		if item.Kind != "notice" || !strings.Contains(item.Text, "샌드박스 쓰기 제한") {
			continue
		}
		if len(item.Grants) != 0 || !strings.Contains(item.Text, "private-data") || !strings.Contains(item.Text, "unreadable") {
			t.Fatal(item)
		}
		count++
	}
	if count != 1 {
		t.Fatalf("write warnings: %d", count)
	}
	c.call("POST", c.path+"/archive", nil, 200)
	testdir.CheckGrants(t, []string{c.repo})
}
