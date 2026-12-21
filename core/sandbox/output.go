package sandbox

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unicode/utf8"
)

// Match the model's excerpt budget, including the truncation marker.
const shellOutputLimit = 8 << 10
const shellLogLimit = 1 << 20

// Coalesce both streams on the worker. Short commands finish before the first preview;
// quiet commands cost no polling. Closing orders the last preview before the final reply.
type outputPreview struct {
	mu    sync.Mutex
	send  printer
	timer *time.Timer
	tail  []byte
}

func (p *outputPreview) Write(data []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	const limit = 1024
	n := len(data)
	if p.send != nil && n > 0 {
		data = data[max(0, n-limit):]
		keep := min(len(p.tail), limit-len(data))
		p.tail = append(p.tail[:0], p.tail[len(p.tail)-keep:]...)
		p.tail = append(p.tail, data...)
		if p.timer == nil {
			p.timer = time.AfterFunc(500*time.Millisecond, p.flush)
		}
	}
	return n, nil
}

func (p *outputPreview) flush() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.send != nil {
		p.send(p.tail)
	}
	p.timer = nil
}

func (p *outputPreview) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.send = nil
	if p.timer != nil {
		p.timer.Stop()
	}
}

type shellOutput struct {
	mu         sync.Mutex
	state      string
	stem       string
	outputFile string
	number     uint64
	file       *os.File
	window     outputWindow
}

type outputWindow struct {
	size    uint64
	data    []byte // contiguous until overflow, then the first and last 4 KiB
	path    string
	limited bool
	err     error
}

func (b *shellOutput) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	w := &b.window
	n := len(p)
	before := w.size
	w.size += uint64(n)
	if w.size > shellOutputLimit && b.outputFile == "" && w.err == nil {
		if b.file == nil {
			w.err = b.startFile()
		}
		if w.err == nil && before < shellLogLimit {
			_, w.err = b.file.Write(p[:min(uint64(n), shellLogLimit-before)])
		}
		w.limited = w.size > shellLogLimit
	}

	fill := min(n, shellOutputLimit-len(w.data))
	w.data = append(w.data, p[:fill]...)
	if fill < n {
		tail := w.data[shellOutputLimit/2:]
		fresh := p[max(fill, n-len(tail)):]
		kept := copy(tail, tail[len(fresh):])
		copy(tail[kept:], fresh)
	}
	return n, nil
}

// openShellLog opens state/shell-output/name without following links out of state.
func openShellLog(state, name string, flag int) (*os.File, error) {
	root, err := os.OpenRoot(state)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := root.MkdirAll("shell-output", 0700); err != nil {
		return nil, err
	}
	return root.OpenFile(filepath.Join("shell-output", name), flag|os.O_CREATE|os.O_WRONLY, 0600)
}

func (b *shellOutput) startFile() error {
	name := fmt.Sprintf("%s-%d.log", b.stem, b.number+1)
	file, err := openShellLog(b.state, name, os.O_EXCL)
	if err != nil {
		return err
	}
	b.file = file
	b.window.path = filepath.Join(b.state, "shell-output", name)
	_, err = file.Write(b.window.data)
	return err
}

func (b *shellOutput) count() uint64 { b.mu.Lock(); defer b.mu.Unlock(); return b.window.size }

func (b *shellOutput) closeFile() {
	if b.file != nil {
		w := &b.window
		if w.limited && w.err == nil {
			const marker = "\n[... omitted ...]\n"
			tail := w.data[shellOutputLimit/2:]
			_, w.err = b.file.WriteAt(append([]byte(marker), tail...), int64(shellLogLimit-len(marker)-len(tail)))
		}
		w.err = errors.Join(w.err, b.file.Close())
		b.file = nil
	}
}

func (b *shellOutput) finish() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closeFile()
}

func (b *shellOutput) drain() outputWindow {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closeFile()
	w := b.window
	w.path = cmp.Or(b.outputFile, w.path)
	b.window = outputWindow{}
	b.number++
	return w
}

func (w outputWindow) excerpt() ([]byte, bool) {
	if w.size <= shellOutputLimit {
		return w.data, false
	}
	marker := w.marker()
	room := shellOutputLimit - len(marker)
	head := room / 2
	tail := len(w.data) - (room - head)
	for end := max(0, head-utf8.UTFMax+1); head > end && !utf8.RuneStart(w.data[head]); {
		head--
	}
	for end := min(len(w.data), tail+utf8.UTFMax-1); tail < end && !utf8.RuneStart(w.data[tail]); {
		tail++
	}
	out := make([]byte, 0, shellOutputLimit)
	out = append(out, w.data[:head]...)
	out = append(out, marker...)
	out = append(out, w.data[tail:]...)
	return out, true
}

func (w outputWindow) marker() string {
	prefix := fmt.Sprintf("\n[... truncated: %d bytes; ", w.size)
	const end = " ...]\n"
	if w.err != nil {
		return prefix + "full output not saved: " + w.err.Error() + end
	}
	if w.limited {
		return prefix + "head and tail in " + w.path + end
	}
	return prefix + "full output in " + w.path + end
}

// prefix copies the retained beginning without consuming a background stream.
func (b *shellOutput) prefix() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	data := b.window.data
	if b.window.size > shellOutputLimit {
		data = data[:shellOutputLimit/2]
	}
	return bytes.Clone(data)
}
