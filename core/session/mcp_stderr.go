package session

import (
	"bytes"
	"slices"
	"strings"
	"sync"
)

type mcpStderr struct {
	mu           sync.Mutex
	path         string
	prefix       string
	progress     func(string)
	progressLine bytes.Buffer
	completed    []string
	current      []byte
}

func (l *mcpStderr) announce(path string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.path = path
	if l.progress != nil && path != "" {
		l.progress(l.prefix + "stderr: " + path)
	}
}

func (l *mcpStderr) write(data []byte) {
	const maxLineBytes = 8 << 10
	l.mu.Lock()
	defer l.mu.Unlock()
	for len(data) > 0 {
		if len(l.completed) == 3 {
			l.completed = l.completed[1:]
		}
		line, rest, complete := bytes.Cut(data, []byte{'\n'})
		l.current = append(l.current, line[:min(len(line), maxLineBytes-len(l.current))]...)
		if l.progress != nil {
			l.progressLine.Write(line[:min(len(line), maxLineBytes-l.progressLine.Len())])
		}
		if !complete {
			break
		}
		l.completed = append(l.completed, strings.TrimSuffix(string(l.current), "\r"))
		l.current = l.current[:0]
		if l.progress != nil {
			l.progress(l.prefix + strings.TrimSuffix(l.progressLine.String(), "\r"))
			l.progressLine.Reset()
		}
		data = rest
	}
}

func (l *mcpStderr) started() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.progress != nil && l.progressLine.Len() > 0 {
		l.progress(l.prefix + l.progressLine.String())
	}
	l.progress = nil
	l.progressLine = bytes.Buffer{}
}

func (l *mcpStderr) lines() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	lines := slices.Clone(l.completed)
	if len(l.current) > 0 {
		lines = append(lines, string(l.current))
	}
	return lines
}

func (l *mcpStderr) diagnostic() string {
	l.mu.Lock()
	path := l.path
	l.mu.Unlock()
	if path == "" {
		return ""
	}
	return strings.Join(append([]string{"stderr: " + path}, l.lines()...), "\n")
}
