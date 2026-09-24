package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type event struct {
	Type    string `json:"type"`
	SpawnID string `json:"spawn_id"`
	Seq     uint64 `json:"seq"`
}

func main() {
	dataDir, spawnID, ok := parseArguments(os.Args[1:])
	if !ok {
		os.Exit(2)
	}
	mode := filepath.Base(dataDir)
	if err := writePID(dataDir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	writeLog(spawnID, "fixture_started")
	switch mode {
	case "hold":
		writeEvent("ready", spawnID, 0)
		readStdin()
	case "no-ready":
		readStdin()
	case "no-heartbeat":
		writeEvent("ready", spawnID, 0)
		readStdin()
	case "late-ready":
		lateHealth(dataDir, spawnID, false)
	case "late-heartbeat":
		lateHealth(dataDir, spawnID, true)
	case "operator-protocol":
		waitForRelease(dataDir)
		fmt.Fprintln(os.Stdout, "{")
		gracefulStop(dataDir, spawnID, 0, false)
	case "restart-once":
		if nextRun(dataDir) == 1 {
			writeEvent("ready", spawnID, 0)
			os.Exit(7)
		}
		writeEvent("ready", spawnID, 0)
		gracefulStop(dataDir, spawnID, 1, false)
	case "graceful":
		writeEvent("ready", spawnID, 0)
		gracefulStop(dataDir, spawnID, 1, false)
	case "pre-ready-graceful":
		gracefulStop(dataDir, spawnID, 0, false)
	case "stop-exit":
		writeEvent("ready", spawnID, 0)
		gracefulStop(dataDir, spawnID, 1, true)
	case "hold-peer":
		writeEvent("ready", spawnID, 0)
		holdPeer(dataDir)
	case "stdin-probe":
		probeStdin(dataDir)
	case "mismatch":
		writeEvent("ready", strings.Repeat("f", 32), 0)
		hold()
	case "regression":
		writeEvent("ready", spawnID, 0)
		writeEvent("heartbeat", spawnID, 1)
		writeEvent("heartbeat", spawnID, 1)
		hold()
	case "malformed":
		fmt.Fprintln(os.Stdout, "{")
		hold()
	case "malformed-exit":
		fmt.Fprintln(os.Stdout, "{")
		os.Exit(7)
	case "natural-nonzero":
		_ = os.WriteFile(filepath.Join(dataDir, "natural-exit.ready"), []byte("ready"), 0o600)
		os.Exit(7)
	case "exit-two":
		os.Exit(2)
	case "unknown-field":
		fmt.Fprintf(os.Stdout, `{"unexpected":true,"type":"ready","spawn_id":%s,"seq":0}`+"\n", strconv.Quote(spawnID))
		hold()
	case "duplicate-field":
		fmt.Fprintf(os.Stdout, `{"type":"ready","spawn_id":%s,"seq":7,"seq":0}`+"\n", strconv.Quote(spawnID))
		hold()
	case "missing-field":
		fmt.Fprintln(os.Stdout, `{"type":"ready","seq":0}`)
		hold()
	case "early-eof":
		_ = os.Stdout.Close()
		hold()
	case "oversized":
		fmt.Fprintln(os.Stdout, strings.Repeat("x", 64*1024))
		hold()
	case "flood":
		writeEvent("ready", spawnID, 0)
		for sequence := uint64(1); sequence <= 2000; sequence++ {
			writeEvent("heartbeat", spawnID, sequence)
			writeLog(spawnID, "fixture_flood")
		}
	case "invalidlog":
		fmt.Fprintln(os.Stderr, "not-json")
		writeEvent("ready", spawnID, 0)
	case "oversizedlog":
		fmt.Fprintln(os.Stderr, strings.Repeat("z", 64*1024))
		writeEvent("ready", spawnID, 0)
	case "sparse":
		writeEvent("ready", spawnID, 0)
		writeEvent("heartbeat", spawnID, 3)
	case "terminal":
		writeEvent("stopping", spawnID, 0)
		writeEvent("stopped", spawnID, 1)
		time.Sleep(10 * time.Millisecond)
	case "terminal-hold":
		writeEvent("stopping", spawnID, 0)
		writeEvent("stopped", spawnID, 1)
		_ = os.Stdout.Close()
		hold()
	case "terminal-release":
		writeEvent("stopping", spawnID, 0)
		writeEvent("stopped", spawnID, 1)
		_ = os.Stdout.Close()
		waitForRelease(dataDir)
	default:
		writeEvent("ready", spawnID, 0)
		writeEvent("heartbeat", spawnID, 1)
	}
}

func parseArguments(arguments []string) (string, string, bool) {
	if len(arguments) != 4 || arguments[0] != "--data-dir" || arguments[2] != "--spawn-id" {
		return "", "", false
	}
	if !validSpawnID(arguments[3]) || !filepath.IsAbs(arguments[1]) {
		return "", "", false
	}
	return filepath.Clean(arguments[1]), arguments[3], true
}

func validSpawnID(value string) bool {
	if len(value) != 32 {
		return false
	}
	for _, character := range value {
		if !strings.ContainsRune("0123456789abcdef", character) {
			return false
		}
	}
	return true
}

func writeEvent(eventType, spawnID string, sequence uint64) {
	_ = json.NewEncoder(os.Stdout).Encode(event{Type: eventType, SpawnID: spawnID, Seq: sequence})
}

func writeLog(spawnID, name string) {
	fmt.Fprintf(os.Stderr, `{"time":"2026-01-01T00:00:00Z","level":"INFO","component":"bridge","event":%s,"pid":%d,"spawn_id":%s}`+"\n", strconv.Quote(name), os.Getpid(), strconv.Quote(spawnID))
}

func hold() {
	for {
		time.Sleep(time.Hour)
	}
}

func readStdin() {
	_, _ = io.Copy(io.Discard, os.Stdin)
	hold()
}

func gracefulStop(dataDir, spawnID string, sequence uint64, nonzero bool) {
	var command struct {
		Type    string `json:"type"`
		SpawnID string `json:"spawn_id"`
		Reason  string `json:"reason"`
	}
	if err := json.NewDecoder(os.Stdin).Decode(&command); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	encoded, _ := json.Marshal(command)
	_ = os.WriteFile(filepath.Join(dataDir, "shutdown.command"), encoded, 0o600)
	if nonzero {
		os.Exit(7)
	}
	writeEvent("stopping", spawnID, sequence)
	writeEvent("stopped", spawnID, sequence+1)
}

func probeStdin(dataDir string) {
	buffer := make([]byte, 1)
	if _, err := os.Stdin.Read(buffer); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "stdin.read"), buffer, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	writeEvent("ready", os.Args[4], 0)
	hold()
}

