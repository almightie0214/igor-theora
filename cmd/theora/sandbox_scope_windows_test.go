package main_test

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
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
	// A typical drive root is traversable, but the user cannot edit its ACL.
	defer temporaryDACL(t, driveDir, "D:P(A;;0x1301bf;;;OW)(A;OICI;0x1301bf;;;AU)(A;OICI;FA;;;SY)")()
	defer denyPermissionChange(t, repo)()
	const reason = "권한 목록을 바꿀 권리(권한 변경)"
	func() {
		defer denyPermissionChange(t, c.repo)()
		c.mode = "auto"
		c.sandboxOpen()
		for _, word := range []string{"Write", "Retry"} {
			c.sandboxSend(word, testdir.CallReply("shell", "command", "echo blocked > note.txt"))
			if got := c.sandboxResult(word); !strings.Contains(got, reason) || !strings.Contains(got, "소유자:") {
				t.Fatal(got)
			}
		}
		checkPermissionNotice(t, c, c.repo, false)
	}()
	root := testdir.Drive(t, base)
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "default"}, 200)
	checkVolumeRoot(t, c, root, driveDir)
	c.sandboxSend("Repository", testdir.CallReply("shell", "dir", repo, "command", "echo hello > note.txt"))
	p := c.sandboxPending()
	if !strings.Contains(strings.ToLower(p.Scope), strings.ToLower(repo)) || strings.Contains(p.Scope, "권한 변경") {
		t.Fatal(p)
	}
	c.sandboxAnswer(p, "allow_once")
	if got := c.sandboxResult("Repository"); !strings.Contains(got, reason) || !strings.Contains(got, "상속") {
		t.Fatal(got)
	}
	checkPermissionNotice(t, c, repo, true)
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "full"}, 200)
	testdir.CheckGrants(t, []string{c.repo, driveDir, repo})
	c.stop()
	restarted := startConsole(t, c.home, c.profile, "")
	var health struct {
		Error string `json:"cleanup_error"`
	}
	restarted.waitCleanup()
	restarted.get("/api/health", &health)
	if health.Error != "" {
		t.Fatal(health.Error)
	}
	checkBlockedChildren(t)
	checkCleanupPermission(t, filepath.Join(base, "shared"))
	checkWorkspaceRevocation(t)
	checkGrantScope(t, c)
}

const releaseProblem = `srt-win acl revoke failed: C:\project\notes: access denied`

func TestSandboxRuntimeNotices(t *testing.T) {
	t.Run("older fork", func(t *testing.T) { checkRuntimeFailure(t, "0.0.83-theora.3", "", true) })
	t.Run("unrelated failure on older fork", func(t *testing.T) { checkRuntimeFailure(t, "0.0.83-theora.3", "작업 폴더 접근 거부", false) })
	t.Run("newer fork", func(t *testing.T) { checkRuntimeFailure(t, "0.0.83-theora.999", "", true) })
	t.Run("old installation", func(t *testing.T) {
		const reason = "The Windows sandbox on this machine was set up by a different release (setup version 3; this release needs 4)"
		const message = reason + ". Re-run the install to upgrade it in place (one UAC prompt):\n" +
			"  npx @almightie0214/sandbox-runtime windows-install\n  — or call installWindowsSandbox(), or run `srt-win.exe install` directly.\nNothing is granted or run until then."
		fakeRuntime(t, "0.0.83-theora.8", fmt.Sprintf(`initialize(){throw Object.assign(new Error(%q), {code:'reinstall_required'})}`, message))
		for _, msg := range runtimeStartFailure(t) {
			if !strings.Contains(msg, reason) || !strings.Contains(msg, "theora-srt windows-install --allow-loopback") ||
				strings.Count(msg, "windows-install") != 1 || strings.Contains(msg, "--force") || strings.Contains(msg, "srt-win.exe") || strings.Contains(msg, "installWindowsSandbox") {
				t.Fatal(msg)
			}
		}
	})
	t.Run("startup and release", func(t *testing.T) {
		fakeRuntime(t, "0.0.83-theora.8", fmt.Sprintf(`
initialize(){throw new Error("작업 폴더 접근 거부")},
reset(){throw Object.assign(new Error(%q), {code:'acl_release_failed'})}`, releaseProblem))
		for _, msg := range runtimeStartFailure(t) {
			if !strings.Contains(msg, "작업 폴더 접근 거부") || !strings.Contains(msg, releaseProblem) || strings.Contains(msg, "    at ") {
				t.Fatal(msg)
			}
		}
	})
	t.Run("release after successful command", checkRuntimeClose)
}

