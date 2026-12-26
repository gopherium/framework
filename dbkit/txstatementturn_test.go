// SPDX-License-Identifier: Apache-2.0

package dbkit_test

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"runtime"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gopherium/framework/dbkit"
)

// callWaitLimit is the longest a test waits for a call to reach the driver.
const callWaitLimit = 10 * time.Second

// waitForCall waits until the driver received call and fails t when it never does.
func waitForCall(t *testing.T, fake *fakeDriver, call string) {
	t.Helper()
	deadline := time.Now().Add(callWaitLimit)
	for !slices.Contains(fake.log(), call) {
		if time.Now().After(deadline) {
			t.Fatalf("driver calls = %v after %v, want %q", fake.log(), callWaitLimit, call)
		}
		runtime.Gosched()
	}
}

// receiveError returns the error callErr receives and fails t when none arrives in time.
func receiveError(t *testing.T, call string, callErr <-chan error) error {
	t.Helper()
	select {
	case err := <-callErr:
		return err
	case <-time.After(callWaitLimit):
		t.Fatalf("%s still runs after %v, want it to return", call, callWaitLimit)
		return nil
	}
}

// startCall runs call on a new goroutine and returns, once the goroutine runs, the channel the error arrives on.
func startCall(call func() error) <-chan error {
	started, callErr := make(chan struct{}), make(chan error, 1)
	go func() {
		close(started)
		callErr <- call()
	}()
	<-started
	return callErr
}

func TestNoStatementRunsBetweenAFailureAndItsCheck(t *testing.T) {
	t.Parallel()

	failures := []struct {
		name     string
		kind     shareKind
		fail     func(fake *fakeDriver)
		hold     func(fake *fakeDriver) chan struct{}
		heldCall string
	}{
		{"a failed statement", shareKinds[0], func(fake *fakeDriver) { fake.fail(shareRead) },
			func(fake *fakeDriver) chan struct{} { return fake.hold(openCheck) }, "exec " + openCheck},
		{"failed rows", shareKinds[1], func(fake *fakeDriver) { fake.failRows(shareRead) },
			func(fake *fakeDriver) chan struct{} { return fake.holdRows(shareRead) }, "read " + shareRead},
	}
	for _, failure := range failures {
		t.Run(failure.name, func(t *testing.T) {
			t.Parallel()
			for range 50 {
				share, fake := shareOpen(t, dbkit.SQLite, shareOptions(1))
				failure.fail(fake)
				gate := failure.hold(fake)
				tx := shareMustBegin(t, share)
				failedErr := startCall(func() error { return failure.kind.run(context.Background(), tx, shareRead) })
				waitForCall(t, fake, failure.heldCall)

				execErr := startCall(func() error {
					return shareExec(context.Background(), tx, shareSwapped, "a", "b")
				})
				close(gate)

				assertRolledBack(t, failure.name, <-failedErr)
				assertSameError(t, "the other Exec()", <-execErr, dbkit.ErrTransactionRolledBack)
				if fake.saw("exec", shareSwappedOnSQLite) {
					t.Fatalf("driver calls = %v, want none of the other statement", fake.log())
				}
				assertSameError(t, "Rollback()", tx.Rollback(), nil)
			}
		})
	}
}

func TestCommitWaitsForTheCheckOfAFailedStatement(t *testing.T) {
	t.Parallel()

	for range 50 {
		share, fake := shareOpen(t, dbkit.SQLite, shareOptions(1))
		fake.fail(shareRead)
		gate := fake.hold(openCheck)
		tx := shareMustBegin(t, share)
		failedErr := startCall(func() error { return shareExec(context.Background(), tx, shareRead) })
		waitForCall(t, fake, "exec "+openCheck)

		commitErr := startCall(tx.Commit)
		runtime.Gosched()
		close(gate)

		assertRolledBack(t, "Exec()", <-failedErr)
		assertSameError(t, "Commit()", <-commitErr, dbkit.ErrTransactionRolledBack)
	}
}

