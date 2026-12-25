package taskloop

import (
	"context"
	"errors"
	"os"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

func stopContext(ctx context.Context, home, id string) (context.Context, func(), error) {
	event, err := fileio.CreateEvent(home, "stop", id, true)
	if errors.Is(err, os.ErrExist) {
		return nil, nil, lang.Errorf("Task %s 이미 도는 중", id)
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