func fakeRuntime(t *testing.T, version, manager string) {
	t.Helper()
	bin := testdir.New(t)
	pkg := filepath.Join(bin, "node_modules", "@almightie0214", "sandbox-runtime")
	testdir.Write(t, filepath.Join(bin, "theora-srt.cmd"), "@exit /b 1")
	testdir.WriteJSON(t, filepath.Join(pkg, "package.json"), map[string]string{"type": "module", "version": version})
	testdir.Write(t, filepath.Join(pkg, "dist", "index.js"), `
export const SandboxRuntimeConfigSchema={parse:cfg=>cfg}
export const SandboxManager={cleanupAfterCommand(){},reset(){},`+manager+`}
`)
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	dir := filepath.Join(pkg, "vendor", "srt-win", arch)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := copyExecutable(os.Args[0], filepath.Join(dir, "srt-win.exe")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// The launcher must explain an old package's missing API without
// recognizing the spelling of any JavaScript exception.
func checkRuntimeFailure(t *testing.T, version, problem string, showVersions bool) {
	fakeRuntime(t, version, fmt.Sprintf(`initialize(){if (%q) throw new Error(%q)},wrapWithSandboxArgv(){return {}}`, problem, problem))
	supported, err := os.ReadFile("../../core/sandbox/srt-version.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range runtimeStartFailure(t) {
		if !strings.Contains(msg, problem) || strings.Contains(msg, "설치하세요") || strings.Contains(msg, "엔진 지원 판") != showVersions {
			t.Fatal(msg)
		}
		if showVersions && (!strings.Contains(msg, version) || !strings.Contains(msg, strings.TrimSpace(string(supported)))) {
			t.Fatal(msg)
		}
	}
}

func runtimeStartFailure(t *testing.T) []string {
	t.Helper()
	c := sandboxConsole(t)
	c.mode = "auto"
	c.sandboxOpen()
	c.sandboxSend("Start", testdir.CallReply("shell", "command", "echo forbidden"))
	got := c.sandboxResult("Start")
	for _, item := range c.view(c.path).Items {
		if item.Kind != "notice" || !strings.Contains(item.Text, "샌드박스를 띄우지 못함") {
			continue
		}
		return []string{got, item.Text}
	}
	t.Fatal(got)
	return nil
}

func checkRuntimeClose(t *testing.T) {
	// The fake runtime starts the real worker as the test user. Restrict
	// access to the fixture's secrets only from launch until the shell runs.
	launch, running := make(chan struct{}), make(chan struct{})
	proceed := make(chan struct{})
	defer close(proceed)
	url := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		arrive := launch
		if r.URL.Path == "/run" {
			arrive = running
		}
		select {
		case arrive <- struct{}{}:
			<-proceed
			fmt.Fprintln(w, "completed")
		case <-r.Context().Done():
		}
	})
	fakeRuntime(t, "0.0.83-theora.8", fmt.Sprintf(`
async initialize(){await fetch(%q)},
getWindowsWriteWarnings(){return []},
wrapWithSandboxArgv(command){
  const [,exe,pipe]=command.match(/^"([^"]+)" (.+)$/)
  return {argv:[exe,pipe]}
},
reset(){throw Object.assign(new Error(%q), {code:'acl_release_failed'})}`, url, releaseProblem))
	c := sandboxConsole(t)
	c.mode = "auto"
	c.sandboxOpen()
	c.sandboxSend("Run", testdir.CallReply("shell", "command", `curl.exe -sS --noproxy "*" `+url+"/run"))
	receive(t, launch, c.eventsCh, "sandbox launch")
	func() {
		for _, p := range []string{
			filepath.Join(c.home, "data", "sandbox-records"), filepath.Join(c.home, "archive"), filepath.Join(c.home, "config", "console-token"),
			filepath.Join(c.profile, ".theora"), filepath.Join(c.profile, ".theora", "secrets"), filepath.Join(c.profile, ".codex"), filepath.Join(c.profile, ".claude"),
		} {
			defer temporaryDACL(t, p, "D:P(D;;0x1;;;WD)(A;;FA;;;OW)(A;;FA;;;SY)")()
		}
		proceed <- struct{}{}
		receive(t, running, c.eventsCh, "shell command")
	}()
	proceed <- struct{}{}
	got := c.sandboxResult("Run")
	if !strings.Contains(got, "exit_code=0") || !strings.Contains(got, "completed") || strings.Contains(got, releaseProblem) {
		t.Fatal(got)
	}
	c.quit()
	next := startConsole(t, c.home, c.profile, "")
	checkSavedRelease(t, next, c.path)
}

