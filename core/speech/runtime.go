package speech

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

type outputTail struct {
	mu   sync.Mutex
	text []byte
}

func (t *outputTail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.text = append(t.text, b...)
	if len(t.text) > 8192 {
		t.text = append([]byte{}, t.text[len(t.text)-8192:]...)
	}
	return len(b), nil
}
func (t *outputTail) String() string { t.mu.Lock(); defer t.mu.Unlock(); return string(t.text) }

type runningProcess struct {
	cmd      *exec.Cmd
	done     chan struct{}
	tail     outputTail
	model    string
	language string
	port     int
	stopping bool
}

// Ready starts the selected managed model and waits for its HTTP health check.
func (e *Engine) Ready(ctx context.Context, cfg config.VoiceSettings, language lang.Language) (string, error) {
	e.op.Lock()
	defer e.op.Unlock()
	s := e.Status(cfg, language)
	if s.Installing {
		return "", lang.Errorf("음성 엔진 설치가 이미 진행 중입니다")
	}
	if !s.Installed {
		return "", lang.Errorf("먼저 로컬 음성 엔진을 설치하세요")
	}
	if s.LanguageMismatch {
		return "", lang.Errorf("현재 언어에 맞는 다국어 음성 모델로 바꾸세요")
	}
	model := s.Model
	if cfg.ManagedModel != "" {
		model = cfg.ManagedModel
	}
	if _, ok := modelByID(model); !ok || !regularFile(e.modelPath(model)) {
		return "", lang.Errorf("먼저 로컬 음성 엔진을 설치하세요")
	}
	e.mu.Lock()
	p := e.process
	e.lastUse = time.Now()
	e.mu.Unlock()
	if p != nil && p.model == model && p.language == s.EffectiveLanguage {
		return runtimeURL(p.port), nil
	}
	if err := e.stopLocked(); err != nil {
		return "", err
	}
	return e.startLocked(ctx, model, s.EffectiveLanguage)
}

func runtimeURL(port int) string { return "http://127.0.0.1:" + strconv.Itoa(port) }
func freePort() (int, error) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := l.Addr().(*net.TCPAddr).Port
	return port, l.Close()
}

func (e *Engine) startLocked(ctx context.Context, model, language string) (string, error) {
	if err := e.ctx.Err(); err != nil {
		return "", err
	}
	port, err := freePort()
	if err != nil {
		return "", err
	}
	bin := filepath.Join(e.root, "bin")
	cmd := exec.CommandContext(e.ctx, filepath.Join(bin, serverName()), "--model", e.modelPath(model), "--vad", "--vad-model", filepath.Join(e.root, "models", vadName), "--vad-speech-pad-ms", "200", "--host", "127.0.0.1", "--port", strconv.Itoa(port), "--inference-path", "/v1/audio/transcriptions", "-l", language)
	cmd.Dir = bin
	cmd.Env = append(os.Environ(), "LD_LIBRARY_PATH="+bin)
	hideProcess(cmd)
	p := &runningProcess{cmd: cmd, done: make(chan struct{}), model: model, language: language, port: port}
	cmd.Stderr = &p.tail
	cmd.Stdout = &p.tail
	e.mu.Lock()
	e.state.Starting = true
	e.state.LastError = ""
	e.mu.Unlock()
	if err = cmd.Start(); err == nil {
		e.mu.Lock()
		e.process = p
		e.state.Port = port
		e.mu.Unlock()
		go e.waitProcess(p)
		err = e.waitReady(ctx, p)
	}
	if err != nil {
		_ = e.stopLocked()
		err = lang.Errorf("음성 엔진을 시작하지 못했습니다: %s", fmt.Sprint(err)+"\n"+p.tail.String())
	}
	e.mu.Lock()
	e.state.Starting = false
	e.state.Running = err == nil
	if err != nil {
		e.state.LastError = err.Error()
	}
	e.mu.Unlock()
	e.notify()
	return runtimeURL(port), err
}

func (e *Engine) waitReady(ctx context.Context, p *runningProcess) error {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	client := http.Client{Timeout: time.Second}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-p.done:
			return errors.New(p.tail.String())
		case <-tick.C:
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, runtimeURL(p.port)+"/health", nil)
			if err != nil {
				return err
			}
			resp, err := client.Do(req)
			if err == nil {
				resp.Body.Close()
				if resp.StatusCode >= 200 && resp.StatusCode < 300 {
					return nil
				}
			}
		}
	}
}

func (e *Engine) waitProcess(p *runningProcess) {
	err := p.cmd.Wait()
	e.mu.Lock()
	if e.process == p {
		e.process = nil
		e.state.Running = false
		e.state.Port = 0
		if !p.stopping && err != nil {
			e.state.LastError = lang.Errorf("음성 엔진이 종료되었습니다: %s", err.Error()+"\n"+p.tail.String()).Error()
		}
	}
	close(p.done)
	e.mu.Unlock()
	e.notify()
}

// Stop releases the managed child process and waits for it to exit.
func (e *Engine) Stop() error { e.op.Lock(); defer e.op.Unlock(); return e.stopLocked() }
func (e *Engine) stopLocked() error {
	e.mu.Lock()
	p := e.process
	if p != nil {
		p.stopping = true
	}
	e.mu.Unlock()
	if p == nil {
		return nil
	}
	err := stopProcess(p.cmd)
	select {
	case <-p.done:
		return nil
	case <-time.After(3 * time.Second):
		if killErr := p.cmd.Process.Kill(); killErr != nil && !errors.Is(killErr, os.ErrProcessDone) {
			return errors.Join(err, killErr)
		}
		<-p.done
		return nil
	}
}
