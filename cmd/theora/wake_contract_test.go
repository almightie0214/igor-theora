package main

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func caseProjectWakeIsolation(t *testing.T) {
	a, _ := executionTestProject(t)
	b, _ := executionTestProject(t)
	signals := newConsoleSignals()
	for _, project := range []string{a, b} {
		own, remove, err := signals.subscribeChanges(project, []string{"tasks"})
		if err != nil {
			t.Fatal(err)
		}
		other := a
		if project == a {
			other = b
		}
		foreign, removeForeign, err := signals.subscribeChanges(other, []string{"tasks"})
		if err != nil {
			t.Fatal(err)
		}
		signals.change(project, []string{"tasks"})
		awaitSignal(t, own)
		select {
		case <-foreign:
			t.Fatal("notified other project")
		default:
		}
		remove()
		signals.change(project, []string{"tasks"})
		select {
		case <-own:
			t.Fatal("notified removed subscription")
		default:
		}
		removeForeign()
	}
	checkWakeEndpoint(t, a, b)
}

func checkWakeEndpoint(t *testing.T, a, b string) {
	port, err := openWakePort("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	woke := make(chan struct{}, 8)
	go port.serve(func() { woke <- struct{}{} })
	defer port.close()
	writeTestFile(t, filepath.Join(a, ".theora", "data", "run.lock"), fmt.Sprint(os.Getpid()))
	remove, err := publishExecutionEndpoint(a, port)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := remove(); err != nil {
			t.Error(err)
		}
	}()
	endpoint, err := readExecutionEndpoint(a)
	if err != nil || endpoint.Address != port.listener.Addr().String() {
		t.Fatal(endpoint, err)
	}
	conn, err := net.Dial("tcp", endpoint.Address)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, woke)
	for _, mode := range []string{"foreign", "stale", "remote"} {
		broken := endpoint
		switch mode {
		case "foreign":
			broken.Project = b
		case "stale":
			broken.PID++
		case "remote":
			broken.Address = "192.0.2.1:1234"
		}
		data, err := json.Marshal(broken)
		if err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, runtimePath(a, "execution.json"), string(data))
		if _, err := readExecutionEndpoint(a); err == nil {
			t.Fatal("accepted", mode)
		}
	}
}
