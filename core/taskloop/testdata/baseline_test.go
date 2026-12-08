package example

import (
	"os"
	"strings"
	"testing"
	"time"
)

// The base cannot finish until the model receives its first implementer request.
func TestImplementerStarted(t *testing.T) {
	signal, err := os.ReadFile("signal-path")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.After(time.Minute)
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		if _, err := os.Stat(string(signal)); err == nil {
			return
		} else if !os.IsNotExist(err) {
			t.Fatal(err)
		}
		select {
		case <-tick.C:
		case <-deadline:
			t.Fatal("no implementer start signal while checking the base")
		}
	}
}

func TestOld(t *testing.T) {
	t.Log(strings.Repeat("prefix-", 2000))
	if _, err := os.Stat("repaired"); os.IsNotExist(err) || testing.Short() {
		t.Error("pre-existing failure")
	}
}

func TestNew(t *testing.T) {
	if _, err := os.Stat("broken"); err == nil {
		t.Error("candidate regression")
	}
}

// Push the failure outside the handoff tail and the worker's output excerpt.
func TestVerbose(t *testing.T) {
	t.Log(strings.Repeat("output-line-", 1500) + "output-line-1200")
}
