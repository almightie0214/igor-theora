package main_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// The job announces its output, then holds a connection open for its lifetime.
// This conversation starts one background job, which is exposed as job 1.
const previewJob = 1

// Closing the returned channel answers the preview, which then exits with code 3.
func hostBackground(t *testing.T) (*sandboxChat, int, chan struct{}) {
	t.Helper()
	ready, finish := make(chan string, 1), make(chan struct{})
	callback := testdir.Server(t, func(_ http.ResponseWriter, r *http.Request) {
		ready <- r.URL.Query().Get("pid")
		select {
		case <-r.Context().Done():
		case <-t.Context().Done():
		case <-finish:
		}
	})
	const start = "Start the preview"
	command := "node preview.cjs"
	if runtime.GOOS == "linux" {
		// Let the worker reap the preview process directly when its job stops.
		command = "exec " + command
	}
	c := sandboxConsole(t)
	c.mode = "full"
	testdir.Write(t, filepath.Join(c.repo, "preview.cjs"), fmt.Sprintf(`process.stdout.write("Preview ready\n", () => {
  require("node:http").get(%q + "?pid=" + process.pid, res => res.resume().on("end", () => { process.exitCode = 3 }));
});`, callback))
	c.sandboxOpen()
	c.sandboxSend(start, testdir.CallReply("shell", "command", command, "background", true))
	c.sandboxAnswer(c.sandboxPending(), "allow_once")
	got := c.sandboxResult(start)
	if line, _, _ := strings.Cut(got, "\n"); line != fmt.Sprintf("id=%d", previewJob) {
		t.Fatalf("starting preview: %s", got)
	}
	rawPID := receive(t, ready, c.eventsCh, "preview startup")
	pid, err := strconv.Atoi(rawPID)
	if err != nil || pid <= 0 {
		t.Fatalf("invalid preview PID %q", rawPID)
	}
	return c, pid, finish
}

// Behavior 54: asking for a running background job's progress returns its output.
func TestSRTSandboxBackgroundOutput(t *testing.T) {
	t.Parallel()
	for _, end := range []string{"exit", "stop", "full"} {
		t.Run(end, func(t *testing.T) {
			t.Parallel()
			testdir.SRT(t)
			checkRetiredPreview(t, end)
		})
	}
}

func checkRetiredPreview(t *testing.T, end string) {
	t.Helper()
	const question = "Show preview progress"
	// A sandbox on Linux has its own network namespace. Let the preview
	// observe the second command through the project, without any host socket.
	c := sandboxConsole(t)
	testdir.Write(t, filepath.Join(c.repo, "preview.cjs"), `const fs = require("node:fs")
console.log("Preview ready")
const timer = setInterval(() => {
 if (fs.existsSync("finish")) {
   clearInterval(timer)
   console.log("final line")
   console.error("build failed")
   process.exitCode = 7
 } else if (fs.existsSync("expanded")) process.stdout.write("New output\n", () => fs.writeFileSync("seen", ""))
},100)
`)
	c.sandboxOpen()
	c.sandboxSend("Start", testdir.CallReply("shell", "command", "node preview.cjs", "background", true))
	c.sandboxAnswer(c.sandboxPending(), "allow_once")
	if got := c.sandboxResult("Start"); !strings.HasPrefix(got, "id=1") {
		t.Fatal(got)
	}
	other := projectRepo(t)
	c.sandboxSend("Expand", testdir.CallReply("shell", "command", "echo scope > note.txt", "dir", other))
	pending := c.sandboxPending()
	if !strings.Contains(strings.ToLower(pending.Scope), strings.ToLower(other)) {
		t.Fatal(pending)
	}
	c.sandboxAnswer(pending, "allow_once")
	if out := c.sandboxResult("Expand"); !strings.Contains(out, "exit_code=0") {
		t.Fatal(out)
	}
	checkScopeFile(t, other, "note.txt")
	if j := previewGraphJob(c); !j.Retiring || len(j.Scope) != 1 || !strings.EqualFold(j.Scope[0], c.repo) {
		t.Fatalf("old sandbox: %+v", j)
	}
	testdir.Write(t, filepath.Join(c.repo, "expanded"), "yes")
	waitDirectory(t, c.repo, "new output of the preview", func() int {
		if _, err := os.Stat(filepath.Join(c.repo, "seen")); err != nil {
			return 1
		}
		return 0
	})
	c.sandboxSend(question, testdir.CallReply("shell_output", "id", previewJob))
	if got := c.sandboxResult(question); !strings.Contains(got, "Preview ready") || !strings.Contains(got, "New output") || !strings.Contains(got, "running") {
		t.Fatalf("preview output: %s", got)
	}
	left := 1 // the sandbox of the second command
	if end == "full" {
		left = 0
		c.call("PUT", c.path+"/mode", map[string]string{"mode": "full"}, 200)
	} else if end == "exit" {
		testdir.Write(t, filepath.Join(c.repo, "finish"), "yes")
	} else {
		c.call("POST", c.path+"/background/1/stop", nil, 200)
	}
	waitConsole(t, c.eventsCh, "old preview stopped", func() bool { return !previewGraphJob(c).EndedAt.IsZero() })
	waitBoxes(t, c.home, c.profile, left)
	if end == "exit" {
		checkFinalOutput(t, c)
	}
	if end == "full" {
		checkClosedResult(t, c)
	} else {
		c.call("POST", c.path+"/archive", nil, 200)
	}
	testdir.CheckGrants(t, []string{c.repo, other})
}

