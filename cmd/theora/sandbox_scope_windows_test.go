package main_test

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/store"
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
	old, err := windows.GetSecurityInfo(h, windows.SE_KERNEL_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err == nil {
		var control windows.SECURITY_DESCRIPTOR_CONTROL
		control, _, err = old.Control()
		if err == nil && control&windows.SE_DACL_AUTO_INHERITED != 0 {
			err = old.SetControl(windows.SE_DACL_AUTO_INHERIT_REQ, windows.SE_DACL_AUTO_INHERIT_REQ)
		}
	}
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

// Compare the stored descriptor, not inheritance inferred by the file provider.
func grantSecurity(t *testing.T, path string) string {
	t.Helper()
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(path), windows.READ_CONTROL, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	sd, err := windows.GetSecurityInfo(h, windows.SE_KERNEL_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	return sd.String()
}

// Windows may format a numeric SID as a well-known alias, e.g. LA.
func checkAddedDAC(t *testing.T, path, before, sid, flags string) {
	t.Helper()
	sd, err := windows.SecurityDescriptorFromString("D:(A;" + flags + ";WD;;;" + sid + ")")
	if err != nil {
		t.Fatal(err)
	}
	entry := strings.TrimPrefix(sd.String(), "D:")
	got := grantSecurity(t, path)
	if strings.Count(got, entry) != 1 || strings.Replace(got, entry, "", 1) != before {
		t.Fatalf("%s: want only %s added to %s, got %s", path, entry, before, got)
	}
	if strings.Contains(flags, "ID") && got != before+entry {
		t.Fatalf("%s: inherited allow must follow existing entries: %s", path, got)
	}
}

// Exercise the exact command used after approval without elevation.
func checkGrantScope(t *testing.T, c *sandboxChat) {
	t.Helper()
	base := testdir.New(t)
	sid := prepareGrantDirectory(t, base)
	inherit, legacy := filepath.Join(base, "inherit"), filepath.Join(base, "legacy")
	for _, dir := range []string{inherit, legacy} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	// A stored ACL without the auto-inheritance mark and an existing
	// explicit grant for this same user must both survive.
	defer temporaryDACL(t, legacy, "D:(A;;FR;;;"+sid+")(A;OICI;0x1301bf;;;AU)(A;OICI;FA;;;SY)")()
	for _, path := range []string{legacy, inherit, base} {
		checkGrantedFolder(t, c, path, sid)
	}
	checkGrantFailures(t, c, sid)
}

func checkGrantedFolder(t *testing.T, c *sandboxChat, path, sid string) {
	t.Helper()
	old, next := filepath.Join(path, "old"), filepath.Join(path, "next")
	testdir.Write(t, old, "old")
	childBefore, before := grantSecurity(t, old), grantSecurity(t, path)
	id := grantFileID(t, path)
	grant := func(mode string) {
		t.Helper()
		if out, err := childCLI(t, c.home, c.profile, "", "grant-folder-dac", mode, path, id, sid).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", mode, err, out)
		}
	}
	grant("single")
	grant("single")
	checkAddedDAC(t, path, before, sid, "")
	testdir.Write(t, next, "new")
	if got := grantSecurity(t, old); got != childBefore || grantSecurity(t, next) != childBefore {
		t.Fatalf("before %s, old %s, next %s", childBefore, got, grantSecurity(t, next))
	}
	before = grantSecurity(t, path)
	deep := filepath.Join(path, "open", "deep")
	testdir.Write(t, deep, "existing")
	dirBefore, deepBefore := grantSecurity(t, filepath.Dir(deep)), grantSecurity(t, deep)
	protected := filepath.Join(path, "protected")
	testdir.Write(t, filepath.Join(protected, "nested"), "locked")
	defer denyPermissionChange(t, protected)()
	fence, nested := grantSecurity(t, protected), grantSecurity(t, filepath.Join(protected, "nested"))
	grant("tree")
	grant("tree")
	checkAddedDAC(t, path, before, sid, "OICI")
	checkAddedDAC(t, old, childBefore, sid, "ID")
	checkAddedDAC(t, next, childBefore, sid, "ID")
	checkAddedDAC(t, filepath.Dir(deep), dirBefore, sid, "OICIID")
	checkAddedDAC(t, deep, deepBefore, sid, "ID")
	if grantSecurity(t, protected) != fence || grantSecurity(t, filepath.Join(protected, "nested")) != nested {
		t.Fatal("protected subtree changed")
	}
	checkGrantReplacement(t, c, id, sid)
}

func grantFileID(t *testing.T, path string) string {
	t.Helper()
	folder, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer folder.Close()
	var info [24]byte
	if err := windows.GetFileInformationByHandleEx(windows.Handle(folder.Fd()), windows.FileIdInfo, &info[0], uint32(len(info))); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%016x:%x", binary.LittleEndian.Uint64(info[:8]), info[8:])
}

func checkGrantReplacement(t *testing.T, c *sandboxChat, id, sid string) {
	t.Helper()
	replacement := testdir.New(t)
	prior := grantSecurity(t, replacement)
	for _, scope := range []string{"single", "tree"} {
		if err := childCLI(t, c.home, c.profile, "", "grant-folder-dac", scope, replacement, id, sid).Run(); err == nil || grantSecurity(t, replacement) != prior {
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
	linked := filepath.Join(c.repo, "linked.txt")
	testdir.Write(t, linked, "existing")
	if err := os.Link(linked, filepath.Join(testdir.New(t), "outside.txt")); err != nil {
		t.Fatal(err)
	}
	defer denyPermissionChange(t, linked)()
	c.sandboxSend("Existing files", testdir.CallReply("shell", "command", `echo changed > locked\old.txt`))
	result := c.sandboxResult("Existing files")
	if !strings.Contains(result, "blocked.txt") || !strings.Contains(result, "locked") || !strings.Contains(strings.ToLower(result), strings.ToLower("이름이 여럿인 파일이라 권한을 바꾸지 않음 · "+linked)) {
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
	c.call("PUT", "/api/sandbox/settings", map[string]int{"idle_seconds": 1}, 200)
	waitBoxes(t, c.home, 0)
	checkGitPlaceholder(t, c.repo, false)
	// A fresh propagation would now find a denied file and refuse to start.
	later := filepath.Join(c.repo, "later.txt")
	testdir.Write(t, later, "existing")
	restore := denyPermissionChange(t, later)
	c.sandboxSend("After idle", testdir.CallReply("shell", "command", "echo scope > after.txt"))
	got := c.sandboxResult("After idle")
	restore()
	if !strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	checkScopeFile(t, c.repo, "after.txt")
	c.sandboxSend("Blocked", testdir.CallReply("shell", "command", `echo blocked > private-data\blocked.txt`))
	if got := c.sandboxResult("Blocked"); !strings.Contains(got, "샌드박스 쓰기 제한") || !strings.Contains(got, "private-data") || strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	waitBoxes(t, c.home, 0)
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

// A console-launched Task has no visible stderr. Check the two user
// surfaces and the actual requests to the implementer.
func TestSRTTaskWriteLimit(t *testing.T) {
	testdir.SRT(t)
	j := consoleNewJob(t)
	j.onPlan = func(context.Context) error {
		work, err := filepath.Glob(filepath.Join(j.home, "theora-work", "*", "work"))
		if err != nil || len(work) != 1 {
			return fmt.Errorf("work: %v: %v", work, err)
		}
		for i := range 4 {
			if err := fileio.EnsurePrivateDirectory(filepath.Join(work[0], fmt.Sprintf("restricted-output-%d", i))); err != nil {
				return err
			}
		}
		return nil
	}
	responses := j.answers()
	responses["chat"] = testdir.Fixed(testdir.Text("Ready to discuss."))
	blocked := testdir.Call("shell", "command", `echo blocked > restricted-output-3\log.txt`)
	other := testdir.Call("shell", "command", "exit 7")
	responses["author"] = testdir.Steps(
		testdir.Check(testdir.Reply(blocked, other), func(q codex.Request) {
			if !testdir.ContainsText(q, "restricted-output") {
				t.Error("missing warning in implementer brief")
			}
		}),
		testdir.Check(j.workReply(), func(q codex.Request) {
			out := testdir.ToolOutput(q, blocked.CallID)
			if !strings.Contains(out, "샌드박스 쓰기 제한 4건 중 3건") || strings.Count(out, "restricted-output") != 3 || strings.Contains(out, "exit_code=0") {
				t.Errorf("shell result: %s", out)
			}
			if again := testdir.ToolOutput(q, other.CallID); !strings.Contains(again, "exit_code=7") || strings.Contains(again, "샌드박스 쓰기 제한") {
				t.Errorf("second failure: %s", again)
			}
		}))
	c := startConsole(t, j.home, j.profile, testdir.ModelServer(t, testdir.ByModel(responses)))
	events := c.events(t.Context(), "")
	var chat struct{ ID string }
	data := c.call("POST", "/api/conversations", map[string]string{"repo": j.repo, "task": j.id, "text": "Discuss the Task."}, 200)
	if err := json.Unmarshal(data, &chat); err != nil {
		t.Fatal(err)
	}
	path := "/api/conversations/" + chat.ID
	c.waitReply(events, path, "Ready to discuss.")
	endpoint := "/api/tasks/" + j.id
	c.call("POST", endpoint+"/run", nil, 200)
	var detail struct {
		Summary   store.TaskSummary
		Decisions []struct{ Choice, Reason string }
	}
	waitConsole(t, events, "Task completion", func() bool {
		c.get(endpoint, &detail)
		return detail.Summary.Reason != ""
	})
	if detail.Summary.Reason != "passed" {
		t.Fatalf("Task stopped: %+v", detail)
	}
	var decisions, notices int
	for _, d := range detail.Decisions {
		if strings.Contains(d.Choice, "샌드박스 쓰기 제한") && strings.Count(d.Reason, "restricted-output") == 4 {
			decisions++
		}
	}
	for _, item := range c.view(path).Items {
		if item.Kind == "notice" && strings.Contains(item.Text, j.id+" 샌드박스 쓰기 제한") && strings.Count(item.Text, "restricted-output") == 4 {
			notices++
		}
	}
	if decisions != 1 || notices != 1 {
		t.Fatalf("decisions %d, notices %d", decisions, notices)
	}
}

// A repository is kept by conversations, independently of which worker
// last used it. Test every release point with no running worker.
func TestSRTIdleRepositoryLifetime(t *testing.T) {
	testdir.SRT(t)
	c := sandboxConsole(t)
	c.mode = "auto"
	c.call("PUT", "/api/sandbox/settings", map[string]int{"idle_seconds": 1}, 200)
	open := func() string {
		t.Helper()
		c.sandboxOpen()
		c.sandboxSend("Write", testdir.CallReply("shell", "command", "echo scope > note.txt"))
		if out := c.sandboxResult("Write"); !strings.Contains(out, "exit_code=0") {
			t.Fatal(out)
		}
		waitBoxes(t, c.home, 0)
		testdir.CheckKeptRepo(t, c.repo)
		testdir.CheckGrants(t, []string{c.home})
		return c.path
	}
	first, second := open(), open()
	c.call("POST", first+"/archive", nil, 200)
	testdir.CheckKeptRepo(t, c.repo)
	c.call("PUT", second+"/mode", map[string]string{"mode": "full"}, 200)
	testdir.CheckGrants(t, []string{c.repo})
	checkArchiveCleanupFailure(t, c, open())
	open()
	c.quit()
	testdir.CheckGrants(t, []string{c.repo})
	c = sandboxConsole(t)
	c.mode = "auto"
	c.call("PUT", "/api/sandbox/settings", map[string]int{"idle_seconds": 1}, 200)
	open()
	c.stop()
	testdir.CheckKeptRepo(t, c.repo)
	restarted := startConsole(t, c.home, c.profile, "")
	var health struct {
		Error string `json:"cleanup_error"`
	}
	restarted.get("/api/health", &health)
	if health.Error != "" {
		t.Fatal(health.Error)
	}
	testdir.CheckGrants(t, []string{c.repo, c.home})
}

func checkArchiveCleanupFailure(t *testing.T, c *sandboxChat, path string) {
	t.Helper()
	defer denyPermissionChange(t, c.repo)()
	c.call("POST", path+"/archive", nil, 200)
	var health struct {
		Error  string `json:"cleanup_error"`
		Grants []struct{ Path, Ticket string }
	}
	c.get("/api/health", &health)
	if !strings.Contains(strings.ToLower(health.Error), strings.ToLower(c.repo)) || len(health.Grants) != 1 || !strings.EqualFold(health.Grants[0].Path, c.repo) || health.Grants[0].Ticket == "" {
		t.Fatalf("archive cleanup: %+v", health)
	}
	for _, item := range c.view(path).Items {
		if item.Kind == "notice" && strings.Contains(item.Text, "저장소 쓰기 권한 회수 실패") {
			t.Fatal(item)
		}
	}
}
