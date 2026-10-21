package main

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func (f *uiTestClock) after(delay time.Duration) (<-chan time.Time, func()) {
	alarm := uiTestAlarm{delay, make(chan time.Time, 1), make(chan struct{})}
	f.alarms <- alarm
	return alarm.fire, func() {
		select {
		case <-alarm.stopped:
		default:
			close(alarm.stopped)
		}
	}
}

func (f *uiTestClock) now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.at
}

func (f *uiTestClock) set(seconds int, pid int, ready bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.at = time.Unix(100+int64(seconds), 0)
	f.row = consoleRow{"pid": pid, "next_ready": ready}
}

func (f *uiTestClock) state(context.Context, string) (consoleRow, error) {
	f.mu.Lock()
	row := consoleRow{"pid": f.row["pid"], "next_ready": f.row["next_ready"]}
	f.mu.Unlock()
	f.reads <- row
	return row, nil
}

func caseUIExitOnStateNotice(t *testing.T) {
	c, f, cancel, result := uiExitFixture(t)
	defer cancel()
	expected, err := filepath.EvalSymlinks(runtimePath(c.home, "new.exe"))
	if err != nil {
		t.Fatal(err)
	}
	f.set(0, 10, true)
	c.signals.change(c.home, []string{"run.state"})
	alarm := nextUIAlarm(t, f, 15*time.Second)
	<-f.reads
	c.signals.change(c.home, []string{"events"})
	c.signals.change(c.home+"-other", []string{"run.state"})
	f.set(15, 10, true)
	alarm.fire <- f.now()
	select {
	case next := <-result:
		if next != expected {
			t.Fatal(next)
		}
	case <-contractContext(t).Done():
		row, code, err := c.lifecycle(t.Context(), "/ui/update", consoleTarget{Path: c.home})
		t.Fatalf("no replacement after one notice and fifteen fake seconds: %v %d %v", row, code, err)
	}
	<-f.reads
	select {
	case <-f.reads:
		t.Fatal("unrelated notice read UI state")
	default:
	}
	select {
	case <-alarm.stopped:
	default:
		t.Fatal("timer not stopped on exit")
	}
	t.Log("one run.state notice, one 15s deadline, no further writes: replacement selected; unrelated notices ignored")
}

func caseUIExitStateDeadlineReset(t *testing.T) {
	c, f, cancel, result := uiExitFixture(t)
	defer cancel()
	f.set(0, 10, true)
	c.signals.change(c.home, []string{"run.state"})
	first := nextUIAlarm(t, f, 15*time.Second)
	f.set(5, 11, true)
	c.signals.change(c.home, []string{"run.state"})
	second := nextUIAlarm(t, f, 15*time.Second)
	<-first.stopped
	f.set(10, 11, true)
	c.signals.change(c.home, []string{"run.state"})
	third := nextUIAlarm(t, f, 10*time.Second)
	<-second.stopped
	f.set(20, 11, false)
	third.fire <- f.now()

	for i := 0; i < 4; i++ {
		select {
		case <-f.reads:
		case <-contractContext(t).Done():
			t.Fatal("missing state recheck")
		}
	}
	select {
	case next := <-result:
		t.Fatal("unready child replaced UI", next)
	default:
	}
	cancel()
	select {
	case next := <-result:
		if next != "" {
			t.Fatal(next)
		}
	case <-contractContext(t).Done():
		t.Fatal("cancel did not exit")
	}
	<-third.stopped
}

func nextUIAlarm(t *testing.T, f *uiTestClock, delay time.Duration) uiTestAlarm {
	select {
	case alarm := <-f.alarms:
		if alarm.delay != delay {
			t.Fatal("deadline", alarm.delay, delay)
		}
		return alarm
	case <-contractContext(t).Done():
		t.Fatal("readiness did not schedule one check")
		return uiTestAlarm{}
	}
}

func uiExitFixture(t *testing.T) (*consoleControl, *uiTestClock, context.CancelFunc, <-chan string) {
	ctx, cancel := context.WithCancel(t.Context())
	project := t.TempDir()
	c := newConsoleControl(ctx, project, "", screenSignals(project))
	f := &uiTestClock{reads: make(chan consoleRow, 16), alarms: make(chan uiTestAlarm, 16)}
	f.set(0, 10, false)
	c.now, c.engineState = f.now, f.state
	binary := runtimePath(c.home, "new.exe")
	writeTestFile(t, binary, "new UI")
	writeTestFile(t, runtimePath(c.home, "next"), binary)
	result := make(chan string, 1)
	go func() {
		next, err := consoleUIExitWait(ctx, c, nil, f.after)
		if err != nil {
			result <- "error: " + err.Error()
		} else {
			result <- next
		}
	}()
	t.Cleanup(cancel)
	select {
	case <-f.reads:
	case <-contractContext(t).Done():
		t.Fatal("startup state was not read")
	}
	return c, f, cancel, result
}

type uiTestAlarm struct {
	delay   time.Duration
	fire    chan time.Time
	stopped chan struct{}
}

type uiTestClock struct {
	mu     sync.Mutex
	at     time.Time
	row    consoleRow
	reads  chan consoleRow
	alarms chan uiTestAlarm
}
