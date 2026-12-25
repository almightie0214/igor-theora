package browser

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

// ErrOff is that the browser ended.
var ErrOff = lang.Errorf("브라우저가 꺼졌습니다")

// stall is how long one step may take without an answer from the browser.
const stall = 30 * time.Second

var errSilent = lang.Errorf("브라우저가 30초 동안 답하지 않았습니다")

// wire leads the browser over two pipes that nobody else holds. Each message ends with a zero byte.
type wire struct {
	out io.Writer
	// told gets every event in its order. The next one waits for it, so it calls nothing and only sends.
	told func(session, method string, params json.RawMessage)

	mu     sync.Mutex
	last   int
	waits  map[int]chan answer
	closed bool
}

type answer struct {
	Result json.RawMessage `json:"result"`
	Error  *failure        `json:"error"`
}

// failure is what the browser says of a command that it did not carry out.
type failure struct {
	Message string `json:"message"`
}

func (f *failure) Error() string { return f.Message }

// read takes what the browser says until it ends.
func (w *wire) read(in io.Reader) {
	from := bufio.NewReaderSize(in, 64<<10)
	for {
		line, err := from.ReadBytes(0)
		if err != nil {
			break
		}
		note("< %s", line)
		var m struct {
			ID      int             `json:"id"`
			Session string          `json:"sessionId"`
			Method  string          `json:"method"`
			Params  json.RawMessage `json:"params"`
			answer
		}
		if json.Unmarshal(bytes.TrimSuffix(line, []byte{0}), &m) != nil {
			continue
		}
		if m.Method != "" {
			w.told(m.Session, m.Method, m.Params)
			continue
		}
		w.mu.Lock()
		wait := w.waits[m.ID]
		delete(w.waits, m.ID)
		w.mu.Unlock()
		if wait != nil {
			wait <- m.answer
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	for _, wait := range w.waits {
		close(wait)
	}
	w.waits = nil
}

// send has the browser do something, and does not wait for what comes of it.
func (w *wire) send(session, method string, params any) {
	_, _ = w.write(session, method, params, nil)
}

func (w *wire) write(session, method string, params any, wait chan answer) (int, error) {
	if params == nil {
		params = struct{}{}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0, ErrOff
	}
	w.last++
	line, err := json.Marshal(struct {
		ID      int    `json:"id"`
		Session string `json:"sessionId,omitempty"`
		Method  string `json:"method"`
		Params  any    `json:"params"`
	}{w.last, session, method, params})
	if err != nil {
		return 0, err
	}
	if wait != nil {
		w.waits[w.last] = wait
	}
	note("> %s", line)
	if _, err := w.out.Write(append(line, 0)); err != nil {
		delete(w.waits, w.last)
		return 0, errors.Join(ErrOff, err)
	}
	return w.last, nil
}

// call has the browser do something and reads into result what it answers.
func (w *wire) call(ctx context.Context, session, method string, params, result any) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	ctx, cancel := context.WithTimeoutCause(ctx, stall, lang.List{errSilent, errors.New(method)})
	defer cancel()
	wait := make(chan answer, 1)
	id, err := w.write(session, method, params, wait)
	if err != nil {
		return err
	}
	defer time.AfterFunc(8*time.Second, func() { stuck(method) }).Stop()
	select {
	case a, ok := <-wait:
		if !ok {
			return ErrOff
		}
		if a.Error != nil {
			return a.Error
		}
		if result == nil {
			return nil
		}
		return json.Unmarshal(a.Result, result)
	case <-ctx.Done():
		w.mu.Lock()
		delete(w.waits, id)
		w.mu.Unlock()
		return context.Cause(ctx)
	}
}