func holdPeer(dataDir string) {
	counter := 0
	for {
		counter++
		_ = os.WriteFile(filepath.Join(dataDir, "peer.alive"), []byte(strconv.Itoa(counter)), 0o600)
		time.Sleep(10 * time.Millisecond)
	}
}

func waitForRelease(dataDir string) {
	for {
		if _, err := os.Stat(filepath.Join(dataDir, "release")); err == nil {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

func writePID(dataDir string) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dataDir, "fixture.pid"), []byte(strconv.Itoa(os.Getpid())), 0o600)
}

func nextRun(dataDir string) int {
	path := filepath.Join(dataDir, "fixture.runs")
	contents, _ := os.ReadFile(path)
	runs, _ := strconv.Atoi(string(contents))
	runs++
	_ = os.WriteFile(path, []byte(strconv.Itoa(runs)), 0o600)
	return runs
}

func lateHealth(dataDir, spawnID string, heartbeat bool) {
	sequence := uint64(0)
	if heartbeat {
		writeEvent("ready", spawnID, sequence)
		sequence++
	}
	waitForRelease(dataDir)
	eventType := "ready"
	if heartbeat {
		eventType = "heartbeat"
	}
	writeEvent(eventType, spawnID, sequence)
	writeEvent("stopping", spawnID, sequence+1)
	writeEvent("stopped", spawnID, sequence+2)
}
