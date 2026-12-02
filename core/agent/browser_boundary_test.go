package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
)

// Startup needs real bounded waits, but request timestamps need no advancing clock.
type browserBoundaryClock struct{ fixedClock }

func (*browserBoundaryClock) WithTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, d)
}

func TestBrowserBoundary(t *testing.T) {
	browser, err := findBrowser(os.Stat, gate.LookPath)
	if err != nil {
		t.Skipf("실제 브라우저 검사 생략: %v", err)
	}
	browserBoundaryHome(t)
	t.Logf("실제 브라우저: %s", browser)
	ctx := loopContext(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var connections atomic.Int64
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			connections.Add(1)
			conn.Close()
		}
	}()
	defer func() { listener.Close(); <-closed }()

	spec, _ := testSpec(t)
	spec.Clock = &browserBoundaryClock{}
	blocked := "http://" + listener.Addr().String() + "/forbidden"
	putSkillText(t, filepath.Join(spec.Worktree, "index.html"), browserBoundaryPage(blocked))
	state := &browserBoundaryRun{blocked: blocked}
	spec.Browser = &BrowserAccess{Root: filepath.Join(t.TempDir(), "browser"), Launch: state.launch}
	spec.Look = state.look
	spec.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
		return state.next(req)
	})
	result, err := Run(ctx, spec)
	if err != nil {
		t.Fatalf("step=%d profile=%s: %v; browser output: %s", state.step, state.profile, err, state.output.tail(2000))
	}
	if result.BrowserServed || state.launches != 1 || state.screenshots != 1 || state.step != 9 {
		t.Fatalf("run 검증 누락: served=%v launches=%d screenshots=%d step=%d", result.BrowserServed, state.launches, state.screenshots, state.step)
	}
	state.checkClosed(t, ctx)
	listener.Close()
	<-closed
	if got := connections.Load(); got != 0 {
		t.Fatalf("허용하지 않은 로컬 listener에 %d회 연결됨", got)
	}
}

