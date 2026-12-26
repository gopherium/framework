// SPDX-License-Identifier: Apache-2.0

package dbkit

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
)

// errRawBytes is what Scan answers to a *sql.RawBytes destination.
var errRawBytes = errors.New("dbkit: Scan takes no *sql.RawBytes")

// Rows is a *sql.Rows that gives its slot back exactly once, read within the statement timeout.
type Rows struct {
	*sql.Rows
	ctx         context.Context
	cancel      context.CancelFunc
	releaseSlot func()
	stopExpiry  func() bool
	once        sync.Once
	cause       atomic.Pointer[error]
	finalErr    atomic.Pointer[error]
	isAtEnd     bool
	// txToCheck is the SQLite transaction the rows are read in, and nil elsewhere.
	txToCheck *Tx
	// txErr is why the read in txToCheck failed, or why it could not go on.
	txErr error
}

// newRows wraps rows read under ctx, which cancel ends and releaseSlot frees, and closes them once ctx ends.
func newRows(ctx context.Context, cancel context.CancelFunc, releaseSlot func(), rows *sql.Rows) *Rows {
	r := &Rows{Rows: rows, ctx: ctx, cancel: cancel, releaseSlot: releaseSlot}
	r.stopExpiry = context.AfterFunc(ctx, r.expire)
	return r
}

// Next prepares the next row for Scan and gives the slot back once the last result set ends.
func (r *Rows) Next() bool {
	if r.readRow() {
		return true
	}
	if r.cause.Load() == nil {
		r.isAtEnd = true
	}
	if _, err := r.Columns(); err != nil {
		r.endRead()
	}
	return false
}

// readRow reads the next row, in a SQLite transaction only while it is open, and closes the rows when that fails.
func (r *Rows) readRow() bool {
	if r.txToCheck == nil {
		return r.Rows.Next()
	}
	hasRow := false
	r.txErr = r.txToCheck.runWhileOpen(r.ctx, func() error {
		if hasRow = r.Rows.Next(); hasRow {
			return nil
		}
		return r.Rows.Err()
	})
	if r.txErr != nil {
		_ = r.Rows.Close()
	}
	return hasRow
}

// NextResultSet moves to the next result set and gives the slot back when none follows.
func (r *Rows) NextResultSet() bool {
	if r.Rows.NextResultSet() {
		r.isAtEnd = false
		return true
	}
	r.endRead()
	return false
}

// Scan copies the columns of the current row into dest, refusing a *sql.RawBytes destination.
func (r *Rows) Scan(dest ...any) error {
	if slices.ContainsFunc(dest, isRawBytes) {
		return errRawBytes
	}
	return r.Rows.Scan(dest...)
}

// Close closes the rows and gives the slot back, the first time only.
func (r *Rows) Close() error {
	r.stopExpiry()
	var err error
	r.once.Do(func() {
		isContextOpen := r.ctx.Err() == nil
		err = r.Rows.Close()
		if isContextOpen {
			r.setFinalErr(nil)
		}
		r.release()
	})
	return err
}

// Err returns the error met while reading, marked as a deadline error when the statement deadline stopped it.
func (r *Rows) Err() error {
	if finalErr := r.finalErr.Load(); finalErr != nil {
		return *finalErr
	}
	return r.readErr()
}

// readErr returns the error of the read so far, the end of the statement context included.
func (r *Rows) readErr() error {
	err := cmp.Or(r.txErr, r.Rows.Err())
	if cause := r.cause.Load(); err == nil && cause != nil && !r.isAtEnd {
		err = *cause
	}
	return ended(r.ctx, err)
}

// endRead closes the rows the reader came to the end of, keeping their error, and gives the slot back.
func (r *Rows) endRead() {
	r.stopExpiry()
	r.once.Do(func() {
		_ = r.Rows.Close()
		r.setFinalErr(r.readErr())
		r.release()
	})
}

// expire records the end of the statement context and closes the rows once it ends.
func (r *Rows) expire() {
	cause := r.ctx.Err()
	r.cause.Store(&cause)
	r.once.Do(func() {
		_ = r.Rows.Close()
		r.release()
	})
}

// setFinalErr fixes the error Err reports from now on.
func (r *Rows) setFinalErr(err error) {
	r.finalErr.Store(&err)
}

// release cancels the statement context and gives the slot back.
func (r *Rows) release() {
	r.cancel()
	r.releaseSlot()
}

// Row is the result of QueryRow, holding its slot until Scan.
type Row struct {
	rows *Rows
	err  error
}

// Scan copies the first row into dest and closes the rows.
func (r *Row) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	err := r.scan(dest)
	if closeErr := r.rows.Close(); err == nil {
		err = closeErr
	}
	return err
}

// scan copies the first row into dest.
func (r *Row) scan(dest []any) error {
	if slices.ContainsFunc(dest, isRawBytes) {
		return errRawBytes
	}
	if !r.rows.Next() {
		if err := r.rows.Err(); err != nil {
			return err
		}
		return sql.ErrNoRows
	}
	return r.rows.Scan(dest...)
}

// Err returns the error of the query behind the row.
func (r *Row) Err() error {
	return r.err
}

// isRawBytes reports whether dest is a *sql.RawBytes.
func isRawBytes(dest any) bool {
	_, ok := dest.(*sql.RawBytes)
	return ok
}
