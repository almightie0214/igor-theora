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

	"github.com/almightie0214/igor-theora/core/store"
)

type executionEndpoint struct {
	PID     int    `json:"pid"`
	Address string `json:"address"`
}

// Reading never creates or migrates the database; a missing or unreadable one cannot authorize a contract-0 fallback.
func projectExecutionContract(ctx context.Context, project string) (int, error) {
	path := filepath.Join(project, ".theora", "data", "core.sqlite3")
	control, err := store.ReadExecutionControl(ctx, path)
	return control.Contract, err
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

func readExecutionEndpoint() (executionEndpoint, error) {
	var endpoint executionEndpoint
	root, err := engineRoot()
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
	state, err := readEngineState()
	if err != nil {
		return endpoint, fmt.Errorf("read execution child: %w", err)
	}
	var pid int
	if err := json.Unmarshal(state["writer_pid"], &pid); err != nil || pid < 1 || pid != endpoint.PID || !processAlive(pid) {
		return endpoint, fmt.Errorf("execution endpoint child is stale")
	}
	return endpoint, validateExecutionAddress(endpoint.Address)
}

// The child holds engine.lock until all workers finish, including endpoint teardown.
func publishExecutionEndpoint(port *wakePort) (func() error, error) {
	root, err := engineRoot()
	if err != nil {
		return nil, err
	}
	endpoint := executionEndpoint{PID: os.Getpid(), Address: port.listener.Addr().String()}
	if err := validateExecutionAddress(endpoint.Address); err != nil {
		return nil, err
	}
	state, err := readEngineState()
	if err != nil {
		return nil, err
	}
	state["writer_pid"], _ = json.Marshal(endpoint.PID)
	if err := writeChildState(root, state); err != nil {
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

func projectWakeAddress(_ context.Context, project, injected string) (string, error) {
	return ownedWakeAddress(project, injected)
}

func ownedWakeAddress(project, injected string) (string, error) {
	if injected != "" && injected != wakeAddress {
		return injected, nil
	}
	endpoint, err := readExecutionEndpoint()
	if err != nil {
		return "", err
	}
	return endpoint.Address, nil
}

func connectConsoleWake(project, injected string) {
	address, err := ownedWakeAddress(project, injected)
	if err != nil {
		return
	}
	conn, err := net.DialTimeout("tcp", address, wakeTimeout)
	if err == nil {
		_ = conn.Close()
	}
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

func openExecutionPort(_ context.Context, _ string, addresses []string) (*wakePort, bool, error) {
	address := wakeTarget(addresses)
	if len(addresses) == 0 || addresses[0] == "" || addresses[0] == wakeAddress {
		address = "127.0.0.1:0"
	}
	port, err := openWakePort(address)
	return port, true, err
}
