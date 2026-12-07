package conversation_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Words sent while the session prepares read as sent: there is no turn to choose a timing against.
func TestWordsWhilePreparing(t *testing.T) {
	c := setup(t)
	secrets, err := config.SecretsDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(secrets, 0700); err != nil {
		t.Fatal(err)
	}
	// sort answers only at the end of its input, so the session stays preparing.
	if err := os.WriteFile(filepath.Join(secrets, "mcp.json"), []byte(`{"servers":{"hang":{"command":["sort"]}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	record, err := c.engine.Create(c.ctx, c.repo, "", "auto", testModel, "시작", nil)
	if err != nil {
		t.Fatal(err)
	}
	c.id = record.ID
	c.send("끝나면", true)
	v := c.wait("preparing")
	var sent []int
	for _, it := range v.Sent {
		sent = append(sent, it.Seq)
	}
	if !slices.Equal(sent, []int{1, 2}) || len(v.Waiting) != 0 || v.Sent[0].Text != "시작" {
		t.Fatal(v.Sent, v.Waiting)
	}
}

// In auto mode a command the rules cannot judge runs in the sandbox without asking,
// and a path expanded at run time still cannot reach a secret. Other modes ask.
func TestSRTConversationShell(t *testing.T) {
	testdir.SRT(t)
	c := setup(t)
	// A locked read denial the sandbox account could otherwise read.
	key := filepath.Join(c.opts.Home, "config", "console-token")
	if err := os.MkdirAll(filepath.Dir(key), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, []byte("SECRET-VALUE"), 0600); err != nil {
		t.Fatal(err)
	}
	line, _ := json.Marshal(map[string]string{"command": `sh -c "cat ` + filepath.ToSlash(key) + `; echo boxed > made.txt"`})
	if runtime.GOOS == "windows" {
		line, _ = json.Marshal(map[string]string{"command": `cmd /c "type ` + key + ` & echo boxed> made.txt"`})
	}
	record, err := c.engine.Create(c.ctx, c.repo, "", "auto", testModel, "명령 실행", nil)
	if err != nil {
		t.Fatal(err)
	}
	c.id = record.ID
	c.req()
	c.reply(call("boxed", "shell", string(line)))
	req := c.req()
	checkOutput(t, req, "boxed", "샌드박스에서 실행: ")
	for _, item := range req.Items {
		if item.Kind == "function_call_output" && item.CallID == "boxed" && (strings.Contains(item.Output, "SECRET-VALUE") || !strings.HasPrefix(item.Output, "샌드박스에서 실행: ")) {
			t.Fatal(item.Output)
		}
	}
	if data, err := os.ReadFile(filepath.Join(c.repo, "made.txt")); err != nil || !strings.Contains(string(data), "boxed") {
		t.Fatalf("저장소에 쓰지 못함: %q %v", data, err)
	}
	if err := c.engine.SetMode(c.id, "default"); err != nil {
		t.Fatal(err)
	}
	c.reply(call("ask", "shell", string(line)))
	if p := c.wait("permission").Pending; p == nil || p.Reason == "" {
		t.Fatalf("%+v", p)
	}
}
