package fileio_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestEventWithIdleReader(t *testing.T) {
	home := testdir.New(t)
	if err := os.Mkdir(filepath.Join(home, "data"), 0700); err != nil {
		t.Fatal(err)
	}
	reader, err := fileio.CreateEvent(home, "store", "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	sender, err := fileio.OpenEventSender(home, "store", "")
	if err != nil {
		t.Fatal(err)
	}
	defer sender.Close()

	// Commits keep succeeding even while the console is absent or busy.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		for range 128 << 10 {
			if err := sender.Signal(); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("writer blocked while console was idle")
	}
	if err := reader.Wait(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestExclusiveEventOwner(t *testing.T) {
	home := testdir.New(t)
	if err := os.Mkdir(filepath.Join(home, "data"), 0700); err != nil {
		t.Fatal(err)
	}
	first, err := fileio.CreateEvent(home, "stop", "T-1", true)
	if err != nil {
		t.Fatal(err)
	}
	second, err := fileio.CreateEvent(home, "stop", "T-1", true)
	if second != nil {
		second.Close()
	}
	if !errors.Is(err, os.ErrExist) {
		t.Fatal("duplicate owner", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if sender, err := fileio.OpenEventSender(home, "stop", "T-1"); err == nil {
		sender.Close()
		t.Fatal("sender opened an inactive event")
	}
	next, err := fileio.CreateEvent(home, "stop", "T-1", true)
	if err != nil {
		t.Fatal(err)
	}
	next.Close()
}
