// Command task stands in for `theora run` when a console test starts a Task detached.
// It reports to the listener whose address the test wrote into the home.
package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"
)

func main() {
	addr, err := os.ReadFile(filepath.Join(os.Getenv("THEORA_HOME"), "task-listener"))
	if err != nil {
		panic(err)
	}
	conn, err := net.DialTimeout("tcp", string(addr), 4*time.Second)
	if err != nil {
		panic(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(12 * time.Second))
	fmt.Fprintln(os.Stdout, os.Args[1], os.Args[2])
	fmt.Fprintln(conn, "ready")
	var signal [1]byte
	if _, err = conn.Read(signal[:]); err == nil {
		fmt.Fprintln(os.Stderr, "after close", os.Getenv("THEORA_HOME"))
	}
}
