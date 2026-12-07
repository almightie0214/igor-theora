package main_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	cli "github.com/almightie0214/igor-theora/cmd/theora"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/store"
)

func modelEndpoint(t *testing.T, finish <-chan struct{}) *http.Client {
	t.Helper()
	var attempt atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			fmt.Fprint(w, `{"data":[{"id":"chat","context_length":100000}]}`)
			return
		}
		if r.Method != "POST" || r.URL.Path != "/v1/responses" {
			t.Errorf("예상 밖의 요청 %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		switch attempt.Add(1) {
		case 1:
			fmt.Fprint(w, "data: "+`{"type":"response.output_text.delta","delta":"새 응답"}`+"\n\n")
			http.NewResponseController(w).Flush()
			select {
			case <-finish:
			case <-r.Context().Done():
				return
			}
			args := `{"base":"main","outcome":"적용","criteria":[{"text":"실행 로그에 결과가 남는다","verify":"review"}],"out_of_scope":["로그 회전"]}`
			item := map[string]string{"type": "function_call", "name": "task_add", "call_id": "add", "arguments": args}
			raw, _ := json.Marshal(map[string]any{"type": "response.output_item.done", "item": item})
			fmt.Fprintf(w, "data: %s\n\n", raw)
		case 2:
			fmt.Fprint(w, "data: "+`{"type":"response.output_item.done","item":{"type":"function_call","name":"verdict","call_id":"judge","arguments":"{\"missing\":[]}"}}`+"\n\n")
		default:
			fmt.Fprint(w, "data: "+`{"type":"response.output_item.done","item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"등록함"}]}}`+"\n\n")
		}
		fmt.Fprint(w, "data: "+`{"type":"response.completed"}`+"\n\n")
	}))
	t.Cleanup(server.Close)
	addr, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Transport: localTransport{addr}}
}

func newConversationServer(t *testing.T, model *http.Client) (*consoleTest, string, func()) {
	t.Helper()
	fixture := newTaskCLI(t)
	repo := filepath.Join(filepath.Dir(fixture.path), "repo")
	writeFile(t, filepath.Join(repo, "CLAUDE.md"), "Go 코드는 gofmt 뒤 go test ./...로 확인한다.")
	for _, args := range [][]string{{"add", "CLAUDE.md"}, {"-c", "user.name=Fixture", "-c", "user.email=test@localhost", "commit", "-m", "contract"}} {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(string(out), err)
		}
	}
	home := fixture.home
	const role = `[{"provider":"codex","model":"chat","effort":"low"}]`
	writeFile(t, filepath.Join(home, "config", "theora.json"), fmt.Sprintf(`{"roles":{"orchestrator":%[1]s,"implementer":%[1]s,"reviewer":%[1]s,"assistant":%[1]s}}`, role))
	writeFile(t, filepath.Join(os.Getenv("USERPROFILE"), ".theora", "secrets", "codex-auth.json"), `{"provider":"codex","api_key":"fixture"}`)
	exe := buildConversationCommands(t, home)
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	srv := httptest.NewUnstartedServer(nil)
	handler, _, stop, err := cli.ConsoleHandler(t.Context(), db, home, srv.Listener.Addr().String(), exe, model)
	if err != nil {
		t.Fatal(err)
	}
	srv.Config.Handler = handler
	srv.Start()
	shutdown := sync.OnceFunc(func() { stop(); srv.Close() })
	t.Cleanup(shutdown)
	return &consoleTest{t, db, srv.URL, home}, repo, shutdown
}

const taskFixture = `package main
import (
 "fmt"
 "net"
 "os"
 "time"
)
func main() {
 conn,err:=net.DialTimeout("tcp",os.Getenv("THEORA_TEST_TASK_LISTENER"),4*time.Second)
 if err!=nil{panic(err)}
 defer conn.Close()
 conn.SetDeadline(time.Now().Add(12*time.Second))
 fmt.Fprintln(os.Stdout,os.Args[1],os.Args[2])
 fmt.Fprintln(conn,"ready")
 var signal [1]byte
 if _,err=conn.Read(signal[:]);err==nil {
  fmt.Fprintln(os.Stderr,"after close",os.Getenv("THEORA_HOME"))
 }
}`

