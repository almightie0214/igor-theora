package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"sort"
	"sync"

	"modernc.org/sqlite"
)

var commitNotifier func(string, []string)

// Process-wide, for stores opened afterwards; call once before concurrent Open. A nil callback disables hooks.
// Callbacks run outside SQLite and must not Close the notifying Store; Close waits for them.
func SetCommitNotifier(fn func(dbPath string, tables []string)) { commitNotifier = fn }

// DataVersion detects commits made outside this Store's sole connection.
func (s *Store) DataVersion(ctx context.Context) (int64, error) {
	var version int64
	err := s.db.QueryRowContext(ctx, "PRAGMA data_version").Scan(&version)
	return version, err
}

type changes struct {
	mu      sync.Mutex
	closed  bool
	err     error
	pending map[string]bool // Touched only on the Store's sole connection.
	wake    chan struct{}
	stop    chan struct{}
	done    chan error
	notify  func(string, []string)
	path    string
}

type changeConnector struct {
	driver.Connector
	changes *changes
}

// Embed these so the wrapper keeps database/sql context, cancellation and validation paths.
type changeDriverConn interface {
	driver.Conn
	driver.ConnBeginTx
	driver.ConnPrepareContext
	driver.ExecerContext
	driver.QueryerContext
	driver.Pinger
	driver.SessionResetter
	driver.Validator
	sqlite.HookRegisterer
}

type changeConn struct{ changeDriverConn }

func (c *changeConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	wrapped := &changeConn{conn.(changeDriverConn)}
	if c.changes == nil {
		return wrapped, nil
	}
	tables := make(map[string]bool)
	wrapped.RegisterPreUpdateHook(func(d sqlite.SQLitePreUpdateData) { tables[d.TableName] = true })
	wrapped.RegisterRollbackHook(func() { clear(tables) })
	wrapped.RegisterCommitHook(func() int32 {
		for table := range tables {
			c.changes.pending[table] = true
		}
		clear(tables)
		select {
		case c.changes.wake <- struct{}{}:
		default:
		}
		return 0
	})
	return wrapped, nil
}

func (c *changeConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	before, err := c.schemaVersion(ctx)
	if err != nil {
		return nil, err
	}
	result, err := c.changeDriverConn.ExecContext(ctx, query, args)
	if err != nil {
		return result, err
	}
	after, err := c.schemaVersion(ctx)
	if err == nil && before != after {
		// Bypass the wrapper: the first ANALYZE can itself create sqlite_stat1.
		_, err = c.changeDriverConn.ExecContext(ctx, "ANALYZE", nil)
	}
	return result, err
}

func (c *changeConn) schemaVersion(ctx context.Context) (driver.Value, error) {
	rows, err := c.changeDriverConn.QueryContext(ctx, "PRAGMA schema_version", nil)
	if err != nil {
		return nil, err
	}
	values := make([]driver.Value, 1)
	err = rows.Next(values)
	return values[0], errors.Join(err, rows.Close())
}

func (c *changeConn) Close() error {
	c.RegisterPreUpdateHook(nil)
	c.RegisterCommitHook(nil)
	c.RegisterRollbackHook(nil)
	return c.changeDriverConn.Close()
}

func openChanges(dsn, path string) (*Store, error) {
	connector, err := sqlite.NewConnector(dsn)
	if err != nil {
		return nil, err
	}
	s := &Store{}
	if commitNotifier != nil {
		s.changes = &changes{pending: make(map[string]bool), wake: make(chan struct{}, 1),
			stop: make(chan struct{}), done: make(chan error, 1), notify: commitNotifier, path: path}
	}
	s.db = sql.OpenDB(&changeConnector{connector, s.changes})
	s.db.SetMaxOpenConns(1)
	s.db.SetMaxIdleConns(1)
	if s.changes != nil {
		go s.changes.run(s.db)
	}
	return s, nil
}

func (c *changes) close(db *sql.DB) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		close(c.stop)
		c.err = errors.Join(<-c.done, db.Close())
		c.closed = true
	}
	return c.err
}

func (c *changes) run(db *sql.DB) {
	var err error
	for {
		select {
		case <-c.wake:
			err = errors.Join(err, c.send(db))
		case <-c.stop:
			c.done <- errors.Join(err, c.send(db))
			return
		}
	}
}

func (c *changes) send(db *sql.DB) error {
	conn, err := db.Conn(context.Background())
	if err != nil {
		return err
	}
	// Take pending before releasing the connection, or a later commit can name tables readers cannot yet see.
	tables := make([]string, 0, len(c.pending))
	for table := range c.pending {
		tables = append(tables, table)
	}
	clear(c.pending)
	err = conn.Close()
	if len(tables) != 0 {
		sort.Strings(tables)
		c.notify(c.path, tables)
	}
	return err
}
