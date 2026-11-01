package main

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/engine"
)

func TestJevNotice(t *testing.T) {
	f := newJevFixture(t)
	f.judge.settings.MonthlyUSDCap = 1
	ctx := contractContext(t)
	p := newPushStore(f.home)
	signals := newConsoleSignals(ctx)
	control := newConsoleControl(ctx, f.paths[0], "", signals)
	control.push = p
	watch := &pushWatchCase{t: t, ctx: ctx, control: control, ticks: make(chan time.Time), arrived: make(chan struct{}), release: make(chan struct{})}
	control.engineState = func(ctx context.Context, _ string) (consoleRow, error) {
		select {
		case watch.arrived <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		select {
		case <-watch.release:
			return consoleRow{}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	marker, remove, err := signals.subscribeChanges(f.paths[0], []string{"judge-wire-mark"})
	designOK(t, err)
	defer remove()
	stopHub, err := startChangeHub(ctx, f.paths[0], signals)
	designOK(t, err)
	defer stopHub()
	cancel, done := watch.start()
	defer watch.stop(cancel, done)
	watch.next()
	call := func() error {
		_, err := f.call(ctx)
		sendChange(f.paths[0], []string{"judge-wire-mark"})
		waitPushSignal(t, ctx, marker)
		watch.tick()
		return err
	}
	f.usage(t, f.projects[0], 449999)
	f.usage(t, f.projects[1], 450000)
	err = call()
	designOK(t, err)
	if got := pushWatchData(t, p); got.Seq != 0 {
		t.Fatal("rounded cost warned early", got)
	}
	f.usage(t, f.projects[0], 1000)
	t.Run("source home", func(t *testing.T) {
		private := t.TempDir()
		t.Setenv("HOME", private)
		t.Setenv("USERPROFILE", private)
		_, err := f.call(ctx)
		designOK(t, err)
	})
	sendChange(f.paths[0], []string{"judge-wire-mark"})
	waitPushSignal(t, ctx, marker)
	watch.tick()
	before := pushWatchData(t, p)
	if before.Seq != 1 || before.Journal[0].Key != "jev-warning:2026-06" {
		t.Fatal("PC sum event", before)
	}
	err = call()
	designOK(t, err)
	if got := pushWatchData(t, newPushStore(f.home)); !reflect.DeepEqual(got, before) {
		t.Fatal("reopen duplicated event", got)
	}
	f.at = time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	err = call()
	designOK(t, err)
	if got := pushWatchData(t, p); !reflect.DeepEqual(got, before) {
		t.Fatal("old month warned again", got)
	}
	f.usage(t, f.projects[1], 1000000)
	f.judge.settings.MonthlyUSDCap = 0
	err = call()
	designOK(t, err)
	if got := pushWatchData(t, p); !reflect.DeepEqual(got, before) {
		t.Fatal("unlimited cap warned", got)
	}
	f.judge.settings.MonthlyUSDCap = 1
	err = call()
	if !errors.Is(err, engine.ErrJudgeOff) {
		t.Fatal("cap did not stop request", err)
	}
	after := pushWatchData(t, p)
	if after.Seq != 2 || after.Journal[1].Key != "jev-warning:2026-07" {
		t.Fatal("next UTC month lost", after)
	}
	writeTestFile(t, filepath.Join(f.home, "projects.json"), `[]`)
	err = call()
	designOK(t, err)
	if got := pushWatchData(t, p); !reflect.DeepEqual(got, after) {
		t.Fatal("unregistration rewrote notice", got)
	}
}
