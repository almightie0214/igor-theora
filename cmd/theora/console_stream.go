package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

// A request owns the cancellation callback, including any in-flight deadline call.
func newConsoleStream(request, ui context.Context, w http.ResponseWriter) (context.Context, func(), error) {
	if err := request.Err(); err != nil {
		return request, nil, err
	}
	if err := ui.Err(); err != nil {
		return ui, nil, err
	}
	control := http.NewResponseController(w)
	if err := control.SetWriteDeadline(time.Time{}); err != nil {
		return request, nil, fmt.Errorf("start stream cancellation: %w", err)
	}
	ctx, cancel := context.WithCancel(request)
	stopUI := context.AfterFunc(ui, cancel)
	if ui.Err() != nil {
		cancel()
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		if err := control.SetWriteDeadline(time.Now()); err != nil {
			slog.Warn("cancel stream write", "error", err)
		}
	})
	return ctx, func() {
		if !stop() {
			<-done
		}
		stopUI()
		cancel()
	}, nil
}

func consoleStreamWrite(w http.ResponseWriter, text string) bool {
	if _, err := fmt.Fprint(w, text); err != nil {
		return false
	}
	return http.NewResponseController(w).Flush() == nil
}
