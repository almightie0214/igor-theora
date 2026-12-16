package main_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Windows can mark a protected list as auto-inherited after a tree
// update. Compare the permission entries themselves.
func permissionEntries(t *testing.T, path string) string {
	t.Helper()
	_, entries, ok := strings.Cut(grantSecurity(t, path), "(")
	if !ok {
		t.Fatalf("no permission entries on %s", path)
	}
	return entries
}

// The profile's secrets are denied per session, outside every kept write root.
// Only take away WRITE_DAC after the real worker has verified the denial.
func blockRelease(t *testing.T, path, before string) func() {
	t.Helper()
	if permissionEntries(t, path) == before {
		t.Fatalf("no session denial on %s", path)
	}
	return denyPermissionChange(t, path)
}

func checkReleaseRecovery(t *testing.T, path, before string) {
	t.Helper()
	// The next session's permission command recovers the dead holder.
	// Use another profile so it cannot request a new denial on this path.
	c := sandboxConsole(t)
	c.mode = "auto"
	c.sandboxOpen()
	c.sandboxSend("Recover", testdir.CallReply("shell", "command", "echo ready"))
	if out := c.sandboxResult("Recover"); !strings.Contains(out, "exit_code=0") {
		t.Fatal(out)
	}
	if got := permissionEntries(t, path); got != before {
		t.Fatalf("session denial left on %s: %s, want %s", path, got, before)
	}
}

func releaseReported(text, path string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(path)) && strings.Contains(text, "srt-win acl restore failed") &&
		strings.Contains(text, "WRITE_DAC") && !strings.Contains(text, "    at ") && !strings.Contains(text, "exit status")
}

func checkConversationRelease(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	c := sandboxConsole(t)
	path := filepath.Join(c.profile, ".theora", "secrets")
	before := permissionEntries(t, path)
	c.mode = "auto"
	c.sandboxOpen()
	c.sandboxSend("Run", testdir.CallReply("shell", "command", "echo completed"))
	if out := c.sandboxResult("Run"); !strings.Contains(out, "exit_code=0") || !strings.Contains(out, "completed") {
		t.Fatal(out)
	}
	func() {
		defer blockRelease(t, path, before)()
		c.call("PUT", c.path+"/mode", map[string]string{"mode": "full"}, 200)
	}()
	checkReleaseRecovery(t, path, before)
	var notice string
	var calls []json.RawMessage
	for _, item := range c.view(c.path).Items {
		calls = append(calls, item.Calls...)
		if item.Kind == "notice" && strings.Contains(item.Text, "세션 정리 실패") {
			notice = item.Text
		}
	}
	var call struct {
		Exit *int `json:"exit_code"`
	}
	if len(calls) != 1 || json.Unmarshal(calls[0], &call) != nil || call.Exit == nil || *call.Exit != 0 {
		t.Fatalf("recorded commands: %s", calls)
	}
	if !releaseReported(notice, path) {
		t.Fatalf("release notice for %s: %q", path, notice)
	}
}

func checkTaskRelease(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	repo := projectRepo(t)
	id := registerTask(t, home, profile, repo, "Publish the index", "The index is ready")
	path := filepath.Join(profile, ".theora", "secrets")
	before := permissionEntries(t, path)
	out := runWithBlockedRelease(t, home, profile, id, path, before)
	checkReleaseRecovery(t, path, before)
	c := startConsole(t, home, profile, "")
	var detail struct {
		Pieces    []struct{ Status string }
		Rounds    []struct{ Verdict struct{ Pass bool } }
		Decisions []struct{ Actor, Choice, Reason string }
	}
	c.get("/api/tasks/"+id, &detail)
	if len(detail.Pieces) != 1 || detail.Pieces[0].Status != "done" || len(detail.Rounds) != 1 || !detail.Rounds[0].Verdict.Pass {
		t.Fatalf("pieces %+v, rounds %+v\n%s", detail.Pieces, detail.Rounds, out)
	}
	if data, err := os.ReadFile(filepath.Join(repo, "index.txt")); err != nil || string(data) != "Contents" {
		t.Fatalf("landing: %s %v", data, err)
	}
	count := 0
	for _, d := range detail.Decisions {
		if d.Actor == "harness" && d.Choice == "샌드박스 권한 회수 실패" && releaseReported(d.Reason, path) && strings.Contains(out, d.Reason) {
			count++
		}
	}
	if count != 2 || strings.Count(out, "샌드박스 권한 회수 실패") != 2 {
		t.Fatalf("expected release failures for implementer and final review, got %d:\n%s", count, out)
	}
}

func runWithBlockedRelease(t *testing.T, home, profile, id, path, before string) string {
	t.Helper()
	model := make(chatProvider)
	plan := testdir.Reply(testdir.Call("spawn", "description", "Write the index"), testdir.Call("wait"))
	work := testdir.Reply(testdir.Call("write", "path", "index.txt", "content", "Contents"), testdir.Call("shell", "command", "echo completed"))
	answers := map[string]testdir.Answer{
		"planner": testdir.Steps(testdir.Fixed(plan), model.chatServe),
		"author":  testdir.Steps(testdir.Fixed(work), model.chatServe),
		"review":  testdir.Steps(testdir.Fixed(testdir.CallReply("read", "path", "index.txt")), model.chatServe),
	}
	cmd := childCLI(t, home, profile, testdir.ModelServer(t, testdir.ByModel(answers)), "run", id)
	var output bytes.Buffer
	activity := make(testdir.OutputActivity, 1)
	cmd.Stdout = io.MultiWriter(&output, activity)
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	runIO, waitTree := trackConsole(t, cmd.Process)
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	ctx, cancel := testdir.IdleContext(t.Context(), activity, 30*time.Second, runIO)
	defer cancel()
	request := func(role string) chatRequest {
		t.Helper()
		select {
		case q := <-model:
			if q.input.Model != role {
				t.Fatalf("expected %s, got %s", role, q.input.Model)
			}
			return q
		case err := <-exited:
			t.Fatalf("exit before %s: %v %s", role, err, &output)
		case <-ctx.Done():
			t.Fatal(context.Cause(ctx))
		}
		return chatRequest{}
	}
	author := request("author")
	if got := testdir.ToolOutput(author.input, ""); !strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	planner := func() chatRequest {
		defer blockRelease(t, path, before)()
		author.reply <- testdir.CallReply("report", "status", "done", "summary", "index complete")
		return request("planner")
	}()
	planner.reply <- testdir.CallReply("propose_done", "reason", "index ready")
	review := request("review")
	if got := testdir.ToolOutput(review.input, ""); !strings.Contains(got, "Contents") {
		t.Fatal(got)
	}
	defer blockRelease(t, path, before)()
	review.reply <- testdir.NoFindings()
	select {
	case err := <-exited:
		if err != nil {
			t.Fatalf("run: %v\n%s", err, &output)
		}
	case <-ctx.Done():
		t.Fatal(context.Cause(ctx))
	}
	waitTree()
	return output.String()
}
