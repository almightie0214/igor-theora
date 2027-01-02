package speech

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

// engineStall is for how long an engine that starts may do nothing.
const engineStall = 90 * time.Second

type runningProcess struct {
	*child
	in, out  *os.File
	language string
	fallback string
	stopping bool
	preview  *Preview // guarded by the engine operation lock, never held while waiting for a microphone
}

// Ready waits for the selected language to be in memory before the microphone opens.
func (e *Engine) Ready(ctx context.Context, cfg config.VoiceSettings, language lang.Language) error {
	e.op.Lock()
	defer e.op.Unlock()
	return e.readyLocked(ctx, cfg, language)
}

func (e *Engine) readyLocked(ctx context.Context, cfg config.VoiceSettings, language lang.Language) error {
	if err := errors.Join(ctx.Err(), e.ctx.Err()); err != nil {
		return err
	}
	s := e.Status(cfg, language)
	switch {
	case s.Installing:
		return lang.Errorf("음성 엔진 설치가 이미 진행 중입니다")
	case s.Previous:
		return lang.Errorf("음성 인식 설정에서 TinyASR로 바꾸세요.")
	case !s.Installed:
		return lang.Errorf("먼저 로컬 음성 엔진을 설치하세요")
	case s.LanguageMismatch:
		return lang.Errorf("음성 인식 언어를 한국어, 중국어, 일본어, 영어 중에서 고르거나 외부 서버를 연결하세요.")
	}
	code, fallback := localCode(s.EffectiveLanguage), ""
	if code == "auto" {
		fallback = languageHint("", language)
	}
	e.mu.Lock()
	p := e.process
	e.lastUse = time.Now()
	e.mu.Unlock()
	if p != nil && p.language == code && p.fallback == fallback {
		return nil
	}
	if err := e.stopLocked(); err != nil {
		return err
	}
	return e.startLocked(ctx, code, fallback)
}

func (e *Engine) startLocked(ctx context.Context, code, fallback string) error {
	e.mu.Lock()
	e.state.Starting, e.state.LastError = true, ""
	e.mu.Unlock()
	p, err := e.launch(ctx, code, fallback)
	e.mu.Lock()
	e.state.Starting, e.state.Running = false, err == nil
	if err != nil {
		err = lang.Errorf("음성 엔진을 시작하지 못했습니다: %s", err.Error())
		e.state.LastError = err.Error()
	} else {
		e.process = p
		go e.ended(p)
	}
	e.mu.Unlock()
	e.notify()
	return err
}

func (e *Engine) launch(ctx context.Context, code, fallback string) (*runningProcess, error) {
	input, in, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	out, output, err := os.Pipe()
	if err != nil {
		return nil, errors.Join(err, input.Close(), in.Close())
	}
	cmd := exec.Command(e.program, code, fallback)
	cmd.Dir, cmd.Stdin, cmd.Stdout = filepath.Join(e.root, "tinyasr"), input, output
	c, err := startChild(e.ctx, cmd, engineStall)
	// Close our copies now, otherwise a crash before the greeting cannot yield EOF.
	if err = errors.Join(err, input.Close(), output.Close()); err != nil {
		if c != nil {
			c.stop()
			<-c.done
		}
		return nil, errors.Join(err, in.Close(), out.Close())
	}
	stop := context.AfterFunc(ctx, c.stop)
	var greeting [4]byte
	_, err = io.ReadFull(out, greeting[:])
	stop()
	if err != nil || string(greeting[:]) != "ASR2" || ctx.Err() != nil {
		c.stop()
		<-c.done
		return nil, errors.Join(ctx.Err(), errors.New(c.said(c.err)), c.cleanup, in.Close(), out.Close())
	}
	c.ready.Store(true)
	return &runningProcess{child: c, in: in, out: out, language: code, fallback: fallback}, nil
}

// Transcribe sends only final recordings, never partial guesses that could answer a permission card.
func (e *Engine) Transcribe(ctx context.Context, cfg config.VoiceSettings, language lang.Language, wav []byte) (string, error) {
	pcm := recordedPCM(wav)
	if len(pcm) == 0 {
		return "", lang.Errorf("이 PC에서는 16kHz 모노 16비트 WAV 녹음만 인식할 수 있습니다.")
	}
	return e.recognize(ctx, cfg, language, localHint(cfg, language), pcm)
}

func localHint(cfg config.VoiceSettings, language lang.Language) string {
	if localCode(cfg.Language) == "auto" && strings.TrimSpace(cfg.WakeWord) == "" {
		return "테오라, テオラ, Theora"
	}
	return wakeHint(cfg, language)
}

// Test exercises the same pipes and decoder with half a second of silence and no vocabulary.
func (e *Engine) Test(ctx context.Context, cfg config.VoiceSettings, language lang.Language) error {
	_, err := e.recognize(ctx, cfg, language, "", make([]byte, 16000))
	return err
}

func (e *Engine) recognize(ctx context.Context, cfg config.VoiceSettings, language lang.Language, hint string, pcm []byte) (string, error) {
	e.op.Lock()
	defer e.op.Unlock()
	if err := e.readyLocked(ctx, cfg, language); err != nil {
		return "", err
	}
	e.mu.Lock()
	p := e.process
	e.mu.Unlock()
	if p == nil {
		return "", lang.Errorf("음성 변환에 실패했습니다")
	}
	stop := context.AfterFunc(ctx, p.stop)
	// A final request always takes priority, even if the socket has not closed yet.
	var text string
	err := p.endPreview()
	if err == nil {
		p.ready.Store(false)
		text, err = p.ask([]byte(hint), pcm)
	}
	p.ready.Store(true)
	stop()
	if err != nil {
		cleanup := e.stopLocked()
		return "", errors.Join(ctx.Err(), lang.Errorf("음성 엔진이 종료되었습니다: %s", p.said(err)), cleanup)
	}
	return strings.TrimSpace(text), ctx.Err()
}

// Length-prefixed messages in, one UTF-8 snapshot out (installer/recognize.rs).
func (p *runningProcess) ask(parts ...[]byte) (string, error) {
	le := binary.LittleEndian
	for _, data := range parts {
		if _, err := p.in.Write(le.AppendUint32(nil, uint32(len(data)))); err != nil {
			return "", err
		}
		if _, err := p.in.Write(data); err != nil {
			return "", err
		}
	}
	var size uint32
	if err := binary.Read(p.out, le, &size); err != nil {
		return "", err
	}
	if size > 4<<20 {
		return "", fmt.Errorf("invalid TinyASR response length: %d", size)
	}
	data := make([]byte, size)
	_, err := io.ReadFull(p.out, data)
	return string(data), err
}

// ended waits for the end of a process and takes note of it, with why unless somebody stopped it.
func (e *Engine) ended(p *runningProcess) {
	<-p.done
	e.mu.Lock()
	news := e.process == p
	if news {
		_ = p.in.Close()
		_ = p.out.Close()
		e.process = nil
		e.state.Running = false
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
	_ = p.in.Close()
	p.end()
	e.ended(p)
	return p.cleanup
}
