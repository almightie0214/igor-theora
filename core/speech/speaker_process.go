package speech

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

// SpeakerCommand runs this executable as the process that holds the speech model.
const SpeakerCommand = "voice-speaker"

const (
	speakerRest  = 15 * time.Minute // without a sentence, until the memory is given back
	speakerStall = time.Minute      // without an answer, until the process is taken for stuck
)

// A sentence goes to the process as JSON. What comes back is an answer on a line, then the sound it tells the size of.
type sentence struct {
	Text     string `json:"text"`
	Language string `json:"language"`
	Voice    int    `json:"voice"`
	Half     bool   `json:"half"`
}
type answer struct {
	Bytes int    `json:"bytes"`
	Error string `json:"error"`
}

type speakerProcess struct {
	cmd     *exec.Cmd
	in      io.WriteCloser
	out     *bufio.Reader
	done    chan struct{}
	stalled atomic.Bool
	tail    outputTail
}

// runningLocked leaves the process ready for a sentence, under op.
func (s *Speaker) runningLocked() error {
	s.idle.Reset(speakerRest)
	if s.process != nil {
		select {
		case <-s.process.done: // it ended by itself, and another takes its place
		default:
			return nil
		}
	}
	p := &speakerProcess{cmd: exec.CommandContext(s.ctx, s.program, SpeakerCommand, s.root), done: make(chan struct{})}
	hideProcess(p.cmd)
	p.cmd.Dir = filepath.Join(s.root, "bin")
	p.cmd.Stderr = &p.tail
	var err error
	if p.in, err = p.cmd.StdinPipe(); err != nil {
		return err
	}
	out, err := p.cmd.StdoutPipe()
	if err != nil {
		return err
	}
	p.out = bufio.NewReader(out)
	if err := p.cmd.Start(); err != nil {
		return err
	}
	s.process = p
	go func() { _ = p.cmd.Wait(); close(p.done) }()
	if _, err := p.answer(); err != nil {
		return errors.Join(err, s.stopLocked())
	}
	return nil
}

func (p *speakerProcess) ask(q sentence) ([]byte, error) {
	if err := json.NewEncoder(p.in).Encode(q); err != nil {
		return nil, p.explain(err)
	}
	return p.answer()
}

func (p *speakerProcess) answer() ([]byte, error) {
	timer := time.AfterFunc(speakerStall, func() { p.stalled.Store(true); _ = p.cmd.Process.Kill() })
	defer timer.Stop()
	line, err := p.out.ReadBytes('\n')
	if err != nil {
		return nil, p.explain(err)
	}
	var a answer
	if err := json.Unmarshal(line, &a); err != nil {
		return nil, p.explain(err)
	}
	if a.Error != "" {
		return nil, errors.New(a.Error)
	}
	sound := make([]byte, a.Bytes)
	if _, err := io.ReadFull(p.out, sound); err != nil {
		return nil, p.explain(err)
	}
	return sound, nil
}

// explain says why the process stopped answering, in its own words if it left any.
func (p *speakerProcess) explain(err error) error {
	_ = p.cmd.Process.Kill()
	<-p.done
	if p.stalled.Load() {
		return lang.Errorf("%d초 동안 응답이 없어 멈췄습니다", int(speakerStall.Seconds()))
	}
	if words := strings.TrimSpace(p.tail.String()); words != "" {
		return errors.New(words)
	}
	return fmt.Errorf("%w (%s)", err, p.cmd.ProcessState)
}

// Stop ends the process, which gives its memory back.
func (s *Speaker) Stop() error { s.op.Lock(); defer s.op.Unlock(); return s.stopLocked() }

func (s *Speaker) stopLocked() error {
	p := s.process
	if p == nil {
		return nil
	}
	s.process = nil
	_ = p.in.Close() // the end of its input is the end of the process
	select {
	case <-p.done:
		return nil
	case <-time.After(3 * time.Second):
		err := p.cmd.Process.Kill()
		<-p.done
		return err
	}
}
