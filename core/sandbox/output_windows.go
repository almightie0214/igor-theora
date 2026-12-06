package sandbox

import (
	"bytes"
	"sync"
	"unicode/utf8"
)

// Match the model's 8 KiB excerpt budget, including the truncation marker.
const (
	shellOutputLimit = 8 << 10
	truncationMarker = "\n[... truncated ...]\n"
	headEnd          = (shellOutputLimit - len(truncationMarker)) / 2
	tailStart        = headEnd + len(truncationMarker)
)

type shellOutput struct {
	mu        sync.Mutex
	total     uint64
	data      []byte
	truncated bool
}

func (b *shellOutput) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(p)
	b.total += uint64(n)
	fill := min(n, shellOutputLimit-len(b.data))
	b.data = append(b.data, p[:fill]...)
	if fill < n {
		b.truncated = true
		tail := b.data[tailStart:]
		fresh := p[max(fill, n-len(tail)):]
		kept := copy(tail, tail[len(fresh):])
		copy(tail[kept:], fresh)
	}
	return n, nil
}

func (b *shellOutput) count() uint64 { b.mu.Lock(); defer b.mu.Unlock(); return b.total }

func (b *shellOutput) drain() ([]byte, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	defer func() { b.data = nil; b.truncated = false }()
	if !b.truncated {
		return b.data, false
	}
	// Keep UTF-8 characters whole at the two cut points.
	head, tail := headEnd, tailStart
	for head > headEnd-utf8.UTFMax+1 && !utf8.RuneStart(b.data[head]) {
		head--
	}
	for tail < tailStart+utf8.UTFMax-1 && !utf8.RuneStart(b.data[tail]) {
		tail++
	}
	out := append(b.data[:head], truncationMarker...)
	return append(out, b.data[tail:]...), true
}

// prefix copies the retained beginning without consuming a background stream.
func (b *shellOutput) prefix() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.truncated {
		return bytes.Clone(b.data[:headEnd])
	}
	return bytes.Clone(b.data)
}
