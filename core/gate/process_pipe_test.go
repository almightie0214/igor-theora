package gate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func checkPipeOutput(t *testing.T) {
	t.Setenv("PIPE_VALUE", "parent")
	t.Setenv("SECRET", "host-secret")
	t.Setenv("PARENT_ONLY", "not-supplied")
	for _, tc := range []struct {
		name   string
		env    []string
		value  string
		secret string
	}{
		{"supplied", []string{"PIPE_VALUE=configured", "SECRET=selected"}, "configured", "selected"},
		{"empty", nil, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "input"), []byte("cwd"), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := processContext(t)
			defer cancel()
			var stderr bytes.Buffer
			b, stdin, stdout, err := StartPipe(ctx, dir, childArgs("pipe"), tc.env, &stderr)
			if err != nil {
				t.Fatal(err)
			}
			defer b.Stop()
			defer stdin.Close()
			defer stdout.Close()
			for _, message := range []string{"first", "second"} {
				checkPipeRoundTrip(t, stdin, stdout, message, "cwd|"+tc.value+"|"+tc.secret+"||"+message)
			}
			if err := stdin.Close(); err != nil {
				t.Fatal(err)
			}
			select {
			case <-b.Done():
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if stderr.String() != "stderr" {
				t.Fatalf("stderr = %q", stderr.String())
			}
			if err := b.Stop(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func checkPipeRoundTrip(t *testing.T, stdin io.Writer, stdout io.Reader, message, want string) {
	t.Helper()
	if _, err := fmt.Fprintln(stdin, message); err != nil {
		t.Fatal(err)
	}
	var got string
	if _, err := fmt.Fscan(stdout, &got); err != nil || got != want {
		t.Fatalf("pipe response = %q, err = %v, want %q", got, err, want)
	}
}

func checkPipeInvalid(t *testing.T) {
	for _, argv := range [][]string{nil, {""}, {filepath.Join(t.TempDir(), "absent")}} {
		b, stdin, stdout, err := StartPipe(context.Background(), t.TempDir(), argv, nil, nil)
		if err == nil || b != nil || stdin != nil || stdout != nil {
			t.Fatalf("StartPipe(%q) = %v, %v, %v, %v", argv, b, stdin, stdout, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	b, stdin, stdout, err := StartPipe(ctx, t.TempDir(), childArgs("pipe"), nil, nil)
	if !errors.Is(err, context.Canceled) || b != nil || stdin != nil || stdout != nil {
		t.Fatalf("canceled StartPipe = %v, %v, %v, %v", b, stdin, stdout, err)
	}
}

func checkPipeTree(t *testing.T, mode string) {
	ctx, cancel := processContext(t)
	defer cancel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	end := context.AfterFunc(ctx, func() { listener.Close() })
	defer end()
	child := "hold-pipe"
	if mode == "early" {
		child = "pipe-tree"
	}
	resource := filepath.Join(t.TempDir(), "descendant-held")
	b, stdin, stdout, err := StartPipe(ctx, t.TempDir(), childArgs(child, listener.Addr().String(), resource), os.Environ(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Stop()
	defer stdin.Close()
	defer stdout.Close()
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if deadline, ok := contractDeadline(t); ok {
		if err := conn.SetReadDeadline(deadline); err != nil {
			t.Fatal(err)
		}
	}
	if mode == "early" {
		select {
		case <-b.Done():
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	checkPipeRoundTrip(t, stdin, stdout, "grandchild", "grandchild")
	if mode == "cancel" {
		cancel()
		<-b.Done()
	}
	if err := stopBackground(b, cancel, mode == "overlap"); err != nil {
		t.Fatalf("Stop = %v", err)
	}
	checkResourceReleased(t, resource)
	checkDisconnected(t, conn)
	if data, err := io.ReadAll(stdout); err != nil || strings.TrimSpace(string(data)) != "" {
		t.Fatalf("stdout after Stop = %q, %v", data, err)
	}
	if err := b.Stop(); err != nil {
		t.Fatalf("second Stop = %v", err)
	}
}
