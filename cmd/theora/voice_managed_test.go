package main_test

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestVoiceManagedEngine(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	archive := voiceServerArchive(t, profile)
	var mu sync.Mutex
	downloads := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if host, _, _ := net.SplitHostPort(r.Host); net.ParseIP(host).IsLoopback() {
			voiceForward(t, w, r)
			return
		}
		switch r.Host {
		case "github.com":
			http.Redirect(w, r, "https://release-assets.githubusercontent.com"+r.URL.Path, http.StatusFound)
			return
		case "huggingface.co":
			http.Redirect(w, r, "https://cdn-lfs.hf.co"+r.URL.Path, http.StatusFound)
			return
		case "release-assets.githubusercontent.com", "cdn-lfs.hf.co":
		default:
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		downloads[filepath.Base(r.URL.Path)]++
		mu.Unlock()
		if strings.HasSuffix(r.URL.Path, ".zip") || strings.HasSuffix(r.URL.Path, ".tar.gz") {
			w.Write(archive)
			return
		}
		w.Write([]byte("model fixture"))
	}))
	defer server.Close()
	c := voiceConsole(t, home, profile, server.URL, 4096, "large-v3-turbo-q5_0")
	var status map[string]any
	c.get("/api/voice/engine", &status)
	if status["mode"] != "none" || status["effective_language"] != "ko" {
		t.Fatalf("initial status: %+v", status)
	}
	c.call("POST", "/api/voice/ready", nil, 409)
	c.call("PUT", "/api/settings/console", map[string]any{"voice": map[string]string{"source": "invalid"}}, 400)
	c.call("POST", "/api/voice/engine/install", map[string]string{"accelerator": "cpu"}, 200)
	voiceInstalled(t, c, "large-v3-turbo-q5_0")
	c.call("POST", "/api/voice/ready", nil, 200)
	c.get("/api/voice/engine", &status)
	if status["running"] != true || status["mode"] != "managed" {
		t.Fatalf("ready: %+v", status)
	}
	port := int(status["port"].(float64))
	if got := string(c.call("POST", "/api/voice/transcribe", []byte("audio"), 200)); !strings.Contains(got, "managed speech") {
		t.Fatal(got)
	}
	c.call("POST", "/api/voice/test", nil, 200)
	c.call("PUT", "/api/settings/console", map[string]any{"voice": map[string]string{"language": "ja"}}, 200)
	if got := string(c.call("POST", "/api/voice/transcribe", []byte("audio"), 200)); !strings.Contains(got, "managed speech ja") {
		t.Fatal(got)
	}
	voicePortStopped(t, port)
	c.get("/api/voice/engine", &status)
	port = int(status["port"].(float64))
	c.quit()
	voicePortStopped(t, port)
	c = voiceConsole(t, home, profile, server.URL, 6144, "large-v3-turbo")
	voiceInstalled(t, c, "large-v3-turbo-q5_0")
	c.call("POST", "/api/voice/ready", nil, 200)
	c.get("/api/voice/engine", &status)
	port = int(status["port"].(float64))
	c.call("POST", "/api/voice/engine/stop", nil, 200)
	voicePortStopped(t, port)
	c.call("POST", "/api/voice/engine/start", nil, 200)
	c.call("POST", "/api/voice/engine/install", map[string]string{"model": "small.en", "accelerator": "cpu"}, 200)
	voiceInstalled(t, c, "small.en")
	c.get("/api/voice/engine", &status)
	if status["language_mismatch"] != true {
		t.Fatalf("missing mismatch: %+v", status)
	}
	c.call("POST", "/api/voice/ready", nil, 409)
	c.call("PUT", "/api/settings/console", map[string]any{"voice": map[string]string{"language": "en"}}, 200)
	c.call("POST", "/api/voice/ready", nil, 200)
	c.get("/api/voice/engine", &status)
	port = int(status["port"].(float64))
	mu.Lock()
	checkVoiceDownloads(t, downloads)
	mu.Unlock()
	c.call("DELETE", "/api/voice/engine", nil, 200)
	voicePortStopped(t, port)
	if _, err := os.Stat(filepath.Join(home, "voice")); !os.IsNotExist(err) {
		t.Fatalf("managed files remain: %v", err)
	}
	c.get("/api/voice/engine", &status)
	if status["installed"] != false || status["mode"] != "none" {
		t.Fatalf("uninstall: %+v", status)
	}
}

