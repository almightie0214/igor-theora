package bridge

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
)

// RunOperatorConsole is a foreground, OS-user-owned JSON-lines session. It uses
// Bridge's exclusive data lease and existing command handler, with no externally
// reachable bootstrap endpoint or persisted bearer. It never dispatches a Run.
func RunOperatorConsole(ctx context.Context, config Config, input io.ReadCloser, output io.Writer) error {
	runtime, err := openRuntime(ctx, config)
	if err != nil {
		return err
	}
	defer runtime.Close()
	handler, token, err := NewOperatorCommands(runtime.agents.store, "http://127.0.0.1:1456")
	if err != nil {
		return err
	}
	defer handler.Close() // join login/exchange before Store/DB close
	return operatorConsole(ctx, handler, token, input, output)
}

func operatorConsole(ctx context.Context, handler *OperatorCommands, token string, input io.ReadCloser, output io.Writer) error {
	done, joined := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(joined)
		select {
		case <-ctx.Done():
			_ = input.Close()
		case <-done:
		}
	}()
	defer func() { close(done); _ = input.Close(); <-joined }()
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), 16<<10)
	encoder := json.NewEncoder(output)
	for scanner.Scan() {
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, handler.origin+"/operator/accounts", bytes.NewReader(scanner.Bytes()))
		if err != nil {
			return err
		}
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Origin", handler.origin)
		request.Header.Set("Content-Type", "application/json")
		response := &operatorConsoleResponse{header: make(http.Header), status: 200}
		handler.ServeHTTP(response, request)
		result := json.RawMessage(response.body.Bytes())
		if !json.Valid(result) {
			result, _ = json.Marshal(http.StatusText(response.status))
		}
		if err = encoder.Encode(struct {
			Status int
			Result json.RawMessage
		}{response.status, result}); err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return scanner.Err()
}

// Adapts the same-origin HTTP command result to the local console transport.
type operatorConsoleResponse struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (r *operatorConsoleResponse) Header() http.Header         { return r.header }
func (r *operatorConsoleResponse) WriteHeader(status int)      { r.status = status }
func (r *operatorConsoleResponse) Write(b []byte) (int, error) { return r.body.Write(b) }