func checkSavedRelease(t *testing.T, next *testConsole, path string) {
	t.Helper()
	var notice string
	var calls []json.RawMessage
	for _, item := range next.view(path).Items {
		calls = append(calls, item.Calls...)
		if item.Kind == "notice" && strings.Contains(item.Text, "세션 정리 실패") {
			notice = item.Text
		}
	}
	if !strings.Contains(notice, releaseProblem) || strings.Contains(notice, "    at ") || strings.Contains(notice, "exit status") {
		t.Fatalf("release notice: %q", notice)
	}
	var call struct {
		Exit *int `json:"exit_code"`
	}
	if len(calls) != 1 || json.Unmarshal(calls[0], &call) != nil || call.Exit == nil || *call.Exit != 0 {
		t.Fatalf("recorded commands: %s", calls)
	}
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
	func() {
		defer other.stop()
		defer denyPermissionChange(t, c.repo)()
		c.stop()
		next := startConsole(t, c.home, c.profile, "")
		defer next.stop()
		var health struct {
			Error  string `json:"cleanup_error"`
			Grants []struct {
				Path, Ticket string
				Tree         bool
			}
		}
		next.waitCleanup()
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
		console := startConsole(t, prior.home, prior.profile, "")
		console.waitCleanup()
		console.get("/api/health", &health)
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

func checkVolumeRoot(t *testing.T, c *sandboxChat, root, dir string) {
	t.Helper()
	before := grantSecurity(t, dir)
	c.sandboxSend("Root", testdir.CallReply("shell", "dir", root, "command", `mkdir new-work && echo hello > new-work\hello.txt`))
	const hint = "만들 새 폴더 자체를 작업 폴더(dir)로 지정"
	if got := c.sandboxResult("Root"); !strings.Contains(got, hint) {
		t.Fatal(got)
	}
	found := false
	for _, item := range c.view(c.path).Items {
		if item.Kind == "notice" && strings.Contains(item.Text, hint) {
			if len(item.Grants) > 0 {
				t.Fatal(item)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("missing root guidance")
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"single", "tree"} {
		if err := childCLI(t, c.home, c.profile, "", "grant-folder-dac", mode, root, grantFileID(t, dir), user.User.Sid.String()).Run(); err == nil {
			t.Fatal(mode)
		}
	}
	// The test-only drive letter is not visible to another logon session.
	// Request the same folder by the physical name available to both.
	c.sandboxSend("Create here", testdir.CallReply("shell", "dir", filepath.Join(dir, "new-work"), "command", "echo scope > hello.txt"))
	c.sandboxAnswer(c.sandboxPending(), "allow_once")
	if got := c.sandboxResult("Create here"); !strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	checkScopeFile(t, filepath.Join(dir, "new-work"), "hello.txt")
	if grantSecurity(t, dir) != before {
		t.Fatal("drive root changed")
	}
}

func checkBlockedChildren(t *testing.T) {
	t.Helper()
	c := sandboxConsole(t)
	locked, protected := filepath.Join(c.repo, "locked"), filepath.Join(c.repo, "protected")
	file, linked := filepath.Join(c.repo, "blocked.txt"), filepath.Join(c.repo, "linked.txt")
	outside := filepath.Join(testdir.New(t), "outside.txt")
	// Give the external name a different inheritable ACL. A native
	// propagation through the link on cleanup would change this file.
	defer temporaryDACL(t, filepath.Dir(outside), "D:PAIAR(A;OICI;FA;;;OW)(A;OICI;FA;;;SY)")()
	for _, name := range []string{filepath.Join(locked, "old"), filepath.Join(protected, "old"), file, outside, filepath.Join(c.repo, "sibling.txt")} {
		testdir.Write(t, name, "existing")
	}
	if err := os.Link(outside, linked); err != nil {
		t.Fatal(err)
	}
	defer denyPermissionChange(t, protected)()
	const noChange = "D:(A;;0x1301bf;;;OW)(A;;FA;;;SY)"
	restoreFile := sync.OnceFunc(temporaryDACL(t, file, noChange))
	defer restoreFile()
	restore := sync.OnceFunc(temporaryDACL(t, locked, noChange))
	defer restore()
	linkFolder(t, filepath.Join(c.repo, "outside-folder"), testdir.New(t))
	saved := grantSecurity(t, outside)
	c.mode = "auto"
	c.sandboxOpen()
	c.sandboxSend("Other files", testdir.CallReply("shell", "command", "echo scope > sibling.txt"))
	result := c.sandboxResult("Other files")
	if !strings.Contains(result, "exit_code=0") {
		t.Fatal(result)
	}
	checkScopeFile(t, c.repo, "sibling.txt")
	if grantSecurity(t, outside) != saved {
		t.Fatal("write grant reached hard link")
	}
	ticket := checkLimitNotice(t, c, result, locked)
	c.sandboxSend("Blocked", testdir.CallReply("shell", "command", `echo blocked > protected\blocked.txt`))
	if got := c.sandboxResult("Blocked"); strings.Contains(got, "샌드박스 쓰기 제한") || strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	approveRestored(t, c, ticket, locked, restore)
	c.sandboxSend("Retry immediately", testdir.CallReply("shell", "command", `echo scope > locked\old`))
	if got := c.sandboxResult("Retry immediately"); !strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	checkScopeFile(t, locked, "old")
	checkFileApproval(t, c, file, restoreFile)
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "full"}, 200)
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "auto"}, 200)
	c.sandboxSend("Background", testdir.CallReply("shell", "command", "echo scope", "background", true))
	if got := c.sandboxResult("Background"); !strings.Contains(got, "id=") || strings.Count(got, "샌드박스 쓰기 제한") != 1 {
		t.Fatal(got)
	}
	c.sandboxSend("Next", testdir.CallReply("shell", "command", "echo again"))
	if got := c.sandboxResult("Next"); strings.Contains(got, "샌드박스 쓰기 제한") {
		t.Fatal(got)
	}
	c.call("POST", c.path+"/archive", nil, 200)
	testdir.CheckGrants(t, []string{c.repo})
	if grantSecurity(t, outside) != saved {
		t.Fatal("cleanup reached hard link")
	}
}

