package speech

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

// SpeakerCommand runs this executable as the process that holds the speech model.
const SpeakerCommand = "voice-speaker"

const (
	speakerRest = 15 * time.Minute // without a sentence, until the memory is given back
	// speakerStall is how long the process may take for a sentence, and how long it may do nothing while it reads its model.
	speakerStall = time.Minute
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
	*child
	in, sound *os.File
	out       *bufio.Reader // of sound
	stalled   atomic.Bool
}

// runningLocked leaves the process ready for a sentence, under op.
func (s *Speaker) runningLocked() error {
	s.idle.Reset(speakerRest)
	if s.process != nil {
		select {
		case <-s.process.done: // it ended by itself, and another takes its place
			if err := s.stopLocked(); err != nil {
				return err
			}
		default:
			return nil
		}
	}
	input, in, err := os.Pipe()
	if err != nil {
		return err
	}
	sound, output, err := os.Pipe()
	if err != nil {
		return errors.Join(err, input.Close(), in.Close())
	}
	cmd := exec.Command(s.program, SpeakerCommand, s.root)
	cmd.Dir, cmd.Stdin, cmd.Stdout = filepath.Join(s.root, "bin"), input, output
	c, err := startChild(s.ctx, cmd, speakerStall)
	// Its end shows as the end of what it says, for which nobody else may hold it.
	if err := errors.Join(err, input.Close(), output.Close()); err != nil {
		return errors.Join(err, in.Close(), sound.Close())
	}
	s.process = &speakerProcess{child: c, in: in, sound: sound, out: bufio.NewReader(sound)}
	if _, err := s.process.answer(); err != nil {
		return errors.Join(err, s.stopLocked())
	}
	c.ready.Store(true)
	return nil
}

func (p *speakerProcess) ask(q sentence) ([]byte, error) {
	timer := time.AfterFunc(speakerStall, func() { p.stalled.Store(true); p.stop() })
	defer timer.Stop()
	if err := json.NewEncoder(p.in).Encode(q); err != nil {
		return nil, p.explain(err)
	}
	return p.answer()
}

func (p *speakerProcess) answer() ([]byte, error) {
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
	p.end()
	if p.stalled.Load() {
		return lang.Errorf("%d초 동안 응답이 없어 멈췄습니다", int(speakerStall.Seconds()))
	}
	if errors.Is(p.err, sandbox.ErrStalled) {
		return p.err
	}
	if words := strings.TrimSpace(p.tail.String()); words != "" {
		return errors.New(words)
	}
	return fmt.Errorf("%w (%w)", err, p.err)
}

// end waits a little for the process to end by itself, which tells more of why it does.
func (p *speakerProcess) end() {
	select {
	case <-p.done:
	case <-time.After(3 * time.Second):
		p.stop()
		<-p.done
	}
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
	p.end()
	_ = p.sound.Close()
	return p.cleanup
}
