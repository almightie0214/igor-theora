package main_test

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/testdir"
	"github.com/coder/websocket"
)

// The installed helper is an OS boundary. Echo its language, hint and sample count
// to check the whole path from console settings to the final transcription.
var buildRecognizer = sync.OnceValue(func() error {
	if err := prepareBinaries(); err != nil {
		return err
	}
	const program = `package main
import ("encoding/binary"; "fmt"; "io"; "os")
func main(){
 if os.Args[1]=="check" { if _,err:=os.Stat("en-ru-uk.tzf");err!=nil{panic(err)};return }
 fmt.Print("ASR2")
 send:=func(s string){binary.Write(os.Stdout,binary.LittleEndian,uint32(len(s)));fmt.Print(s)}
 for { var n uint32; if binary.Read(os.Stdin,binary.LittleEndian,&n)!=nil{return};hint:=make([]byte,n);io.ReadFull(os.Stdin,hint)
 binary.Read(os.Stdin,binary.LittleEndian,&n);io.CopyN(io.Discard,os.Stdin,int64(n))
 if n==0 {
  send(""); var total uint32
  for {if binary.Read(os.Stdin,binary.LittleEndian,&n)!=nil{return};if n==0{send("");break};io.CopyN(io.Discard,os.Stdin,int64(n));total+=n/2;send(fmt.Sprintf("%s %d",hint,total))}
 } else { send(fmt.Sprintf("%s %s %d",os.Args[1],hint,n/2)) }
 }
}`
	source := filepath.Join(fixtureDir, "asr.go")
	if err := os.WriteFile(source, []byte(program), 0600); err != nil {
		return err
	}
	return exec.Command("go", "build", "-o", binaryPath("theora-asr"), source).Run()
})