func approveRestored(t *testing.T, c *sandboxChat, ticket, path string, restore func()) {
	t.Helper()
	// Regain access to the private test object without elevating. For
	// the directory, run the actual post-approval command as its owner
	// and check the OS result before submitting the console request.
	restore()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.IsDir() {
		user, err := windows.GetCurrentProcessToken().GetTokenUser()
		if err != nil {
			t.Fatal(err)
		}
		sid := user.User.Sid.String()
		before := grantSecurity(t, path)
		if out, err := childCLI(t, c.home, c.profile, "", "grant-folder-dac", "tree", path, grantFileID(t, path), sid).CombinedOutput(); err != nil {
			t.Fatalf("post-approval grant: %v %s", err, out)
		}
		checkAddedDAC(t, path, before, sid, "OICI")
	}
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(path), windows.WRITE_DAC|windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	c.call("POST", "/api/sandbox/grants/"+ticket, nil, 200)
}

func checkFileApproval(t *testing.T, c *sandboxChat, file string, restore func()) {
	t.Helper()
	var ticket string
	for _, item := range c.view(c.path).Items {
		for _, g := range item.Grants {
			if strings.EqualFold(g.Path, c.repo) && g.Tree {
				ticket = g.Ticket
			}
		}
	}
	if ticket == "" {
		t.Fatal("missing parent folder action")
	}
	approveRestored(t, c, ticket, file, restore)
	c.sandboxSend("Retry file", testdir.CallReply("shell", "command", "echo scope > blocked.txt"))
	if got := c.sandboxResult("Retry file"); !strings.Contains(got, "exit_code=0") || !strings.Contains(got, "하드 링크 파일") {
		t.Fatal(got)
	}
	checkScopeFile(t, c.repo, "blocked.txt")
	c.call("PUT", "/api/sandbox/settings", map[string]int{"idle_seconds": 1}, 200)
	waitBoxes(t, c.home, 0)
	testdir.CheckKeptRepo(t, c.repo)
	c.sandboxSend("After idle", testdir.CallReply("shell", "command", "echo scope > sibling.txt"))
	if got := c.sandboxResult("After idle"); !strings.Contains(got, "exit_code=0") || strings.Contains(got, "샌드박스 쓰기 제한") {
		t.Fatal(got)
	}
}

