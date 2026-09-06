package studio

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
)

func TestProcessWaitOrdering(t *testing.T) {
	for _, stopped := range []bool{false, true} {
		t.Run(map[bool]string{false: "natural", true: "cancel"}[stopped], func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan struct{})
			waits, kills := 0, 0
			r := processReceipt{Status: ToolEffectUnknown}
			if stopped {
				cancel()
			} else {
				close(done)
			}
			settleProcess(ctx, &r, func() processExit {
				waits++
				<-done
				return processExit{Exited: true, Code: 7}
			}, func() error { kills++; close(done); return errors.New("signal failed") })
			if waits != 1 || !r.Exited || r.ExitCode != 7 || r.Status != ToolEffectUnknown {
				t.Fatalf("receipt: %+v waits=%d", r, waits)
			}
			if stopped && (kills != 1 || r.StopReason != "canceled" || r.SignalError == "") {
				t.Fatalf("cancel: %+v kills=%d", r, kills)
			}
			if !stopped && kills != 0 {
				t.Fatal("killed completed child")
			}
		})
	}
}

func TestProcessDrainTruncation(t *testing.T) {
	r := processReceipt{Status: ToolEffectUnknown}
	p, err := newProcessPipes(&r)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	p.drain(&r)
	if _, err := p.output.Write(bytes.Repeat([]byte("x"), MaxToolOutputBytes+10)); err != nil {
		t.Fatal(err)
	}
	p.finish(&r)
	if !r.Truncated || !r.DrainComplete || len(r.Stdout) != MaxToolOutputBytes {
		t.Fatalf("drain: truncated=%v complete=%v size=%d", r.Truncated, r.DrainComplete, len(r.Stdout))
	}
}

func TestProcessIncompleteDrain(t *testing.T) {
	r := processReceipt{Status: ToolEffectUnknown}
	p, err := newProcessPipes(&r)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	// An independent writer models a descendant retaining a pipe after child exit.
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	_ = p.readers[0].Close()
	p.readers[0] = reader
	p.drain(&r)
	p.finish(&r)
	if r.DrainComplete || r.StdoutError == "" || r.Status != ToolEffectUnknown {
		t.Fatalf("lost pipe error: %+v", r)
	}
}

func TestProcessUnknownWait(t *testing.T) {
	r := processReceipt{Status: ToolEffectUnknown}
	settleProcess(context.Background(), &r, func() processExit { return processExit{Err: errors.New("wait failed")} }, func() error { t.Fatal("unexpected stop"); return nil })
	if r.Exited || r.WaitError == "" || r.Status != ToolEffectUnknown {
		t.Fatalf("unknown: %+v", r)
	}
}

func TestProcessPipeErrorEvidence(t *testing.T) {
	f, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	_ = w.Close()
	_, err = boundedProcessRead(f)
	if err == nil {
		t.Fatal("pipe error discarded")
	}
}
