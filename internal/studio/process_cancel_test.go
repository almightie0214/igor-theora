package studio

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestProcessSlowChild(t *testing.T) {
	if os.Args[len(os.Args)-1] != "studio-slow" {
		return
	}
	_, _ = os.Stdout.WriteString("before-stop")
	_, _ = os.Stderr.WriteString("diagnostic")
	time.Sleep(5 * time.Second)
	os.Exit(0)
}

func TestProcessNativeTimeout(t *testing.T) {
	s, c := processFixture(t)
	c.Args = []string{"-test.run=^TestProcessSlowChild$", "--", "studio-slow"}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	r, err := s.spawnProcess(ctx, c, func(context.Context, ProcessApproval) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if !r.Exited || r.PID == 0 || r.StopReason != "timeout" || r.Status != ToolEffectUnknown || !r.DrainComplete || string(r.Stdout) != "before-stop" || string(r.Stderr) != "diagnostic" {
		t.Fatalf("timeout receipt: %+v", r)
	}
	again, err := s.spawnProcess(context.Background(), c, func(context.Context, ProcessApproval) error { return nil })
	if err != nil || again.Dispatch != r.Dispatch || again.PID != r.PID || again.StopReason != r.StopReason {
		t.Fatalf("replay: %+v %v", again, err)
	}
}