func browserBoundaryHome(t *testing.T) {
	t.Helper()
	// Edge needs a consistent home/AppData set; TestMain replaces only home.
	home := t.TempDir()
	for key, value := range map[string]string{
		"HOME": home, "USERPROFILE": home,
		"LOCALAPPDATA": filepath.Join(home, "AppData", "Local"),
		"APPDATA":      filepath.Join(home, "AppData", "Roaming"),
	} {
		if err := os.MkdirAll(value, 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv(key, value)
	}
}

func (s *browserBoundaryRun) checkClosed(t *testing.T, ctx context.Context) {
	t.Helper()
	if s.profile == "" || s.devtools == "" {
		t.Fatal("프로필 또는 DevTools 주소를 관찰하지 못함")
	}
	if _, err := os.Stat(s.profile); !os.IsNotExist(err) {
		t.Fatalf("run 뒤 프로필이 남음: %s: %v", s.profile, err)
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", s.devtools)
	if err == nil {
		conn.Close()
		t.Fatal("run 뒤 DevTools 포트가 열려 있음")
	}
}

func browserBoundaryPage(blocked string) string {
	return `<!doctype html><html><head><title>Browser boundary</title></head><body>
<button id="change">Change</button><p id="result">Before click</p>
<script>
document.querySelector('#change').onclick = () => {
  document.querySelector('#result').innerText = 'After boundary click';
  console.log('boundary console marker');
  window.finished = fetch(` + jsonString(blocked) + `).then(() => 'unexpected success', () => 'blocked fetch settled');
};
</script></body></html>`
}

type browserBoundaryRun struct {
	output                             browserOutput
	step, launches, screenshots        int
	origin, blocked, profile, devtools string
}

func (s *browserBoundaryRun) launch(ctx context.Context, dir string, argv []string, out io.Writer) (BrowserProcess, error) {
	s.launches++
	for _, arg := range argv {
		if strings.HasPrefix(arg, "--user-data-dir=") {
			s.profile = strings.TrimPrefix(arg, "--user-data-dir=")
		}
	}
	if !filepath.IsAbs(s.profile) {
		return nil, fmt.Errorf("browser profile is not absolute: %s", s.profile)
	}
	return startBrowserProcess(ctx, dir, argv, io.MultiWriter(out, &s.output))
}

func (s *browserBoundaryRun) look(_ context.Context, req LookRequest) (string, codex.Image, error) {
	if req.Image == nil || req.Path != "" || req.URL != "" || req.Evidence != "" || req.Image.Mime != "image/png" {
		return "", codex.Image{}, fmt.Errorf("스크린샷 Look 입력 오류: %+v", req)
	}
	config, err := png.DecodeConfig(bytes.NewReader(req.Image.Data))
	if err != nil || config.Width != 1440 || config.Height != 900 {
		return "", codex.Image{}, fmt.Errorf("유효한 1440×900 PNG가 아님: %+v: %v", config, err)
	}
	s.screenshots++
	return "r1-1.png", *req.Image, nil
}

func (s *browserBoundaryRun) next(req codex.Request) (codex.Response, error) {
	s.step++
	if err := s.checkPrevious(req); err != nil {
		return codex.Response{}, err
	}
	actions := []string{
		`{"action":"serve"}`,
		`{"action":"open","url":` + jsonString(s.origin+"/") + `}`,
		`{"action":"click","selector":"#change"}`,
		`{"action":"text","selector":"#result"}`,
		`{"action":"eval","expression":"window.finished"}`,
		`{"action":"console"}`,
		`{"action":"network"}`,
		`{"action":"screenshot"}`,
	}
	if s.step == len(actions)+1 {
		return response(roleEnd("implementer")), nil
	}
	if s.step > len(actions) {
		return codex.Response{}, errors.New("예상 밖 boundary provider 요청")
	}
	item := call("browser", actions[s.step-1])
	item.CallID = fmt.Sprintf("boundary-%d", s.step)
	return response(item), nil
}

func (s *browserBoundaryRun) checkPrevious(req codex.Request) error {
	switch s.step {
	case 1:
		return nil
	case 2:
		return s.served(req)
	case 3:
		return s.opened(req)
	case 8:
		return s.network(req)
	case 9:
		return s.screenshotDelivered(req)
	}
	want := map[int]string{4: "ok", 5: "After boundary click", 6: "blocked fetch settled", 7: "boundary console marker"}
	return browserBoundaryContains(req, fmt.Sprintf("boundary-%d", s.step-1), want[s.step])
}

func (s *browserBoundaryRun) served(req codex.Request) error {
	out, err := browserBoundaryOutput(req.Items, "boundary-1")
	if err != nil {
		return err
	}
	_, body, _ := strings.Cut(out, "\nurl: ")
	_, body, _ = strings.Cut(body, "\n")
	var served struct {
		Origin string `json:"origin"`
	}
	if json.Unmarshal([]byte(body), &served) != nil || !strings.HasPrefix(served.Origin, "http://127.0.0.1:") || s.launches != 0 {
		return fmt.Errorf("정적 serve 응답 또는 지연 기동 오류: %s launches=%d", out, s.launches)
	}
	s.origin = served.Origin
	return nil
}

func (s *browserBoundaryRun) screenshotDelivered(req codex.Request) error {
	if err := browserBoundaryContains(req, "boundary-8", "r1-1.png"); err != nil {
		return err
	}
	found := false
	for _, item := range req.Items {
		found = found || len(item.Images) == 1 && item.Images[0].Mime == "image/png"
	}
	if !found || s.screenshots != 1 {
		return errors.New("스크린샷이 모델 요청의 look 이미지로 전달되지 않음")
	}
	return nil
}

func (s *browserBoundaryRun) opened(req codex.Request) error {
	if err := browserBoundaryContains(req, "boundary-2", `"status":200`); err != nil {
		return err
	}
	data, err := fileio.ReadFile(filepath.Join(s.profile, "DevToolsActivePort"))
	if err != nil {
		return err
	}
	port, _, _ := strings.Cut(string(data), "\n")
	s.devtools = "127.0.0.1:" + strings.TrimSpace(port)
	return nil
}

func (s *browserBoundaryRun) network(req codex.Request) error {
	out, err := browserBoundaryOutput(req.Items, "boundary-7")
	if err != nil {
		return err
	}
	for _, line := range strings.Split(out, "\n") {
		var entry struct{ URL, Failure string }
		if json.Unmarshal([]byte(line), &entry) == nil && entry.URL == s.blocked && entry.Failure != "" {
			return nil
		}
	}
	return fmt.Errorf("금지한 fetch의 network 실패 기록이 없음: %s", out)
}

func browserBoundaryOutput(items []codex.Item, id string) (string, error) {
	for _, item := range items {
		if item.Kind == "function_call_output" && item.CallID == id {
			if strings.Contains(item.Output, "tool_error:") || strings.Contains(item.Output, "tool_denied:") {
				return "", errors.New(item.Output)
			}
			return item.Output, nil
		}
	}
	return "", fmt.Errorf("도구 응답 누락: %s", id)
}

func browserBoundaryContains(req codex.Request, id, want string) error {
	out, err := browserBoundaryOutput(req.Items, id)
	if err != nil {
		return err
	}
	if !strings.Contains(out, want) {
		return fmt.Errorf("%s 응답에서 %q 누락: %s", id, want, out)
	}
	return nil
}
