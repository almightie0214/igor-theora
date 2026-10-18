package main

import (
	"context"
	"net"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	accountProfileURLs = profileURLs{claude: "http://127.0.0.1:1/profile", xai: "http://127.0.0.1:1/user"}
	home, err := os.MkdirTemp("", "theora-test-home-")
	if err != nil {
		panic(err)
	}
	for _, key := range []string{"HOME", "USERPROFILE"} {
		if err := os.Setenv(key, home); err != nil {
			panic(err)
		}
	}
	code := m.Run()
	if err := os.RemoveAll(home); err != nil {
		println(err.Error())
		code = 1
	}
	os.Exit(code)
}

func acceptTestConnection(t *testing.T, listener net.Listener) net.Conn {
	if deadline, ok := t.Deadline(); ok {
		if err := listener.(*net.TCPListener).SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}
	}
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal("missing wake connection", err)
	}
	return conn
}

func contractContext(t *testing.T) context.Context {
	ctx := t.Context()
	if deadline, ok := t.Deadline(); ok {
		child, cancel := context.WithDeadline(ctx, deadline)
		t.Cleanup(cancel)
		return child
	}
	return ctx
}