func previewGraphJob(c *sandboxChat) conversation.Job {
	c.t.Helper()
	var g agentGraph
	c.get(c.path+"/agents", &g)
	if len(g.Background) != 1 || !strings.Contains(g.Background[0].Command, "preview.cjs") {
		c.t.Fatalf("background commands: %+v", g.Background)
	}
	return g.Background[0]
}

func TestBackgroundExit(t *testing.T) {
	t.Parallel()
	c, _, finish := hostBackground(t)
	close(finish)
	waitConsole(t, c.eventsCh, "the end of the preview", func() bool { return !previewGraphJob(c).EndedAt.IsZero() })
	if j := previewGraphJob(c); j.Exit != 3 || j.Stopped != "" {
		t.Fatalf("ended preview: %+v", j)
	}
}

// Behavior 55: asking to stop a background job terminates the requested OS process.
func TestStopBackground(t *testing.T) {
	t.Parallel()
	for _, via := range []string{"model", "panel", "archive"} {
		t.Run(via, func(t *testing.T) {
			t.Parallel()
			const question = "Stop the preview"
			c, pid, _ := hostBackground(t)
			// The agent graph lists the job while it runs and after it stops.
			if j := previewGraphJob(c); !j.EndedAt.IsZero() || j.StartedAt.IsZero() {
				t.Fatalf("running preview: %+v", j)
			}
			if list := c.atWork(); !slices.ContainsFunc(list, func(w conversation.Work) bool {
				return w.Kind == "command" && strings.Contains(w.Line, "node preview.cjs")
			}) {
				t.Fatalf("work with a preview: %+v", list)
			}
			if via == "archive" {
				c.waitCleanup()
				c.call("POST", c.path+"/archive", nil, 200)
				waitProcessEnd(t, pid)
				return
			}
			if via == "panel" {
				c.call("POST", c.path+"/background/1/stop?run=stale", nil, 409)
				c.call("POST", c.path+"/background/1/stop", nil, 200)
			} else {
				c.sandboxSend(question, testdir.CallReply("shell_stop", "id", previewJob))
				if got := c.sandboxResult(question); strings.Contains(got, "error:") {
					t.Fatal(got)
				}
			}
			// Waiting for the result already read the end event, so check on each event.
			waitConsole(t, c.eventsCh, "stopped preview", func() bool { return !previewGraphJob(c).EndedAt.IsZero() })
			if j := previewGraphJob(c); j.Stopped == "" {
				t.Fatalf("stopped preview: %+v", j)
			}
			waitProcessEnd(t, pid)
		})
	}
}

func checkFinalOutput(t *testing.T, c *sandboxChat) {
	t.Helper()
	const word = "Read the last output"
	c.sendMessage(c.path, word)
	next := receive(c.t, c.provider, c.eventsCh, "automatic background result")
	var got string
	for _, item := range next.input.Items {
		if item.Role == "user" && strings.Contains(item.Text, "[background 1 완료") {
			got += item.Text
		}
	}
	if strings.Count(got, "final line") != 1 || !strings.Contains(got, "build failed") || !strings.Contains(got, "exit_code=7") || strings.Contains(got, "Preview ready") {
		c.t.Errorf("automatic result: %s", got)
	}
	next.reply <- testdir.Text("The command failed.")
	session := chatSession{testConsole: c.testConsole, events: c.eventsCh, path: c.path}
	session.chatFinish(word)
	c.sandboxSend("Recheck result", testdir.CallReply("shell_output", "id", previewJob))
	status := c.sandboxResult("Recheck result")
	if !strings.Contains(status, "exit_code=7") || strings.Contains(status, "build failed") || strings.Contains(status, "final line") || strings.Contains(status, "error:") {
		t.Fatal(status)
	}

}

