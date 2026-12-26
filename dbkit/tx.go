// SPDX-License-Identifier: Apache-2.0

package dbkit

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"
)

// sqliteTransactionStateCode is the SQLite result code of a BEGIN in a transaction, or of a COMMIT or ROLLBACK in none.
const sqliteTransactionStateCode = 1

// Tx is a transaction of a share that holds one slot until Commit, Rollback or the end of its context.
type Tx struct {
	share      *Share
	ctx        context.Context
	conn       *sql.Conn
	tx         *sql.Tx
	endBegin   context.CancelFunc
	cancel     context.CancelFunc
	stopExpiry func() bool
	once       sync.Once
	// endSignal ends once Commit or Rollback is called.
	endSignal context.Context
	// signalEnd ends endSignal.
	signalEnd context.CancelFunc
	// statementSlot is full while one statement of a SQLite transaction and the check after it run.
	statementSlot chan struct{}
	// needsOpenCheck is whether a statement failed and SQLite has not said since that the transaction is open.
	needsOpenCheck bool
	// isRolledBack is whether SQLite rolled the transaction back by itself, or the check for that ran out of time.
	isRolledBack bool
}

// begin takes a connection within txCtx and starts on it a transaction that only the share rolls back.
func (s *Share) begin(txCtx context.Context, cancel context.CancelFunc) (*Tx, error) {
	conn, err := s.db.Conn(txCtx)
	if err != nil {
		return nil, ended(txCtx, err)
	}
	beginCtx, endBegin := context.WithCancel(context.WithoutCancel(txCtx))
	stopEndBegin := context.AfterFunc(txCtx, endBegin)
	tx, err := conn.BeginTx(beginCtx, nil)
	if !stopEndBegin() && err == nil {
		_ = tx.Rollback()
		err = txCtx.Err()
	}
	if err != nil {
		endBegin()
		_ = conn.Close()
		return nil, ended(txCtx, err)
	}
	t := &Tx{share: s, ctx: txCtx, conn: conn, tx: tx, endBegin: endBegin, cancel: cancel}
	t.endSignal, t.signalEnd = context.WithCancel(context.Background())
	t.statementSlot = make(chan struct{}, 1)
	t.stopExpiry = context.AfterFunc(txCtx, t.expire)
	return t, nil
}

// Exec runs a statement that returns no rows inside the transaction.
func (t *Tx) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return t.share.exec(ctx, t, query, args)
}

// Query runs a query that returns rows inside the transaction, read within the statement timeout.
func (t *Tx) Query(ctx context.Context, query string, args ...any) (*Rows, error) {
	return t.share.query(ctx, t, KindQuery, query, args)
}

// QueryRow runs a query that returns at most one row inside the transaction, read within the statement timeout.
func (t *Tx) QueryRow(ctx context.Context, query string, args ...any) *Row {
	rows, err := t.share.query(ctx, t, KindQueryRow, query, args)
	return &Row{rows: rows, err: err}
}

// runWhileOpen runs statement unless SQLite rolled the transaction back, and checks for that when statement fails.
func (t *Tx) runWhileOpen(ctx context.Context, statement func() error) error {
	if err := t.takeStatementSlot(ctx); err != nil {
		return err
	}
	defer t.releaseStatementSlot()
	if err := t.checkOpen(); err != nil {
		return err
	}
	return t.markRolledBack(statement())
}

// takeStatementSlot waits for the statement that runs, and takes no slot once ctx or the transaction ends.
func (t *Tx) takeStatementSlot(ctx context.Context) error {
	select {
	case t.statementSlot <- struct{}{}:
	case <-t.endSignal.Done():
		return t.endError(ctx)
	case <-ctx.Done():
		return t.endError(ctx)
	}
	err := t.endError(ctx)
	if err != nil {
		t.releaseStatementSlot()
	}
	return err
}

// releaseStatementSlot lets the next statement run.
func (t *Tx) releaseStatementSlot() {
	<-t.statementSlot
}