func checkVoiceDownloads(t *testing.T, downloads map[string]int) {
	t.Helper()
	speaker := 0
	for path, n := range downloads {
		if (strings.Contains(path, "whisper-bin") || strings.Contains(path, "silero")) && n != 1 {
			t.Errorf("re-downloaded %s %d times", path, n)
		}
		if strings.Contains(path, "sherpa-onnx") {
			speaker += n
		}
	}
	if speaker != 1 {
		t.Errorf("the first installation brings the voice that reads, once: %v", downloads)
	}
}
func voiceConsole(t *testing.T, home, profile, server string, memoryMiB int, recommended string) *testConsole {
	t.Helper()
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		return startConsole(t, home, profile, server)
	}
	testdir.Write(t, filepath.Join(profile, "nvidia-smi.cmd"), "@echo NVIDIA GPU, "+strconv.Itoa(memoryMiB)+"\r\n")
	c := startConsole(t, home, profile, server, "PATH="+profile+";"+os.Getenv("PATH"))
	var status map[string]any
	c.get("/api/voice/engine", &status)
	if status["vram_mb"] != float64(memoryMiB) || status["has_cuda"] != true || status["recommended_model"] != recommended {
		t.Fatalf("expected %s for %d MiB: %+v", recommended, memoryMiB, status)
	}
	return c
}

func voiceInstalled(t *testing.T, c *testConsole, model string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		var status map[string]any
		c.get("/api/voice/engine", &status)
		if status["installing"] != true {
			if status["installed"] != true || status["model"] != model || status["error"] != "" {
				t.Fatalf("install failed: %+v", status)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("managed install did not finish")
}

func voicePortStopped(t *testing.T, port int) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), time.Second)
	if err == nil {
		conn.Close()
		t.Fatal("managed server still accepts requests")
	}
}

func voiceForward(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	req := r.Clone(r.Context())
	req.RequestURI = ""
	req.URL.Scheme, req.URL.Host = "http", r.Host
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	defer resp.Body.Close()
	for key, values := range resp.Header {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}

func voiceServerArchive(t *testing.T, dir string) []byte {
	t.Helper()
	source := `package main
import("net/http";"os";"strings")
func main(){port,language:="",""; for i,a:=range os.Args {if i+1<len(os.Args){if a=="--port" {port=os.Args[i+1]};if a=="-l" {language=os.Args[i+1]}}}; http.HandleFunc("/",func(w http.ResponseWriter,r *http.Request){w.Header().Set("Content-Type","application/json");if strings.Contains(r.URL.Path,"transcriptions"){w.Write([]byte("{\"text\":\"managed speech "+language+"\"}"))}else{w.Write([]byte("{}"))}});http.ListenAndServe("127.0.0.1:"+port,nil)}
`
	src := filepath.Join(dir, "speech_fixture.go")
	if err := os.WriteFile(src, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	name := "whisper-server"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binary := filepath.Join(dir, name)
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", binary, src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build speech fixture: %v\n%s", err, out)
	}
	data, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	return voiceArchive(t, name, data)
}

func voiceArchive(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	if runtime.GOOS == "linux" {
		return voiceTarArchive(t, name, data)
	}
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	h := &zip.FileHeader{Name: "release/bin/" + name, Method: zip.Deflate}
	h.SetMode(0755)
	f, err := writer.CreateHeader(h)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func voiceTarArchive(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zipped := gzip.NewWriter(&buf)
	writer := tar.NewWriter(zipped)
	if err := writer.WriteHeader(&tar.Header{Name: "release/bin/" + name, Mode: 0755, Size: int64(len(data))}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zipped.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestVoiceManagedInstallCancellationAndArchiveSafety(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	started := make(chan struct{}, 1)
	var mu sync.Mutex
	response := "blocked"
	archive := voiceUnsafeArchive(t)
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
			if r.Host != "github.com" {
				t.Error("followed an insecure download redirect")
			}
			http.Redirect(w, r, "http://cdn.example.test/engine?token=private", http.StatusFound)
		case "archive":
			w.Write(archive)
		}
	}))
	defer server.Close()
	c := startConsole(t, home, profile, server.URL)
	install := map[string]string{"model": "small.en", "accelerator": "cpu"}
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
	if _, err := os.Stat(filepath.Join(home, "escaped.dll")); !os.IsNotExist(err) {
		t.Fatalf("archive escaped: %v", err)
	}
	c.call("DELETE", "/api/voice/engine", nil, 200)
}

func voiceUnsafeArchive(t *testing.T) []byte {
	t.Helper()
	if runtime.GOOS == "linux" {
		return voiceTarArchive(t, "../../../../escaped.so", []byte("bad"))
	}
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	f, err := writer.Create("../../escaped.dll")
	if err != nil {
		t.Fatal(err)
	}
	f.Write([]byte("bad"))
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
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
