package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/gate"
)

func TestGateTestCancelStopsChildren(t *testing.T) {
	dir := t.TempDir()
	writeText(t, filepath.Join(dir, "go.mod"), "module "+modulePath+"\n\ngo 1.26\n")
	source, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	writeText(t, filepath.Join(dir, "cmd", "gatetest", "main.go"), string(source))
	trace := filepath.Join(dir, "heartbeat")
	writeText(t, filepath.Join(dir, "cmd", "theora", "fixture_test.go"), `package fixture
import ("os"; "testing"; "time")
func TestChild(t *testing.T) {
 file, err := os.OpenFile(`+strconv.Quote(trace)+`, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
 if err != nil { t.Fatal(err) }
 defer file.Close()
 ticker := time.NewTicker(10*time.Millisecond)
 defer ticker.Stop()
 deadline := time.NewTimer(time.Minute)
 defer deadline.Stop()
 for { select {
 case <-ticker.C: if _, err := file.WriteString("x"); err != nil { t.Fatal(err) }
 case <-deadline.C: return
 } }
}
`)
	tool := filepath.Join(dir, "gatetest.exe")
	var build bytes.Buffer
	for _, args := range [][]string{
		{"build", "-o", tool, "./cmd/gatetest"},
		{"test", "-c", "-o", filepath.Join(dir, "child.exe"), "./cmd/theora"},
	} {
		if err := inModule(dir, args, &build, &build); err != nil {
			t.Fatalf("build: %v\n%s", err, &build)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type outcome struct {
		result gate.CommandResult
		err    error
	}
	finished := make(chan outcome, 1)
	go func() {
		result, err := gate.RunCommand(ctx, dir, []string{tool, "-timeout=2m", "./cmd/theora"}, gate.Options{Timeout: 45 * time.Second})
		finished <- outcome{result, err}
	}()
	ready := awaitTrace(trace)
	cancel()
	select {
	case done := <-finished:
		if !ready || !errors.Is(done.err, context.Canceled) || done.result.ExitCode == 0 {
			t.Fatalf("ready=%v exit=%d err=%v\n%s\n%s", ready, done.result.ExitCode, done.err, done.result.Stdout, done.result.Stderr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("gate did not return after cancellation")
	}
	before, err := os.ReadFile(trace)
	if err != nil || len(before) < 2 {
		t.Fatalf("child did not run: %q %v", before, err)
	}
	// This is a non-occurrence observation, not a normal-completion wait.
	observation := time.NewTimer(250 * time.Millisecond)
	defer observation.Stop()
	<-observation.C
	after, err := os.ReadFile(trace)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("child kept writing after cancellation: %d -> %d, %v", len(before), len(after), err)
	}
}

func awaitTrace(path string) bool {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-ticker.C:
			data, err := os.ReadFile(path)
			if err == nil && len(data) >= 2 {
				return true
			}
		case <-deadline.C:
			return false
		}
	}
}