func TestVoiceManagedEngine(t *testing.T) {
	t.Parallel()
	if err := buildRecognizer(); err != nil {
		t.Fatal(err)
	}
	home, profile := testdir.Home(t)
	old := filepath.Join(home, "voice", "models", "ggml-large-v3-turbo.bin")
	testdir.Write(t, old, "old model")
	testdir.Write(t, filepath.Join(home, "voice", "install.json"), `{"version":"b5907","model":"large-v3-turbo"}`)
	var mu sync.Mutex
	downloads := map[string]int{}
	sizes := map[string]int{"ko.tzf.gz": 42241406, "zh.tzf.gz": 49852403, "en-ru-uk.tzf.gz": 38257705, "ja.tzf.gz": 43302166, "tinylid.bin.gz": 4443098, "silero_vad.onnx.gz": 2204103}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "huggingface.co" {
			http.Redirect(w, r, "https://cdn-lfs.hf.co"+r.URL.Path, 302)
			return
		}
		name := filepath.Base(r.URL.Path)
		mu.Lock()
		downloads[name]++
		mu.Unlock()
		if size, ok := sizes[name]; ok {
			z, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
			_, _ = io.CopyN(z, bytes.NewReader(make([]byte, size)), int64(size))
			_ = z.Close()
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	c := startConsole(t, home, profile, server.URL)
	var status map[string]any
	c.get("/api/voice/engine", &status)
	if status["previous"] != true || status["mode"] != "none" {
		t.Fatal(status)
	}
	c.call("POST", "/api/voice/ready", nil, 409)
	c.call("PUT", "/api/settings/console", map[string]any{"voice": map[string]string{"source": "invalid"}}, 400)
	c.call("POST", "/api/voice/engine/install", nil, 200)
	voiceInstalled(t, c)
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("old installation: %v", err)
	}
	c.call("POST", "/api/voice/ready", nil, 200)
	c.get("/api/voice/engine", &status)
	if status["running"] != true || status["mode"] != "managed" {
		t.Fatal(status)
	}
	c.call("POST", "/api/voice/transcribe", []byte("not PCM"), 502)
	c.call("POST", "/api/voice/test", nil, 200)
	checkPreview(t, c)
	checkRecognition(t, c)
	c.quit()
	c = startConsole(t, home, profile, server.URL)
	voiceInstalled(t, c)
	c.call("POST", "/api/voice/engine/start", nil, 200)
	c.call("POST", "/api/voice/engine/stop", nil, 200)
	c.get("/api/voice/engine", &status)
	if status["running"] != false {
		t.Fatal(status)
	}
	c.call("DELETE", "/api/voice/engine", nil, 200)
	if _, err := os.Stat(filepath.Join(home, "voice")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	c.get("/api/voice/engine", &status)
	if status["installed"] != false || status["mode"] != "none" {
		t.Fatal(status)
	}
	mu.Lock()
	defer mu.Unlock()
	for name := range sizes {
		if downloads[name] != 1 {
			t.Errorf("downloads: %v", downloads)
		}
	}
}

func checkPreview(t *testing.T, c *testConsole) {
	t.Helper()
	url := "ws" + strings.TrimPrefix(c.base, "http") + "/api/voice/preview"
	dial := func(origin string) (*websocket.Conn, *http.Response, error) {
		return websocket.Dial(t.Context(), url, &websocket.DialOptions{HTTPClient: c.client, HTTPHeader: http.Header{"Origin": {origin}}})
	}
	if _, resp, err := dial("https://elsewhere.invalid"); err == nil || resp == nil || resp.StatusCode != 403 {
		t.Fatal("accepted a different origin")
	}
	ws, _, err := dial(c.base)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	for _, want := range []string{"테오라, Theora 2560", "테오라, Theora 5120"} {
		if err := ws.Write(t.Context(), websocket.MessageBinary, make([]byte, 5120)); err != nil {
			t.Fatal(err)
		}
		kind, data, err := ws.Read(t.Context())
		if err != nil || kind != websocket.MessageText || string(data) != want {
			t.Fatalf("preview: %q, %v", data, err)
		}
	}
	// Even if the socket is still open, a complete recording takes priority.
	c.call("POST", "/api/voice/test", nil, 200)
	_ = ws.Write(t.Context(), websocket.MessageBinary, make([]byte, 5120))
	if _, data, err := ws.Read(t.Context()); err == nil {
		t.Fatalf("stale preview: %q", data)
	}
}

func checkRecognition(t *testing.T, c *testConsole) {
	t.Helper()
	var wav bytes.Buffer
	wav.WriteString("RIFF")
	_ = binary.Write(&wav, binary.LittleEndian, uint32(36+16000))
	wav.WriteString("WAVEfmt ")
	_ = binary.Write(&wav, binary.LittleEndian, []uint32{16, 65537, 16000, 32000, 16<<16 | 2})
	wav.WriteString("data")
	_ = binary.Write(&wav, binary.LittleEndian, uint32(16000))
	wav.Write(make([]byte, 16000))
	for _, tc := range []struct{ code, word, want string }{{"ko-KR", "", "ko 테오라, Theora"}, {"ja", "", "ja テオラ, Theora"}, {"zh_TW", "", "zh-Hant Theora"}, {"en", "Hello", "en Hello"}, {"auto", "Hi", "auto Hi"}} {
		c.call("PUT", "/api/settings/console", map[string]any{"voice": map[string]string{"language": tc.code, "wake_word": tc.word}}, 200)
		if got := string(c.call("POST", "/api/voice/transcribe", wav.Bytes(), 200)); !strings.Contains(got, tc.want+" 8000") {
			t.Fatal(got)
		}
	}
}

func voiceInstalled(t *testing.T, c *testConsole) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		var s struct {
			Installing, Installed bool
			Error                 string
		}
		c.get("/api/voice/engine", &s)
		if !s.Installing {
			if !s.Installed || s.Error != "" {
				t.Fatalf("install: %+v", s)
			}
			return
		}
	}
	t.Fatal("managed install did not finish")
}
func TestVoiceManagedInstallCancellationAndArchiveSafety(t *testing.T) {
	t.Parallel()
	if err := buildRecognizer(); err != nil {
		t.Fatal(err)
	}
	home, profile := testdir.Home(t)
	old := filepath.Join(home, "voice", "models", "ggml-large-v3-turbo.bin")
	testdir.Write(t, old, "old model")
	started := make(chan struct{}, 1)
	var mu sync.Mutex
	response := "blocked"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		mode := response
		mu.Unlock()
		switch mode {
		case "blocked":
			select {
			case started <- struct{}{}:
			default:
			}
			<-r.Context().Done()
		case "redirect":
			if r.Host != "huggingface.co" {
				t.Error("followed an insecure download redirect")
			}
			http.Redirect(w, r, "http://cdn.example.test/engine?token=private", http.StatusFound)
		case "archive":
			w.Write([]byte("bad gzip"))
		}
	}))
	defer server.Close()
	c := startConsole(t, home, profile, server.URL)
	install := map[string]string{}
	c.call("PUT", "/api/settings/console", map[string]any{"voice": map[string]string{"speaker": "device"}}, 200)
	c.call("POST", "/api/voice/engine/install", install, 200)
	select {
	case <-started:
	case <-time.After(15 * time.Second):
		t.Fatal("download did not start")
	}
	c.call("POST", "/api/voice/engine/install", install, 409)
	c.call("POST", "/api/voice/engine/cancel", nil, 200)
	voiceNoInstallTemp(t, home)
	for _, mode := range []string{"redirect", "archive"} {
		mu.Lock()
		response = mode
		mu.Unlock()
		c.call("POST", "/api/voice/engine/install", install, 200)
		deadline := time.Now().Add(15 * time.Second)
		for {
			var status struct {
				Installing, Installed bool
				Error                 string
			}
			c.get("/api/voice/engine", &status)
			if !status.Installing {
				if status.Installed || status.Error == "" {
					t.Fatalf("unsafe %s accepted: %+v", mode, status)
				}
				if mode == "redirect" && (!strings.Contains(status.Error, "HTTPS") || strings.Contains(status.Error, "private")) {
					t.Fatal(status.Error)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("unsafe install did not finish")
			}
			time.Sleep(20 * time.Millisecond)
		}
		voiceNoInstallTemp(t, home)
	}
	if b, err := os.ReadFile(old); err != nil || string(b) != "old model" {
		t.Fatalf("lost previous model: %v", err)
	}
	c.call("DELETE", "/api/voice/engine", nil, 200)
}
func voiceNoInstallTemp(t *testing.T, home string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(home, "voice", "tmp"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("temporary downloads remain: %v", entries)
	}
}
