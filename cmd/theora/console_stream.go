package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

// A request owns the cancellation callback, including any in-flight deadline call.
func newConsoleStream(ctx context.Context, w http.ResponseWriter) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	control := http.NewResponseController(w)
	if err := control.SetWriteDeadline(time.Time{}); err != nil {
		return nil, fmt.Errorf("start stream cancellation: %w", err)
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		if err := control.SetWriteDeadline(time.Now()); err != nil {
			slog.Warn("cancel stream write", "error", err)
		}
	})
	return func() {
		if !stop() {
			<-done
		}
	}, nil
}

func consoleStreamWrite(w http.ResponseWriter, text string) bool {
	if _, err := fmt.Fprint(w, text); err != nil {
		return false
	}
	return http.NewResponseController(w).Flush() == nil
}