func checkClosedResult(t *testing.T, c *sandboxChat) {
	t.Helper()
	if j := previewGraphJob(c); j.Stopped != "closed" {
		t.Fatalf("job after switch: %+v", j)
	}
	for _, word := range []string{"Read closed job", "Review closed status"} {
		c.sandboxSend(word, testdir.CallReply("shell_output", "id", previewJob))
		if got := c.sandboxResult(word); !strings.Contains(got, "stopped=closed") || strings.Contains(got, "error:") {
			t.Fatal(got)
		}
	}
}

// The parent exits immediately, but both inherited streams keep progressing.
func TestConversationChildOutput(t *testing.T) {
	t.Parallel()
	c := actionConsole(t, testdir.Fixed(riskScores(0.1, 0.1, 0.1)))
	c.mode = "full"
	testdir.Write(t, filepath.Join(c.repo, "launch.cjs"), `require("node:child_process").spawn(process.execPath,["writer.cjs",...process.argv.slice(2)],{stdio:"inherit",detached:process.platform==="win32",windowsHide:true}).unref()`)
	testdir.Write(t, filepath.Join(c.repo, "writer.cjs"), `let n=0
if(process.argv[2]==="quiet"){
 console.log("before-quiet")
 setTimeout(()=>console.log("too late"),3500)
}else {
const timer=setInterval(()=>{
 console.log("line-"+(++n))
 if(n===12){console.error("end-of-child");clearInterval(timer)}
},150)
}`)
	c.sandboxOpen()
	c.sandboxSend("Wait", testdir.CallReply("shell", "command", "node launch.cjs"))
	got := c.sandboxResult("Wait")
	if !strings.Contains(got, "exit_code=0") || !strings.Contains(got, "line-12") || !strings.Contains(got, "end-of-child") || strings.Contains(got, "출력을 쥔 자식") {
		t.Fatal(got)
	}
	c.sandboxSend("Quiet", testdir.CallReply("shell", "command", "node launch.cjs quiet"))
	got = c.sandboxResult("Quiet")
	if !strings.Contains(got, "exit_code=0") || !strings.Contains(got, "before-quiet") || !strings.Contains(got, "출력을 쥔 자식") || strings.Contains(got, "too late") {
		t.Fatal(got)
	}
}

// An idle conversation must not create a turn on completion. The next request
// carries a bounded excerpt; recall can retrieve the retained middle.
func TestChatBackgroundDelivery(t *testing.T) {
	t.Parallel()
	c := actionConsole(t, testdir.Fixed(riskScores(0.1, 0.1, 0.1)))
	c.mode = "full"
	testdir.Write(t, filepath.Join(c.repo, "preview.cjs"), `console.log("prefix"+"한".repeat(600)+"MIDDLE"+"글".repeat(600)+"suffix");process.exitCode=7;`)
	c.sandboxOpen()
	c.sandboxSend("Build", testdir.CallReply("shell", "command", "node preview.cjs", "background", true))
	if !strings.Contains(c.sandboxResult("Build"), "id=1") {
		t.Fatal("background start failed")
	}
	waitConsole(t, c.eventsCh, "background ended", func() bool { return !previewGraphJob(c).EndedAt.IsZero() })
	const word = "Check the build."
	c.sendMessage(c.path, word)
	next := receive(t, c.provider, c.eventsCh, "next user turn")
	var text string
	for _, item := range next.input.Items {
		if item.Role == "user" && strings.Contains(item.Text, "[background 1 완료") {
			text += item.Text
		}
	}
	if strings.Count(text, "prefix") != 1 || !strings.Contains(text, "exit_code=7") || !strings.Contains(text, "suffix") || strings.Contains(text, "MIDDLE") || strings.Contains(text, "�") {
		t.Fatalf("unexpected background excerpt %.120s", text)
	}
	_, ref, _ := strings.Cut(text, "recall(id=")
	var id int
	if _, err := fmt.Sscanf(ref, "%d", &id); err != nil {
		t.Fatalf("missing completion reference: %v", err)
	}
	next.reply <- testdir.CallReply("recall", "id", id)
	if got := c.sandboxResult(word); !strings.Contains(got, "MIDDLE") {
		t.Fatal("missing recalled output")
	}
}