// endError returns sql.ErrTxDone once the transaction ends, the error of ctx once ctx ended, and nil before.
func (t *Tx) endError(ctx context.Context) error {
	if err := t.expiryError(); err != nil {
		return err
	}
	if t.endSignal.Err() != nil {
		return sql.ErrTxDone
	}
	return ctx.Err()
}

// expiryError returns sql.ErrTxDone with the error of the transaction's context once that ended, and nil before.
func (t *Tx) expiryError() error {
	if err := contextEndError(t.ctx); err != nil {
		return fmt.Errorf("%w: %w", sql.ErrTxDone, err)
	}
	return nil
}

// markRolledBack returns the error of a statement, marked when the failure made SQLite roll the transaction back.
func (t *Tx) markRolledBack(err error) error {
	if err == nil {
		return nil
	}
	t.needsOpenCheck = true
	if errors.Is(t.checkOpen(), ErrTransactionRolledBack) {
		return fmt.Errorf("%w: %w", ErrTransactionRolledBack, err)
	}
	return err
}

// checkOpen returns nil while the transaction is open, asking SQLite with a BEGIN when a failure left that in doubt.
func (t *Tx) checkOpen() error {
	if t.isRolledBack {
		return ErrTransactionRolledBack
	}
	if !t.needsOpenCheck {
		return nil
	}
	if err := t.expiryError(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(t.ctx, t.share.statementTimeout)
	defer cancel()
	_, err := t.tx.ExecContext(ctx, "BEGIN")
	if isTransactionStateError(err) {
		t.needsOpenCheck = false
		return nil
	}
	if err == nil || ctx.Err() != nil {
		t.isRolledBack = true
		return ErrTransactionRolledBack
	}
	return err
}

// isTransactionStateError reports whether err is SQLite's answer to a BEGIN in a transaction, or to its end in none.
func isTransactionStateError(err error) bool {
	var sqliteErr interface{ Code() int }
	return errors.As(err, &sqliteErr) && sqliteErr.Code() == sqliteTransactionStateCode
}

// Commit commits the transaction and gives its slot back, or rolls it back once SQLite did or its context has ended.
func (t *Tx) Commit() error {
	t.signalEnd()
	t.statementSlot <- struct{}{}
	defer t.releaseStatementSlot()
	if t.isRolledBack {
		if err := t.finish(t.tx.Rollback); err != nil {
			return fmt.Errorf("%w: %w", ErrTransactionRolledBack, err)
		}
		return ErrTransactionRolledBack
	}
	err := t.finish(t.tx.Commit)
	if t.share.engine == SQLite && isTransactionStateError(err) {
		return fmt.Errorf("%w: %w", ErrTransactionRolledBack, err)
	}
	return err
}

// Rollback rolls the transaction back unless SQLite already did, and gives its slot back, the first time only.
func (t *Tx) Rollback() error {
	t.signalEnd()
	err := t.finish(t.tx.Rollback)
	if t.share.engine == SQLite && isTransactionStateError(err) {
		return nil
	}
	return err
}

// finish ends the transaction with end within its context, or abandons it when the context has ended.
func (t *Tx) finish(end func() error) error {
	if !t.stopExpiry() {
		t.once.Do(t.abandon)
		return fmt.Errorf("%w: %w", sql.ErrTxDone, t.ctx.Err())
	}
	stopEndBegin := context.AfterFunc(t.ctx, t.endBegin)
	err := ended(t.ctx, end())
	stopEndBegin()
	t.once.Do(t.release)
	return err
}

// expire abandons the transaction once its context ends.
func (t *Tx) expire() {
	t.once.Do(t.abandon)
}

// abandon rolls the transaction back within one statement timeout and releases it.
func (t *Tx) abandon() {
	cut := time.AfterFunc(t.share.statementTimeout, t.endBegin)
	_ = t.tx.Rollback()
	cut.Stop()
	t.release()
}

// release returns the connection to the pool, cancels the transaction contexts and gives the slot back.
func (t *Tx) release() {
	_ = t.conn.Close()
	t.endBegin()
	t.cancel()
	t.share.release()
}
