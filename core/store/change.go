package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"sync"

	"github.com/almightie0214/igor-theora/core/fileio"
)

type changeSignal struct {
	event *fileio.Event
	mu    sync.Mutex
	first error
}

func newStore(db *sql.DB, home string) *Store {
	s := &Store{db: db, home: home}
	s.signal.event, s.signal.first = fileio.CreateEvent(home, "store", "", false)
	return s
}

func (s *Store) NotificationError() error {
	s.signal.mu.Lock()
	defer s.signal.mu.Unlock()
	return s.signal.first
}

// WaitChange has one reader per home. Cancel its context and join it before Close.
func (s *Store) WaitChange(ctx context.Context) error {
	s.signal.mu.Lock()
	h, err := s.signal.event, s.signal.first
	s.signal.mu.Unlock()
	if h == nil {
		if err != nil {
			return err
		}
		return os.ErrClosed
	}
	return h.Wait(ctx)
}

func (s *Store) written(err error) error {
	if err != nil {
		return err
	}
	s.signal.mu.Lock()
	defer s.signal.mu.Unlock()
	if s.signal.event != nil {
		signalErr := s.signal.event.Signal()
		if signalErr != nil && s.signal.first == nil {
			s.signal.first = signalErr
		}
	}
	return nil
}

func (s *Store) Close() error {
	err := s.db.Close()
	s.signal.mu.Lock()
	defer s.signal.mu.Unlock()
	if s.signal.event != nil {
		err = errors.Join(err, s.signal.event.Close())
		s.signal.event = nil
	}
	return err
}
