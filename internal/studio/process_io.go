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
	go func() {
		defer p.wg.Done()
		var err error
		r.Stdout, err = boundedProcessReadLimit(p.readers[0], processOutputLimit(r))
		if err != nil {
			r.StdoutError = err.Error()
		}
	}()
	go func() {
		defer p.wg.Done()
		var err error
		r.Stderr, err = boundedProcessReadLimit(p.readers[1], processOutputLimit(r))
		if err != nil {
			r.StderrError = err.Error()
		}
	}()
}
func processOutputLimit(r *processReceipt) int {
	if r.OutputLimit > 0 && r.OutputLimit <= 32*1024*1024 {
		return r.OutputLimit
	}
	return MaxToolOutputBytes
}

func boundedProcessRead(f *os.File) ([]byte, error) {
	return boundedProcessReadLimit(f, MaxToolOutputBytes)
}

func boundedProcessReadLimit(f *os.File, limit int) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return data, err
	}
	_, err = io.Copy(io.Discard, f)
	return data, err
}
func (p *processPipes) finish(r *processReceipt) {
	_ = p.input.Close()
	_ = p.output.Close()
	_ = p.diagnostic.Close()
	// Windows anonymous pipes do not support deadlines. Close interrupts their
	// reads too; join the closer before returning ownership of the receipt.
	finished := make(chan struct{})
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		timer := time.NewTimer(100 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-finished:
		case <-timer.C:
			for _, f := range p.readers {
				_ = f.Close()
			}
		}
	}()
	p.wg.Wait()
	close(finished)
	<-closed
	limit := processOutputLimit(r)
	r.Truncated = len(r.Stdout) > limit || len(r.Stderr) > limit
	r.Stdout = r.Stdout[:min(len(r.Stdout), limit)]
	r.Stderr = r.Stderr[:min(len(r.Stderr), limit)]
	r.DrainComplete = r.StdoutError == "" && r.StderrError == ""
	if r.Error == "" {
		r.Error = "production process reconciliation unavailable"
		if r.DescendantError != "" {
			r.Error = r.DescendantError
		}
	}
}