func checkLimitNotice(t *testing.T, c *sandboxChat, result, locked string) string {
	var ticket string
	t.Helper()
	const warning = "샌드박스 쓰기 제한"
	count := 0
	for _, item := range c.view(c.path).Items {
		if item.Kind != "notice" || !strings.Contains(item.Text, warning) {
			continue
		}
		count++
		for _, name := range []string{"locked", "protected", "blocked.txt", "linked.txt", "하드 링크 파일", "상속 차단", "재해석 지점", "outside-folder"} {
			if !strings.Contains(item.Text, name) || !strings.Contains(result, name) {
				t.Fatalf("missing %q: %s / %s", name, item.Text, result)
			}
		}
		byPath := map[string]string{}
		for _, grant := range item.Grants {
			if !grant.Tree {
				t.Fatal(item)
			}
			byPath[strings.ToLower(grant.Path)] = grant.Ticket
		}
		ticket = byPath[strings.ToLower(locked)]
		if len(item.Grants) != 2 || ticket == "" || byPath[strings.ToLower(c.repo)] == "" {
			t.Fatal(item)
		}
	}
	if count != 1 || strings.Count(result, warning) != 1 {
		t.Fatalf("%d notices: %s", count, result)
	}
	return ticket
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

// Build a real persistent grant under an abandoned workspace. Its denial
// must not strand a sibling that has no grants left.
func checkWorkspaceRevocation(t *testing.T) {
	t.Helper()
	home, profile := testdir.Home(t)
	c := sandboxConsole(t)
	parent := filepath.Join(home, "theora-work")
	good, bad := filepath.Join(parent, "ready"), filepath.Join(parent, "blocked")
	testdir.Write(t, filepath.Join(good, "old"), "old")
	if err := os.CopyFS(bad, os.DirFS(c.repo)); err != nil {
		t.Fatal(err)
	}
	c.repo, c.mode = bad, "auto"
	c.sandboxOpen()
	c.sandboxSend("Hold repo", testdir.CallReply("shell", "command", "echo held > held.txt"))
	if got := c.sandboxResult("Hold repo"); !strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	func() {
		defer denyPermissionChange(t, bad)()
		c.stop()
		testdir.CheckKeptRepo(t, bad)
		next := startConsole(t, home, profile, "")
		defer next.stop()
		next.waitCleanup()
		if _, err := os.Stat(good); !os.IsNotExist(err) {
			t.Fatal("sibling stranded", err)
		}
		if _, err := os.Stat(bad); err != nil {
			t.Fatal(err)
		}
	}()
	startConsole(t, home, profile, "").waitCleanup()
	if _, err := os.Stat(bad); !os.IsNotExist(err) {
		t.Fatal("retry left workspace", err)
	}
	testdir.CheckGrants(t, []string{home})
}
