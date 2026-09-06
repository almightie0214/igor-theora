package studio

import (
	"io"
	"os"
	"sync"
	"time"
)

type processPipes struct {
	input, output, diagnostic *os.File
	readers                   []*os.File
	wg                        sync.WaitGroup
}

func newProcessPipes(r *processReceipt) (*processPipes, error) {
	p := &processPipes{}
	in, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	p.input = in
	_ = w.Close() // Explicit empty stdin, never the host console.
	out, ow, err := os.Pipe()
	if err != nil {
		p.close()
		return nil, err
	}
	p.output = ow
	p.readers = append(p.readers, out)
	diag, dw, err := os.Pipe()
	if err != nil {
		p.close()
		return nil, err
	}
	p.diagnostic = dw
	p.readers = append(p.readers, diag)
	return p, nil
}
func (p *processPipes) close() {
	for _, f := range append([]*os.File{p.input, p.output, p.diagnostic}, p.readers...) {
		if f != nil {
			_ = f.Close()
		}
	}
}
func (p *processPipes) drain(r *processReceipt) {
	p.wg.Add(2)
	go func() { defer p.wg.Done(); r.Stdout = boundedProcessRead(p.readers[0]) }()
	go func() { defer p.wg.Done(); r.Stderr = boundedProcessRead(p.readers[1]) }()
}
func boundedProcessRead(f *os.File) []byte {
	data, _ := io.ReadAll(io.LimitReader(f, MaxToolOutputBytes+1))
	_, _ = io.Copy(io.Discard, f)
	return data
}
func (p *processPipes) finish(r *processReceipt) {
	_ = p.input.Close()
	_ = p.output.Close()
	_ = p.diagnostic.Close()
	// Descendants may retain pipes. Do not await their EOF or claim complete drain.
	for _, f := range p.readers {
		_ = f.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	}
	p.wg.Wait()
	r.Truncated = len(r.Stdout) > MaxToolOutputBytes || len(r.Stderr) > MaxToolOutputBytes
	r.Stdout = r.Stdout[:min(len(r.Stdout), MaxToolOutputBytes)]
	r.Stderr = r.Stderr[:min(len(r.Stderr), MaxToolOutputBytes)]
	r.Error = "descendant settlement and complete pipe drain unavailable"
}
