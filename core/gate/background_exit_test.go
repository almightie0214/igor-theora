package gate

import (
	"io"
	"strconv"
	"testing"
)

func TestGateBackgroundExit(t *testing.T) {
	for _, mode := range []string{"0", "3", "stop", "signal"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := processContext(t)
			defer cancel()
			argv := childArgs("mark", "trace", "exit", mode)
			if mode == "stop" {
				argv = childArgs("delay", "1m")
			}
			if mode == "signal" {
				argv = childArgs("killed")
			}
			b, stdin, stdout, err := StartPipe(ctx, t.TempDir(), argv, nil, io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			defer b.Stop()
			defer stdout.Close()
			if err := stdin.Close(); err != nil {
				t.Fatal(err)
			}
			if mode == "stop" {
				if err := b.Stop(); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case <-b.Done():
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			got := b.ExitCode()
			if mode == "stop" || mode == "signal" {
				if got == 0 {
					t.Fatalf("terminated process exit = %d", got)
				}
				return
			}
			want, _ := strconv.Atoi(mode)
			if got != want {
				t.Fatalf("exit = %d, want %d", got, want)
			}
		})
	}
}
