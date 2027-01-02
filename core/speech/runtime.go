package speech

import (
	"context"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

// engineStall is for how long an engine that starts may do nothing.
const engineStall = 90 * time.Second

type runningProcess struct {
	*child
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
	cmd := exec.Command(filepath.Join(bin, serverName()), "--model", e.modelPath(model), "--vad", "--vad-model", filepath.Join(e.root, "models", vadName), "--vad-speech-pad-ms", "200", "--host", "127.0.0.1", "--port", strconv.Itoa(port), "--inference-path", "/v1/audio/transcriptions", "-l", language)
	cmd.Dir = bin
	cmd.Env = append(os.Environ(), "LD_LIBRARY_PATH="+bin)
	e.mu.Lock()
	e.state.Starting = true
	e.state.LastError = ""
	e.mu.Unlock()
	p := &runningProcess{model: model, language: language, port: port}
	if p.child, err = startChild(e.ctx, cmd, engineStall); err == nil {
		e.mu.Lock()
		e.process = p
		e.state.Port = port
		e.mu.Unlock()
		go e.ended(p)
		err = p.waitReady(ctx)
	}
	if err != nil {
		_ = e.stopLocked()
		err = lang.Errorf("음성 엔진을 시작하지 못했습니다: %s", p.said(err))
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

// waitReady waits until the engine answers, for as long as it reads its model.
func (p *runningProcess) waitReady(ctx context.Context) error {
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	client := http.Client{Timeout: time.Second}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-p.done:
			return p.err
		case <-tick.C:
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, runtimeURL(p.port)+"/health", nil)
			if err != nil {
				return err
			}
			resp, err := client.Do(req)
			if err == nil {
				resp.Body.Close()
				if resp.StatusCode >= 200 && resp.StatusCode < 300 {
					p.ready.Store(true)
					return nil
				}
			}
		}
	}
}

// ended waits for the end of a process and takes note of it, with why unless somebody stopped it.
func (e *Engine) ended(p *runningProcess) {
	<-p.done
	e.mu.Lock()
	news := e.process == p
	if news {
		e.process = nil
		e.state.Running = false
		e.state.Port = 0
		if !p.stopping {
			e.state.LastError = lang.Say("음성 엔진이 종료되었습니다: %s", p.said(p.err))
		}
	}
	e.mu.Unlock()
	if news {
		e.notify()
	}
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
	p.stop()
	e.ended(p)
	return p.cleanup
}