func TestAStatementStopsItsWaitForTheRunningOne(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		end  func(tx *dbkit.Tx, cancelStatement context.CancelFunc)
		want error
	}{
		{"its context is cancelled", func(_ *dbkit.Tx, cancelStatement context.CancelFunc) { cancelStatement() },
			context.Canceled},
		{"Commit is called", func(tx *dbkit.Tx, _ context.CancelFunc) { startCall(tx.Commit) }, sql.ErrTxDone},
		{"Rollback is called", func(tx *dbkit.Tx, _ context.CancelFunc) { startCall(tx.Rollback) }, sql.ErrTxDone},
		{"the transaction times out", func(*dbkit.Tx, context.CancelFunc) { time.Sleep(shareStatementTimeout) },
			sql.ErrTxDone},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				opts := shareOptions(1)
				opts.TransactionTimeout = shareStatementTimeout / 2
				share, fake := shareOpen(t, dbkit.SQLite, opts)
				gate := fake.holdPast(shareRead)
				tx := shareMustBegin(t, share)
				runningErr := startCall(func() error { return shareExec(context.Background(), tx, shareRead) })
				synctest.Wait()
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				waitingErr := startCall(func() error { return shareExec(ctx, tx, shareSwapped, "a", "b") })
				synctest.Wait()

				c.end(tx, cancel)

				synctest.Wait()
				select {
				case err := <-waitingErr:
					if !errors.Is(err, c.want) {
						t.Errorf("Exec() error = %v, want it to match %v", err, c.want)
					}
				default:
					t.Error("Exec() still waits for the running statement, want it to return")
				}
				close(gate)
				<-runningErr
				_ = tx.Rollback()
			})
		})
	}
}

func TestAStatementWhoseTurnComesAsCommitStartsDoesNotRun(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))

	synctest.Test(t, func(t *testing.T) {
		share, fake := shareOpen(t, dbkit.SQLite, shareOptions(1))
		gate := fake.hold(shareRead)
		tx := shareMustBegin(t, share)
		commitErr := startCall(func() error {
			if err := shareExec(context.Background(), tx, shareRead); err != nil {
				return err
			}
			return tx.Commit()
		})
		synctest.Wait()
		waitingErr := startCall(func() error { return shareExec(context.Background(), tx, shareSwapped, "a", "b") })
		synctest.Wait()

		close(gate)

		assertSameError(t, "Commit()", <-commitErr, nil)
		assertSameError(t, "the waiting Exec()", <-waitingErr, sql.ErrTxDone)
		wantCalls(t, fake, "begin", "exec "+shareRead, "commit")
	})
}

func TestAStatementOnAnEndedContextSendsNothing(t *testing.T) {
	t.Parallel()

	share, fake := shareOpen(t, dbkit.SQLite, shareOptions(1))
	tx := shareMustBegin(t, share)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	for range 20 {
		assertSameError(t, "Exec()", shareExec(ctx, tx, shareRead), context.Canceled)
	}

	wantCalls(t, fake, "begin")
}

// scannerFunc is a Scan destination that runs a function for the value it receives.
type scannerFunc func()

// Scan runs the function.
func (f scannerFunc) Scan(any) error {
	f()
	return nil
}

func TestAStatementInAScannerEndsWhenAnotherGoroutineCommits(t *testing.T) {
	t.Parallel()

	uses := []struct {
		name string
		use  func(t *testing.T, tx *dbkit.Tx) func() error
	}{
		{"Exec", func(_ *testing.T, tx *dbkit.Tx) func() error {
			return func() error { return shareExec(context.Background(), tx, shareSwapped, "a", "b") }
		}},
		{"Next", func(t *testing.T, tx *dbkit.Tx) func() error {
			otherRows := shareMustQuery(t, tx)
			return func() error {
				if otherRows.Next() {
					return nil
				}
				return otherRows.Err()
			}
		}},
	}
	for _, c := range uses {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			share, fake := shareOpen(t, dbkit.SQLite, shareOptions(1))
			fake.quiet = true
			fake.answer(math.MaxInt)
			tx := shareMustBegin(t, share)
			rows := shareMustQuery(t, tx)
			if !rows.Next() {
				t.Fatalf("Next() = false with the error %v, want a row", rows.Err())
			}
			use := c.use(t, tx)
			var useErr error
			var commitErr <-chan error

			scanErr := startCall(func() error {
				return rows.Scan(scannerFunc(func() {
					commitErr = startCall(tx.Commit)
					for useErr == nil {
						useErr = use()
					}
				}))
			})

			assertSameError(t, "Scan()", receiveError(t, "Scan()", scanErr), nil)
			assertSameError(t, "Commit()", receiveError(t, "Commit()", commitErr), nil)
			assertSameError(t, c.name+"() in the scanner", useErr, sql.ErrTxDone)
			txControlAssertFreeSlot(t, share)
		})
	}
}
