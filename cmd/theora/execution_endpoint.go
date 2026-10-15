package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/store"
)

type executionEndpoint struct {
	Project string `json:"project"`
	PID     int    `json:"pid"`
	Address string `json:"address"`
}

func executionProject(project string) (string, error) {
	path, err := filepath.Abs(project)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(path)
}

// Reading a destination never creates or migrates its database. Missing or
// unreadable databases cannot authorize a consumer's contract-0 fallback.
func projectExecutionContract(ctx context.Context, project string) (int, error) {
	path := filepath.Join(project, ".theora", "data", "core.sqlite3")
	s, err := store.OpenReadOnly(path)
	if err != nil {
		return 0, err
	}
	control, err := s.ExecutionControl(ctx)
	return control.Contract, errors.Join(err, s.Close())
}

func validateExecutionAddress(address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("execution address: %w", err)
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("execution address must be a loopback IP")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("execution address port is invalid")
	}
	return nil
}

func readExecutionEndpoint(project string) (executionEndpoint, error) {
	var endpoint executionEndpoint
	root, err := executionProject(project)
	if err != nil {
		return endpoint, err
	}
	path := runtimePath(root, "execution.json")
	info, err := os.Lstat(path)
	if err != nil {
		return endpoint, fmt.Errorf("read execution endpoint: %w", err)
	}
	if !info.Mode().IsRegular() {
		return endpoint, fmt.Errorf("execution endpoint must be a regular file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return endpoint, err
	}
	if err := decodeConsole(data, &endpoint); err != nil {
		return endpoint, fmt.Errorf("decode execution endpoint: %w", err)
	}
	if endpoint.Project != root {
		return endpoint, fmt.Errorf("execution endpoint project does not match")
	}
	data, err = os.ReadFile(filepath.Join(root, ".theora", "data", "run.lock"))
	if err != nil {
		return endpoint, fmt.Errorf("read execution child: %w", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid < 1 || pid != endpoint.PID || !processAlive(pid) {
		return endpoint, fmt.Errorf("execution endpoint child is stale")
	}
	return endpoint, validateExecutionAddress(endpoint.Address)
}

// Called with run.lock held and the child's listener already bound. Rename
// exposes the project, pid and actual address together, never partial JSON.
func publishExecutionEndpoint(project string, port *wakePort) (func() error, error) {
	root, err := executionProject(project)
	if err != nil {
		return nil, err
	}
	endpoint := executionEndpoint{Project: root, PID: os.Getpid(), Address: port.listener.Addr().String()}
	if err := validateExecutionAddress(endpoint.Address); err != nil {
		return nil, err
	}
	path := runtimePath(root, "execution.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	file, err := os.CreateTemp(filepath.Dir(path), "execution-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	writeErr := json.NewEncoder(file).Encode(endpoint)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return nil, err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return nil, err
	}
	return func() error { return os.Remove(path) }, nil
}

func projectWakeAddress(ctx context.Context, project, injected string) (string, error) {
	// main passes wakeAddress as its historical default, not a test override.
	if injected != "" && injected != wakeAddress {
		return injected, nil
	}
	contract, err := projectExecutionContract(ctx, project)
	if err != nil {
		return "", err
	}
	if contract == 0 {
		return wakeAddress, nil
	}
	endpoint, err := readExecutionEndpoint(project)
	return endpoint.Address, err
}

func connectProjectWake(project, injected string) {
	conn, err := dialProjectWake(context.Background(), project, injected)
	if err == nil {
		_ = conn.Close()
	}
}

func dialProjectWake(ctx context.Context, project, injected string) (net.Conn, error) {
	address, err := projectWakeAddress(ctx, project, injected)
	if err != nil {
		return nil, err
	}
	return (&net.Dialer{Timeout: wakeTimeout}).DialContext(ctx, "tcp", address)
}

func openExecutionPort(ctx context.Context, project string, addresses []string) (*wakePort, bool, error) {
	contract, err := projectExecutionContract(ctx, project)
	// First startup may precede database creation; only the listener startup
	// owns that case. Consumers must never infer an old endpoint from it.
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, false, err
	}
	address := wakeTarget(addresses)
	if contract == 1 && (len(addresses) == 0 || addresses[0] == "" || addresses[0] == wakeAddress) {
		address = "127.0.0.1:0"
	}
	port, err := openWakePort(address)
	return port, contract == 1, err
}
