package bridge

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"os"

	"modernc.org/sqlite"
)

// This driver observes real SQLite calls without a production crash hook or
// knowledge of Flow table names. The parent kills only after this acknowledgement.
type crashDriver struct {
	mode  string
	armed bool
}
type crashConn struct {
	driver.Conn
	probe *crashDriver
	inTx  bool
}
type crashTx struct {
	driver.Tx
	conn *crashConn
}

func (d *crashDriver) Open(name string) (driver.Conn, error) {
	c, err := (&sqlite.Driver{}).Open(name)
	if err != nil {
		return nil, err
	}
	return &crashConn{Conn: c, probe: d}, nil
}
func (c *crashConn) BeginTx(ctx context.Context, options driver.TxOptions) (driver.Tx, error) {
	tx, err := c.Conn.(driver.ConnBeginTx).BeginTx(ctx, options)
	if err != nil {
		return nil, err
	}
	c.inTx = true
	return &crashTx{Tx: tx, conn: c}, nil
}

func (c *crashConn) Begin() (driver.Tx, error) {
	tx, err := c.Conn.Begin()
	if err != nil {
		return nil, err
	}
	c.inTx = true
	return &crashTx{Tx: tx, conn: c}, nil
}
func (c *crashConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	result, err := c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
	if err == nil && c.inTx {
		c.probe.stop("middle")
	}
	return result, err
}
func (c *crashConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}
func (tx *crashTx) Commit() error {
	tx.conn.probe.stop("before")
	err := tx.Tx.Commit()
	tx.conn.inTx = false
	if err == nil {
		tx.conn.probe.stop("after")
	}
	return err
}
func (tx *crashTx) Rollback() error {
	tx.conn.inTx = false
	return tx.Tx.Rollback()
}
func (d *crashDriver) stop(mode string) {
	if !d.armed || d.mode != mode {
		return
	}
	if err := json.NewEncoder(os.Stdout).Encode("boundary"); err != nil {
		panic(err)
	}
	// An open parent-owned stdin avoids sleep and runtime deadlock detection.
	var b [1]byte
	_, _ = os.Stdin.Read(b[:])
	panic("parent did not kill crash helper")
}
