//go:build theora_fixture && windows

package bridge

import (
	"strings"
	"testing"
	"time"
)

func TestSessionObservationFailureRetriesWithoutWake(t *testing.T) {
	f := newSessionFixture(t)
	db := f.server.runtime.database
	if _, err := db.Exec(`ALTER TABLE flow_execution_operations RENAME TO temporarily_unavailable_operations`); err != nil {
		t.Fatal(err)
	}
	f.server.development.signal.wake()
	waitSessionObservation(t, f, func(o sessionObservation) bool {
		return strings.Contains(o.AdmissionError, "flow_execution_operations")
	})
	if _, err := db.Exec(`ALTER TABLE temporarily_unavailable_operations RENAME TO flow_execution_operations`); err != nil {
		t.Fatal(err)
	}
	// Restoring the owner read is deliberately not accompanied by a wake.
	waitSessionObservation(t, f, func(o sessionObservation) bool { return o.AdmissionError == "" })
}

func TestSessionFullCapacityStillObservesOwners(t *testing.T) {
	f := newSessionFixture(t)
	if _, err := f.server.runtime.database.Exec(`ALTER TABLE flow_execution_operations RENAME TO temporarily_unavailable_operations`); err != nil {
		t.Fatal(err)
	}
	_, _, err := f.server.development.dispatch(t.Context(), 0)
	if err == nil || !strings.Contains(err.Error(), "flow_execution_operations") {
		t.Fatal("full capacity skipped owner observation", err)
	}
}

func waitSessionObservation(t *testing.T, f *sessionFixture, ready func(sessionObservation) bool) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if ready(f.server.development.observe()) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("session observation did not recover", f.server.development.observe())
}
