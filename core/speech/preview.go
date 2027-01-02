package speech

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Preview belongs to one recording. A competing recording can still get a final
// transcript but must never see or extend the first microphone's partial words.
type Preview struct {
	engine  *Engine
	process *runningProcess
}

// Preview begins a live session on the same model used for the final pass.
func (e *Engine) Preview(ctx context.Context, cfg config.VoiceSettings, language lang.Language) (*Preview, error) {
	e.op.Lock()
	defer e.op.Unlock()
	if err := e.readyLocked(ctx, cfg, language); err != nil {
		return nil, err
	}
	e.mu.Lock()
	p := e.process
	e.mu.Unlock()
	if p == nil || p.preview != nil {
		return nil, io.ErrClosedPipe
	}
	v := &Preview{engine: e, process: p}
	p.preview = v
	// An empty recording opens a session; inside it only PCM blocks are sent.
	if _, err := v.exchange([]byte(localHint(cfg, language)), nil); err != nil {
		return nil, err
	}
	return v, nil
}

// Push returns the whole current hypothesis, not an addition to the last one.
func (v *Preview) Push(pcm []byte) (string, error) {
	e := v.engine
	e.op.Lock()
	defer e.op.Unlock()
	if !v.current() || len(pcm) == 0 {
		return "", io.ErrClosedPipe
	}
	return v.exchange(pcm)
}

func (v *Preview) current() bool {
	e := v.engine
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.process == v.process && v.process.preview == v
}

func (v *Preview) exchange(parts ...[]byte) (string, error) {
	p := v.process
	p.ready.Store(false)
	text, err := p.ask(parts...)
	p.ready.Store(true)
	if err != nil {
		return "", errors.Join(err, v.engine.stopLocked())
	}
	v.engine.lastUse = time.Now()
	return strings.TrimSpace(text), nil
}

// Close discards the hypothesis. Silence, a cancellation and a dropped connection
// cannot turn tentative words into a message or permission decision.
func (v *Preview) Close() error {
	e := v.engine
	e.op.Lock()
	defer e.op.Unlock()
	if !v.current() {
		return nil
	}
	if err := v.process.endPreview(); err != nil {
		return errors.Join(err, e.stopLocked())
	}
	return nil
}

func (p *runningProcess) endPreview() error {
	if p.preview == nil {
		return nil
	}
	p.preview = nil
	p.ready.Store(false)
	_, err := p.ask(nil)
	p.ready.Store(true)
	return err
}
