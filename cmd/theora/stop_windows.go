package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/core/fileio"
	"golang.org/x/sys/windows"
)

func stopContext(ctx context.Context, home, id string) (context.Context, func(), error) {
	name, err := fileio.EventName(home, "stop", id)
	if err != nil {
		return nil, nil, err
	}
	h, err := windows.CreateEvent(nil, 0, 0, name)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		windows.CloseHandle(h)
		return nil, nil, fmt.Errorf("Task %s 이미 도는 중", id)
	}
	if err != nil {
		return nil, nil, err
	}
	child, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if fileio.WaitEvent(child, h) == nil {
			cancel()
		}
	}()
	return child, func() { cancel(); <-done; windows.CloseHandle(h) }, nil
}

func signalStop(home, id string) error {
	name, err := fileio.EventName(home, "stop", id)
	if err != nil {
		return err
	}
	h, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, name)
	if err != nil {
		return &apiError{409, fmt.Sprintf("도는 하네스 없음: %s", id)}
	}
	defer windows.CloseHandle(h)
	return windows.SetEvent(h)
}
