package maestro

import (
	"fmt"
	"io"
	"sync"
)

// StderrSink serializes complete log-line writes from Maestro and Bridge.
type StderrSink struct {
	mu     sync.Mutex
	output io.Writer
}

// NewStderrSink constructs the shared line sink for one Maestro process.
func NewStderrSink(output io.Writer) *StderrSink {
	return &StderrSink{output: output}
}

// Write keeps each caller's record contiguous with records from other writers.
func (sink *StderrSink) Write(data []byte) (int, error) {
	sink.mu.Lock()
	defer sink.mu.Unlock()
	written := 0
	for written < len(data) {
		count, err := sink.output.Write(data[written:])
		written += count
		if err != nil {
			return written, err
		}
		if count == 0 {
			return written, fmt.Errorf("write stderr log: %w", io.ErrShortWrite)
		}
	}
	return written, nil
}
