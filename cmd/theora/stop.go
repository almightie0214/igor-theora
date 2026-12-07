package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/almightie0214/igor-theora/core/fileio"
)

func stopContext(ctx context.Context, home, id string) (context.Context, func(), error) {
	event, err := fileio.CreateEvent(home, "stop", id, true)
	if errors.Is(err, os.ErrExist) {
		return nil, nil, fmt.Errorf("Task %s 이미 도는 중", id)
	}
	if err != nil {
		return nil, nil, err
	}
	child, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if event.Wait(child) == nil {
			cancel()
		}
	}()
	return child, func() { cancel(); <-done; event.Close() }, nil
}

func signalStop(home, id string) error {
	event, err := fileio.OpenEventSender(home, "stop", id)
	if err != nil {
		return &apiError{409, fmt.Sprintf("도는 하네스 없음: %s", id)}
	}
	defer event.Close()
	return event.Signal()
}
