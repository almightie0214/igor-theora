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

// stall is how long one step may take without an answer from the browser. One that is not loaded yet has as long as it takes, but may
// not do nothing at all for this long.
const stall = 30 * time.Second

var (
	errSilent = lang.Errorf("브라우저가 30초 동안 답하지 않았습니다")
	errStill  = lang.Errorf("브라우저가 30초 동안 아무것도 읽거나 쓰지 않아 껐습니다")
)

// wire leads the browser over two pipes that nobody else holds. Each message ends with a zero byte.
type wire struct {
	out io.Writer
	// told gets every event in its order. The next one waits for it, so it calls nothing and only sends.
	told func(session, method string, params json.RawMessage)
	// loaded is closed once the browser has a page. Before its first answer and that page it reads hundreds of megabytes of itself,
	// for minutes from a slow disk. Until then sandbox.StartManaged tells a slow one from one that is stuck.
	loaded chan struct{}

	mu    sync.Mutex
	last  int
	waits map[int]chan answer
	over  error // why nothing is answered any more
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

// read takes what the browser says until it ends. Those who wait for an answer then wait for end.
func (w *wire) read(in io.Reader) {
	from := bufio.NewReaderSize(in, 64<<10)
	for {
		line, err := from.ReadBytes(0)
		if err != nil {
			break
		}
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
	w.over = ErrOff
}

// end tells all who wait for an answer, and whoever asks for one later, why there is none.
func (w *wire) end(why error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.over = why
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
	if w.over != nil {
		return 0, w.over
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
	wait := make(chan answer, 1)
	id, err := w.write(session, method, params, wait)
	if err != nil {
		return err
	}
	var late <-chan time.Time
	for loaded := w.loaded; err == nil; {
		select {
		case a, ok := <-wait:
			if !ok {
				return w.over
			}
			if a.Error != nil {
				return a.Error
			}
			if result == nil {
				return nil
			}
			return json.Unmarshal(a.Result, result)
		case <-loaded:
			loaded, late = nil, time.After(stall)
		case <-late:
			err = lang.List{errSilent, errors.New(method)}
		case <-ctx.Done():
			err = context.Cause(ctx)
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.waits, id)
	return err
}
