package desktop

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

// wayland talks to the desktop in its own language. No library of Go does without the C one for that.
type wayland struct {
	conn    *net.UnixConn
	mu      sync.Mutex
	last    uint32
	hears   map[uint32]func(op uint16, body words, file func() int)
	globals map[string][2]uint32 // by interface its name and version
	err     error
}

const wlDisplay, wlRegistry = 1, 2

// words are what a message says.
type words []byte

func (w *words) number() uint32 {
	if len(*w) < 4 {
		return 0
	}
	n := binary.LittleEndian.Uint32(*w)
	*w = (*w)[4:]
	return n
}

func (w *words) text() string {
	size := int(w.number())
	padded := (size + 3) &^ 3
	if size == 0 || padded > len(*w) {
		return ""
	}
	s := string((*w)[:size-1])
	*w = (*w)[padded:]
	return s
}

func openWayland() (*wayland, error) {
	path := os.Getenv("WAYLAND_DISPLAY")
	if !filepath.IsAbs(path) {
		path = filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), path)
	}
	conn, err := net.DialUnix("unix", nil, &net.UnixAddr{Net: "unix", Name: path})
	if err != nil {
		return nil, lang.Errorf("Wayland 화면에 연결하지 못함: %w", err)
	}
	w := &wayland{conn: conn, last: wlRegistry, hears: map[uint32]func(uint16, words, func() int){}, globals: map[string][2]uint32{}}
	w.hears[wlDisplay] = func(op uint16, body words, _ func() int) {
		if op == 0 { // It ends the connection after that.
			body.number()
			body.number()
			w.err = errors.New(body.text())
		}
	}
	w.hears[wlRegistry] = func(op uint16, body words, _ func() int) {
		if op == 0 {
			name := body.number()
			kind := body.text()
			w.globals[kind] = [2]uint32{name, body.number()}
		}
	}
	go w.listen()
	if err := errors.Join(w.say(wlDisplay, 1, uint32(wlRegistry)), w.sync()); err != nil {
		return nil, errors.Join(lang.Errorf("Wayland 화면에 연결하지 못함: %w", err), conn.Close())
	}
	return w, nil
}

// listen passes on what comes until the connection ends.
func (w *wayland) listen() {
	var left []byte
	var fds []int
	take := func() int { // Files come beside the messages, for those that bring one.
		if len(fds) == 0 {
			return -1
		}
		fd := fds[0]
		fds = fds[1:]
		return fd
	}
	part, extra := make([]byte, 1<<16), make([]byte, syscall.CmsgSpace(28*4))
	for {
		n, more, _, _, err := w.conn.ReadMsgUnix(part, extra)
		if err == nil && n == 0 {
			err = io.EOF
		}
		if messages, bad := syscall.ParseSocketControlMessage(extra[:more]); bad == nil {
			for _, m := range messages {
				if got, bad := syscall.ParseUnixRights(&m); bad == nil {
					fds = append(fds, got...)
				}
			}
		}
		w.mu.Lock()
		if err != nil {
			if w.err == nil {
				w.err = err
			}
			w.mu.Unlock()
			return
		}
		left = append(left, part[:n]...)
		for len(left) >= 8 {
			on, head := binary.LittleEndian.Uint32(left), binary.LittleEndian.Uint32(left[4:])
			size := int(head >> 16)
			if size < 8 || len(left) < size {
				break
			}
			if hear := w.hears[on]; hear != nil {
				hear(uint16(head), append(words(nil), left[8:size]...), take)
			}
			left = left[size:]
		}
		w.mu.Unlock()
	}
}

// object makes a number for something new, and has it heard.
func (w *wayland) object(hear func(uint16, words, func() int)) uint32 {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.last++
	if hear != nil {
		w.hears[w.last] = hear
	}
	return w.last
}

func (w *wayland) ended() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.err
}

// say sends one message of numbers, texts and files.
func (w *wayland) say(on uint32, op uint16, args ...any) error {
	out := make([]byte, 8)
	var rights []byte
	for _, arg := range args {
		switch v := arg.(type) {
		case uint32:
			out = binary.LittleEndian.AppendUint32(out, v)
		case int32:
			out = binary.LittleEndian.AppendUint32(out, uint32(v))
		case string:
			out = binary.LittleEndian.AppendUint32(out, uint32(len(v)+1))
			out = append(append(out, v...), make([]byte, 4-len(v)%4)...)
		case *os.File:
			rights = syscall.UnixRights(int(v.Fd()))
		}
	}
	binary.LittleEndian.PutUint32(out, on)
	binary.LittleEndian.PutUint32(out[4:], uint32(len(out))<<16|uint32(op))
	_, _, err := w.conn.WriteMsgUnix(out, rights, nil)
	return err
}

// sync waits until all that was said is done.
func (w *wayland) sync() error {
	done := make(chan struct{})
	callback := w.object(func(uint16, words, func() int) { close(done) })
	defer func() {
		w.mu.Lock()
		delete(w.hears, callback)
		w.mu.Unlock()
	}()
	if err := w.say(wlDisplay, 0, callback); err != nil {
		return err
	}
	for began := time.Now(); time.Since(began) < answerWithin; {
		select {
		case <-done:
			return w.ended()
		case <-time.After(100 * time.Millisecond):
			if err := w.ended(); err != nil {
				return err
			}
		}
	}
	return lang.Errorf("화면이 응답하지 않는다")
}

// bind gives an object for something that the desktop offers, or 0 if it does not offer that.
func (w *wayland) bind(kind string, version uint32, hear func(uint16, words, func() int)) (uint32, uint32, error) {
	w.mu.Lock()
	global, ok := w.globals[kind]
	w.mu.Unlock()
	if !ok {
		return 0, 0, nil
	}
	version = min(version, global[1])
	id := w.object(hear)
	return id, version, w.say(wlRegistry, 0, global[0], kind, version, id)
}
