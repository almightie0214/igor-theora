package gate

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"
)

// TestMain dispatches the task's prescribed child invocation without declaring
// an identifier containing "helper", which DESIGN section 3.2 prohibits.
func TestMain(m *testing.M) {
	if len(os.Args) >= 4 && os.Args[1] == "-test.run=TestHelperProcess" && os.Args[2] == "--" {
		if err := childProcess(os.Args[3:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(99)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func childProcess(args []string) error {
	switch args[0] {
	case "mark":
		file, err := os.OpenFile(args[1], os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(file, args[2])
		if closeErr := file.Close(); err != nil || closeErr != nil {
			return fmt.Errorf("write marker: %v, close: %v", err, closeErr)
		}
		code, err := strconv.Atoi(args[3])
		if err != nil {
			return err
		}
		os.Exit(code)
	case "output":
		if _, err := os.Stdout.Write(bytes.Repeat([]byte("o"), 2<<20)); err != nil {
			return err
		}
		_, err := os.Stderr.Write(bytes.Repeat([]byte("e"), 2<<20))
		return err
	case "env":
		for _, entry := range os.Environ() {
			fmt.Println(entry)
		}
	case "tree", "open-tree":
		return runChildTree(args)
	case "observe":
		return runObservedChild(args)
	case "heartbeat":
		return writeHeartbeats(args[1])
	case "delay":
		duration, err := time.ParseDuration(args[1])
		if err != nil {
			return err
		}
		timer := time.NewTimer(duration)
		defer timer.Stop()
		<-timer.C
	default:
		return fmt.Errorf("unknown child mode %q", args[0])
	}
	return nil
}

func runChildTree(args []string) error {
	argv := childArgs("heartbeat", args[1])
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if args[0] == "tree" {
		return cmd.Run()
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	// The descendant is alive before the direct child exits, and inherits
	// both output handles. Its heartbeat has a finite lifetime on failure.
	if err := waitForMarker(args[1]); err != nil {
		return err
	}
	fmt.Print("ok\tprobe\t0.001s\n")
	fmt.Fprint(os.Stderr, "probe stderr\n")
	return nil
}

func runObservedChild(args []string) error {
	fmt.Print("ok\tprobe\t0.001s\n")
	fmt.Fprint(os.Stderr, "probe stderr\n")
	if err := waitForMarker(args[1]); err != nil {
		return err
	}
	switch args[2] {
	case "nonzero":
		os.Exit(7)
	case "delay":
		time.Sleep(10 * time.Second)
	}
	return nil
}

func waitForMarker(path string) error {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-ticker.C:
			if _, err := os.Stat(path); err == nil {
				return nil
			} else if !os.IsNotExist(err) {
				return err
			}
		case <-deadline.C:
			return fmt.Errorf("marker not created: %s", path)
		}
	}
}

func writeHeartbeats(path string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	// Bound fixture lifetime even if the production process-tree cleanup fails.
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-ticker.C:
			if _, err := file.WriteString("x"); err != nil {
				return err
			}
		case <-deadline.C:
			return nil
		}
	}
}
