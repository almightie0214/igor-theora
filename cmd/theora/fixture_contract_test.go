package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/cmd/theora/console"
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
	consoleReadRoot = filepath.Join(home, "console-modules")
	if err := console.PrepareModules(consoleReadRoot, "console", "."); err != nil {
		_ = os.RemoveAll(home)
		panic(err)
	}
	code := m.Run()
	if err := os.RemoveAll(home); err != nil {
		println(err.Error())
		code = 1
	}
	os.Exit(code)
}

// Home settings are shared by every project, so tests using process environment run serially.
func testHome(t *testing.T) {
	owner := os.Getenv("THEORA_TEST_HOME_OWNER")
	if owner == t.Name() {
		return
	}
	// Language contracts deliberately change the same home across their child scenarios.
	if strings.HasPrefix(t.Name(), owner+"/") {
		home, err := os.UserHomeDir()
		if err == nil {
			if _, err := os.Stat(filepath.Join(home, ".theora", "language.json")); err == nil {
				return
			}
		}
	}
	t.Setenv("THEORA_TEST_HOME_OWNER", t.Name())
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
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
