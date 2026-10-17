package main

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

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

func (f *uiTestClock) now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.at
}

func (f *uiTestClock) state(context.Context, string) (consoleRow, error) {
	f.mu.Lock()
	row := consoleRow{"pid": f.row["pid"], "next_ready": f.row["next_ready"]}
	f.mu.Unlock()
	f.reads <- row
	return row, nil
}

func (f *uiTestClock) set(seconds int, pid int, ready bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.at = time.Unix(100+int64(seconds), 0)
	f.row = consoleRow{"pid": pid, "next_ready": ready}
}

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

func uiExitFixture(t *testing.T) (*consoleControl, *uiTestClock, context.CancelFunc, <-chan string) {
	ctx, cancel := context.WithCancel(t.Context())
	project := consoleLinkedProject(t, t.TempDir())
	c := newConsoleControl(ctx, project, "", screenSignals(project))
	f := &uiTestClock{reads: make(chan consoleRow, 16), alarms: make(chan uiTestAlarm, 16)}
	f.set(0, 10, false)
	c.now, c.engineState = f.now, f.state
	binary := runtimePath(c.project, "new.exe")
	writeTestFile(t, binary, "new UI")
	writeTestFile(t, runtimePath(c.project, "next"), binary)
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
	case <-time.After(5 * time.Second):
		t.Fatal("startup state was not read")
	}
	return c, f, cancel, result
}

func nextUIAlarm(t *testing.T, f *uiTestClock, delay time.Duration) uiTestAlarm {
	select {
	case alarm := <-f.alarms:
		if alarm.delay != delay {
			t.Fatal("deadline", alarm.delay, delay)
		}
		return alarm
	case <-time.After(5 * time.Second):
		t.Fatal("readiness did not schedule one check")
		return uiTestAlarm{}
	}
}

func TestUIExitOnStateNotice(t *testing.T) {
	c, f, cancel, result := uiExitFixture(t)
	defer cancel()
	expected, err := filepath.EvalSymlinks(runtimePath(c.project, "new.exe"))
	if err != nil {
		t.Fatal(err)
	}
	f.set(0, 10, true)
	c.signals.change(c.project, []string{"run.state"})
	alarm := nextUIAlarm(t, f, 15*time.Second)
	<-f.reads
	c.signals.change(c.project, []string{"events"})
	c.signals.change(c.project+"-other", []string{"run.state"})
	f.set(15, 10, true)
	alarm.fire <- f.now()
	select {
	case next := <-result:
		if next != expected {
			t.Fatal(next)
		}
	case <-time.After(5 * time.Second):
		row, code, err := c.lifecycle(t.Context(), "/ui/update")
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

func TestUIExitStateDeadlineReset(t *testing.T) {
	c, f, cancel, result := uiExitFixture(t)
	defer cancel()
	f.set(0, 10, true)
	c.signals.change(c.project, []string{"run.state"})
	first := nextUIAlarm(t, f, 15*time.Second)
	f.set(5, 11, true)
	c.signals.change(c.project, []string{"run.state"})
	second := nextUIAlarm(t, f, 15*time.Second)
	<-first.stopped
	f.set(10, 11, true)
	c.signals.change(c.project, []string{"run.state"})
	third := nextUIAlarm(t, f, 10*time.Second)
	<-second.stopped
	f.set(20, 11, false)
	third.fire <- f.now()
	// The scheduled recheck must revalidate readiness, not blindly replace UI.
	for i := 0; i < 4; i++ {
		select {
		case <-f.reads:
		case <-time.After(5 * time.Second):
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
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not exit")
	}
	<-third.stopped
}

func TestConsoleNoticeInvalidProject(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	writeTestFile(t, file, "not a directory")
	signals := newConsoleSignals()
	for _, project := range []string{"relative", filepath.Join(t.TempDir(), "missing"), file} {
		changes, remove, err := signals.subscribeChanges(project, []string{"run.state"})
		if err == nil || changes != nil || remove != nil || len(signals.notices) != 0 {
			t.Fatalf("invalid project %q registered a subscriber: %v", project, err)
		}
	}
}

func TestUIExitExplicitAndServerEnd(t *testing.T) {
	for _, manual := range []bool{true, false} {
		ctx, cancel := context.WithCancel(t.Context())
		c := newConsoleControl(ctx, t.TempDir(), "", newConsoleSignals())
		c.engineState = func(context.Context, string) (consoleRow, error) { return consoleRow{}, nil }
		done := make(chan error, 1)
		failure := errors.New("server stopped")
		if manual {
			c.exit <- "manual UI"
		} else {
			done <- failure
		}
		next, err := consoleUIExit(ctx, c, done)
		cancel()
		if manual && (next != "manual UI" || err != nil) || !manual && !errors.Is(err, failure) {
			t.Fatal(next, err)
		}
	}
}
