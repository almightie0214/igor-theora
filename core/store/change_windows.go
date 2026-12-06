package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"sync"

	"github.com/almightie0214/igor-theora/core/fileio"
	"golang.org/x/sys/windows"
)

type changeSignal struct {
	handle windows.Handle
	mu     sync.Mutex
	first  error
}

func newStore(db *sql.DB, home string) *Store {
	s := &Store{db: db, home: home}
	name, err := fileio.EventName(home, "store", "")
	if err == nil {
		s.signal.handle, err = windows.CreateEvent(nil, 0, 0, name)
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			err = nil
		}
	}
	s.signal.first = err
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
	h, err := s.signal.handle, s.signal.first
	s.signal.mu.Unlock()
	if h == 0 {
		if err != nil {
			return err
		}
		return os.ErrClosed
	}
	return fileio.WaitEvent(ctx, h)
}

func (s *Store) written(err error) error {
	if err != nil {
		return err
	}
	s.signal.mu.Lock()
	defer s.signal.mu.Unlock()
	if s.signal.handle != 0 {
		signalErr := windows.SetEvent(s.signal.handle)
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
	if s.signal.handle != 0 {
		err = errors.Join(err, windows.CloseHandle(s.signal.handle))
		s.signal.handle = 0
	}
	return err
}
