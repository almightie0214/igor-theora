package taskloop

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/store"
)

func stopContext(ctx context.Context, home, id string, db *store.Store) (context.Context, func(), error) {
	event, err := fileio.CreateEvent(home, "stop", id, true)
	if errors.Is(err, os.ErrExist) {
		return nil, nil, fmt.Errorf("Task %s 이미 도는 중", id)
	}
	if err != nil {
		return nil, nil, err
	}
	child, cancel := context.WithCancelCause(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if event.Wait(child) == nil {
			cancel(db.StopCause(id))
		}
	}()
	return child, func() { cancel(nil); <-done; event.Close() }, nil
}