func buildConversationCommands(t *testing.T, home string) string {
	t.Helper()
	src := filepath.Join(home, "fixture.go")
	writeFile(t, src, taskFixture)
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	exe := filepath.Join(home, "theora"+suffix)
	for _, pair := range [][2]string{{exe, src}, {filepath.Join(home, "theora-worker"+suffix), "./cmd/theora-worker"}} {
		cmd := exec.CommandContext(t.Context(), "go", "build", "-o", pair[0], pair[1])
		cmd.Dir = "../.."
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("테스트 실행 파일 빌드: %s %v", out, err)
		}
	}
	return exe
}

func expectDelta(t *testing.T, r *bufio.Reader, text string, restart bool) {
	t.Helper()
	for {
		fields := map[string]string{}
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			if line == "\n" {
				break
			}
			k, v, _ := strings.Cut(strings.TrimSuffix(line, "\n"), ": ")
			fields[k] = v
		}
		if fields["event"] != "delta" {
			continue
		}
		var d struct {
			Conversation, Text string
			Restart            bool
		}
		if _, ok := fields["id"]; ok {
			t.Fatal("흘림 사건에 id가 있음", fields)
		}
		if err := json.Unmarshal([]byte(fields["data"]), &d); err != nil {
			t.Fatal(err)
		}
		if d.Conversation != "C-1" || d.Text != text || d.Restart != restart {
			t.Fatal(d)
		}
		return
	}
}

func TestConversationDeltaAndDetachedRun(t *testing.T) {
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	t.Setenv("THEORA_TEST_TASK_LISTENER", listener.Addr().String())
	finish := make(chan struct{})
	release := sync.OnceFunc(func() { close(finish) })
	defer release()
	c, repo, shutdown := newConversationServer(t, modelEndpoint(t, finish))
	resp := c.request("GET", "/api/events", "", "", nil)
	defer resp.Body.Close()
	r := bufio.NewReader(resp.Body)
	if f := readFrame(t, r); f.Kind != "ready" {
		t.Fatal(f)
	}
	data, _ := json.Marshal(map[string]string{"repo": repo, "text": "실행"})
	c.check("POST", "/api/conversations", string(data), "", nil, 200)
	expectDelta(t, r, "새 응답", false)
	const path = "/api/conversations/C-1"
	var view conversation.View
	c.getJSON(path, &view)
	if view.Stream != "새 응답" {
		t.Fatalf("현재 흘림 %q", view.Stream)
	}
	c.checkDurableReplay()
	release()
	for f := readFrame(t, r); f.Kind != "permission"; f = readFrame(t, r) {
	}
	c.getJSON(path, &view)
	if view.Pending == nil || view.Pending.Tool != "task_add" {
		t.Fatal(view.Pending)
	}
	var entries []conversation.ListEntry
	c.getJSON("/api/conversations", &entries)
	if len(entries) != 1 || entries[0].Status != "permission" || entries[0].PermissionID != view.Pending.ID || !strings.Contains(entries[0].PermissionSummary, "적용") {
		t.Fatal(entries)
	}
	log := filepath.Join(c.home, "data", "run-logs", "T-1.log")
	writeFile(t, log, "prior\n")
	c.check("POST", path+"/permissions/"+view.Pending.ID, `{"decision":"allow_once"}`, "", nil, 200)
	verifyDetached(t, listener, func() { resp.Body.Close(); shutdown() }, log, c.home)
}

func (c *consoleTest) checkDurableReplay() {
	c.t.Helper()
	replay := c.request("GET", "/api/events?after=0", "", "", nil)
	defer replay.Body.Close()
	r := bufio.NewReader(replay.Body)
	var count int
	for f := readFrame(c.t, r); f.Kind != "ready"; f = readFrame(c.t, r) {
		if f.Kind == "delta" || f.ID == 0 {
			c.t.Fatal("다시 전송한 비저장 사건", f)
		}
		count++
	}
	if count == 0 {
		c.t.Fatal("다시 전송한 대화 사건이 없음")
	}
}

func verifyDetached(t *testing.T, listener *net.TCPListener, shutdown func(), log, home string) {
	t.Helper()
	listener.SetDeadline(time.Now().Add(6 * time.Second))
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(6 * time.Second))
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if line != "ready\n" {
		t.Fatal(line)
	}
	shutdown()
	if _, err = io.WriteString(conn, "x"); err != nil {
		t.Fatal(err)
	}
	// The fixture closes its connection after writing the detached log.
	if _, err := io.Copy(io.Discard, conn); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(log)
	if err != nil || string(body) != "prior\nrun T-1\nafter close "+home+"\n" {
		t.Fatalf("실행 로그 %q %v", body, err)
	}
}
