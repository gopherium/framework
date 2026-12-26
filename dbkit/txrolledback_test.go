// SPDX-License-Identifier: Apache-2.0

package dbkit_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gopherium/framework/dbkit"
)

const (
	// openCheck is the statement a share sends after a failure to learn whether SQLite kept the transaction open.
	openCheck = "BEGIN"
	// sqliteErrorCode is the SQLite result code of a BEGIN inside a transaction, or of a COMMIT or ROLLBACK outside one.
	sqliteErrorCode fakeCodeError = 1
	// sqliteInterruptCode is the SQLite result code of every statement sent while an interrupted connection reads rows.
	sqliteInterruptCode fakeCodeError = 9
)

// assertRolledBack fails t unless err matches the rolled back error.
func assertRolledBack(t *testing.T, call string, err error) {
	t.Helper()
	if !errors.Is(err, dbkit.ErrTransactionRolledBack) {
		t.Errorf("%s error = %v, want it to match %v", call, err, dbkit.ErrTransactionRolledBack)
	}
}

// assertSameError fails t unless err is want itself, not wrapped.
func assertSameError(t *testing.T, call string, err, want error) {
	t.Helper()
	if err != want {
		t.Errorf("%s error = %v, want %v as it is", call, err, want)
	}
}

// openCheckCount returns how many times the driver received openCheck.
func openCheckCount(fake *fakeDriver) int {
	count := 0
	for _, call := range fake.log() {
		if call == "exec "+openCheck {
			count++
		}
	}
	return count
}

// beginFailingWrite starts a SQLite transaction whose driver fails shareWrite and answers checkErr to openCheck.
func beginFailingWrite(t *testing.T, checkErr error) (*dbkit.Share, *dbkit.Tx, *fakeDriver) {
	t.Helper()
	share, fake := shareOpen(t, dbkit.SQLite, shareOptions(1))
	fake.fail("INSERT INTO t VALUES (?1)")
	fake.failWith(openCheck, checkErr)
	return share, shareMustBegin(t, share), fake
}

func TestErrTransactionRolledBackTellsWhatToDo(t *testing.T) {
	t.Parallel()

	want := "dbkit: SQLite rolled the transaction back, start a new one with Begin"
	if got := dbkit.ErrTransactionRolledBack.Error(); got != want {
		t.Errorf("ErrTransactionRolledBack = %q, want %q", got, want)
	}
}

func TestATransactionSQLiteRolledBackRejectsEveryLaterStatement(t *testing.T) {
	t.Parallel()

	for _, kind := range shareKinds {
		t.Run(kind.name, func(t *testing.T) {
			t.Parallel()
			share, tx, fake := beginFailingWrite(t, nil)

			err := kind.run(t.Context(), tx, shareWrite, 1)

			assertRolledBack(t, kind.name, err)
			if !errors.Is(err, fakeBroken) {
				t.Errorf("%s error = %v, want it to match the driver's %v too", kind.name, err, fakeBroken)
			}
			for _, laterKind := range shareKinds {
				assertSameError(t, "a later "+laterKind.name, laterKind.run(t.Context(), tx, shareRead),
					dbkit.ErrTransactionRolledBack)
			}
			assertSameError(t, "Rollback()", tx.Rollback(), nil)
			wantCalls(t, fake, "begin", kind.op+" INSERT INTO t VALUES (?1)", "exec "+openCheck, "rollback")
			txControlAssertFreeSlot(t, share)
		})
	}
}

func TestAFailureThatLeavesTheTransactionOpenChangesNothing(t *testing.T) {
	t.Parallel()

	for _, kind := range shareKinds {
		t.Run(kind.name, func(t *testing.T) {
			t.Parallel()
			share, tx, fake := beginFailingWrite(t, sqliteErrorCode)

			assertSameError(t, kind.name, kind.run(t.Context(), tx, shareWrite, 1), fakeBroken)
			assertSameError(t, "a later "+kind.name, kind.run(t.Context(), tx, shareRead), nil)
			assertSameError(t, "Commit()", tx.Commit(), nil)

			if count := openCheckCount(fake); count != 1 || !fake.saw(kind.op, shareRead) {
				t.Errorf("driver calls = %v, want one %s and the later statement", fake.log(), openCheck)
			}
			txControlAssertFreeSlot(t, share)
		})
	}
}

func TestACheckWithNoAnswerIsRepeatedBeforeTheNextStatement(t *testing.T) {
	t.Parallel()

	answers := []struct {
		name     string
		checkErr error
		want     error
	}{
		{"rolled back", nil, dbkit.ErrTransactionRolledBack},
		{"open", sqliteErrorCode, nil},
	}
	for _, answer := range answers {
		t.Run(answer.name, func(t *testing.T) {
			t.Parallel()
			share, tx, fake := beginFailingWrite(t, sqliteInterruptCode)

			assertSameError(t, "the failed Exec()", shareExec(t.Context(), tx, shareWrite, 1), fakeBroken)
			assertSameError(t, "Exec() with no answer", shareExec(t.Context(), tx, shareRead), sqliteInterruptCode)
			if fake.saw("exec", shareRead) {
				t.Errorf("driver calls = %v, want no statement before the check has an answer", fake.log())
			}
			fake.failWith(openCheck, answer.checkErr)
			assertSameError(t, "Exec() with an answer", shareExec(t.Context(), tx, shareRead), answer.want)

			if got, want := fake.saw("exec", shareRead), answer.want == nil; got != want {
				t.Errorf("driver calls = %v, statement sent = %t, want %t", fake.log(), got, want)
			}
			assertSameError(t, "Rollback()", tx.Rollback(), nil)
			txControlAssertFreeSlot(t, share)
		})
	}
}

func TestRowsThatFailEndATransactionSQLiteRolledBack(t *testing.T) {
	t.Parallel()

	for _, kind := range shareKinds[1:] {
		t.Run(kind.name, func(t *testing.T) {
			t.Parallel()
			share, fake := shareOpen(t, dbkit.SQLite, shareOptions(1))
			fake.failRows(shareRead)
			tx := shareMustBegin(t, share)

			err := kind.run(t.Context(), tx, shareRead)

			assertRolledBack(t, kind.name, err)
			if !errors.Is(err, fakeBroken) {
				t.Errorf("%s error = %v, want it to match the driver's %v too", kind.name, err, fakeBroken)
			}
			assertSameError(t, "a later Exec()", shareExec(t.Context(), tx, shareWrite, 1), dbkit.ErrTransactionRolledBack)
			assertSameError(t, "Rollback()", tx.Rollback(), nil)
			txControlAssertFreeSlot(t, share)
		})
	}
}

func TestRowsThatFailInAnOpenTransactionKeepTheirError(t *testing.T) {
	t.Parallel()

	share, fake := shareOpen(t, dbkit.SQLite, shareOptions(1))
	fake.failRows(shareSwappedOnSQLite)
	fake.failWith(openCheck, sqliteErrorCode)
	tx := shareMustBegin(t, share)

	assertSameError(t, "Query()", shareQuery(t.Context(), tx, shareSwapped, "a", "b"), fakeBroken)
	assertSameError(t, "a later Exec()", shareExec(t.Context(), tx, shareWrite, 1), nil)
	assertSameError(t, "Commit()", tx.Commit(), nil)
}

func TestOpenRowsEndOnceSQLiteRolledTheirTransactionBack(t *testing.T) {
	t.Parallel()

	answers := []struct {
		name     string
		checkErr error
		want     error
	}{
		{"rolled back", nil, dbkit.ErrTransactionRolledBack},
		{"no answer to the check", sqliteInterruptCode, sqliteInterruptCode},
	}
	for _, answer := range answers {
		t.Run(answer.name, func(t *testing.T) {
			t.Parallel()
			share, tx, fake := beginFailingWrite(t, answer.checkErr)
			fake.answer(3)
			rows := shareMustQuery(t, tx)
			if !rows.Next() {
				t.Fatalf("Next() = false with the error %v, want the first row", rows.Err())
			}
			if err := shareExec(t.Context(), tx, shareWrite, 1); !errors.Is(err, fakeBroken) {
				t.Fatalf("Exec() error = %v, want %v", err, fakeBroken)
			}

			if rows.Next() {
				t.Error("Next() after the failure = true, want no row")
			}
			assertSameError(t, "Err()", rows.Err(), answer.want)
			if !fake.saw("close", shareRead) {
				t.Errorf("driver calls = %v, want the rows closed", fake.log())
			}
			assertSameError(t, "Rollback()", tx.Rollback(), nil)
			txControlAssertFreeSlot(t, share)
		})
	}
}

func TestCommitOfATransactionSQLiteRolledBackRollsBack(t *testing.T) {
	t.Parallel()

	share, tx, fake := beginFailingWrite(t, nil)
	assertRolledBack(t, "Exec()", shareExec(t.Context(), tx, shareWrite, 1))

	assertSameError(t, "Commit()", tx.Commit(), dbkit.ErrTransactionRolledBack)

	if fake.saw("commit", "") || !fake.saw("rollback", "") {
		t.Errorf("driver calls = %v, want a rollback and no commit", fake.log())
	}
	txControlAssertFreeSlot(t, share)
}

func TestCommitOfATransactionSQLiteRolledBackReturnsTheErrorOfItsEndToo(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		prepare func(tx *dbkit.Tx, fake *fakeDriver)
		want    []error
	}{
		{"the rollback fails", func(_ *dbkit.Tx, fake *fakeDriver) { fake.rollbackErr = fakeBroken }, []error{fakeBroken}},
		{"the transaction timed out", func(*dbkit.Tx, *fakeDriver) { time.Sleep(shareTransactionTimeout) },
			[]error{sql.ErrTxDone, context.DeadlineExceeded}},
		{"Rollback ended it", func(tx *dbkit.Tx, _ *fakeDriver) { _ = tx.Rollback() }, []error{sql.ErrTxDone}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				_, tx, fake := beginFailingWrite(t, nil)
				assertRolledBack(t, "Exec()", shareExec(t.Context(), tx, shareWrite, 1))
				c.prepare(tx, fake)
				synctest.Wait()

				err := tx.Commit()

				for _, want := range append(c.want, dbkit.ErrTransactionRolledBack) {
					if !errors.Is(err, want) {
						t.Errorf("Commit() error = %v, want it to match %v", err, want)
					}
				}
			})
		})
	}
}

func TestCommitAfterACheckWithNoAnswerCommits(t *testing.T) {
	t.Parallel()

	share, tx, fake := beginFailingWrite(t, sqliteInterruptCode)
	assertSameError(t, "Exec()", shareExec(t.Context(), tx, shareWrite, 1), fakeBroken)

	assertSameError(t, "Commit()", tx.Commit(), nil)

	if !fake.saw("commit", "") {
		t.Errorf("driver calls = %v, want a commit", fake.log())
	}
	txControlAssertFreeSlot(t, share)
}

func TestCommitThatFindsNoTransactionOnSQLiteReturnsTheRolledBackError(t *testing.T) {
	t.Parallel()

	share, fake := shareOpen(t, dbkit.SQLite, shareOptions(1))
	fake.commitErr = sqliteErrorCode
	tx := shareMustBegin(t, share)

	err := tx.Commit()

	assertRolledBack(t, "Commit()", err)
	if !errors.Is(err, sqliteErrorCode) {
		t.Errorf("Commit() error = %v, want it to match the driver's %v too", err, sqliteErrorCode)
	}
	txControlAssertFreeSlot(t, share)
}

func TestRollbackThatFindsNoTransactionOnSQLiteReturnsNil(t *testing.T) {
	t.Parallel()

	share, fake := shareOpen(t, dbkit.SQLite, shareOptions(1))
	fake.rollbackErr = sqliteErrorCode
	tx := shareMustBegin(t, share)

	assertSameError(t, "Rollback()", tx.Rollback(), nil)
	txControlAssertFreeSlot(t, share)
}

func TestTheOtherErrorsOfTheEndOfATransactionComeBackAsTheyAre(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		engine dbkit.Engine
		err    error
	}{
		{"a driver failure on SQLite", dbkit.SQLite, fakeBroken},
		{"another result code on SQLite", dbkit.SQLite, sqliteInterruptCode},
		{"an error with a code on PostgreSQL", dbkit.Postgres, sqliteErrorCode},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			share, fake := shareOpen(t, c.engine, shareOptions(1))
			fake.commitErr, fake.rollbackErr = c.err, c.err

			assertSameError(t, "Commit()", shareMustBegin(t, share).Commit(), c.err)
			assertSameError(t, "Rollback()", shareMustBegin(t, share).Rollback(), c.err)
		})
	}
}

func TestPostgresNeverChecksWhetherItsTransactionIsOpen(t *testing.T) {
	t.Parallel()

	share, fake := shareOpen(t, dbkit.Postgres, shareOptions(1))
	fake.fail(shareWrite)
	fake.failRows(shareRead)
	tx := shareMustBegin(t, share)

	assertSameError(t, "Exec()", shareExec(t.Context(), tx, shareWrite, 1), fakeBroken)
	assertSameError(t, "Query()", shareQuery(t.Context(), tx, shareRead), fakeBroken)
	assertSameError(t, "Commit()", tx.Commit(), nil)

	wantCalls(t, fake, "begin", "exec "+shareWrite, "query "+shareRead, "close "+shareRead, "commit")
}

func TestAFailureOutsideATransactionSendsNoCheck(t *testing.T) {
	t.Parallel()

	share, fake := shareOpen(t, dbkit.SQLite, shareOptions(1))
	fake.fail(shareRead)

	assertSameError(t, "Exec()", shareExec(t.Context(), share, shareRead), fakeBroken)

	wantCalls(t, fake, "exec "+shareRead)
}

func TestAStatementTheTransactionTimeoutStopsKeepsTheDeadlineError(t *testing.T) {
	t.Parallel()

	for range 20 {
		synctest.Test(t, func(t *testing.T) {
			opts := shareOptions(1)
			opts.TransactionTimeout = shareStatementTimeout / 2
			share, fake := shareOpen(t, dbkit.SQLite, opts)
			fake.hold(shareRead)
			rollback := fake.holdRollback()
			tx := shareMustBegin(t, share)

			err := shareExec(t.Context(), tx, shareRead)
			laterErr := shareExec(t.Context(), tx, shareSwapped, "a", "b")

			if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, dbkit.ErrTransactionRolledBack) {
				t.Errorf("Exec() error = %v, want the deadline error without the rolled back error", err)
			}
			if !errors.Is(laterErr, context.DeadlineExceeded) || !errors.Is(laterErr, sql.ErrTxDone) {
				t.Errorf("a later Exec() error = %v, want it to match the deadline and %v", laterErr, sql.ErrTxDone)
			}
			close(rollback)
			synctest.Wait()
			wantCalls(t, fake, "begin", "exec "+shareRead, "rollback")
			if err := shareExec(t.Context(), share, shareSwapped, "a", "b"); err != nil {
				t.Errorf("Exec() error = %v, want a free slot", err)
			}
		})
	}
}

func TestACheckTheStatementTimeoutStopsRollsTheTransactionBack(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		_, tx, fake := beginFailingWrite(t, nil)
		fake.hold(openCheck)
		start := time.Now()

		err := shareExec(t.Context(), tx, shareWrite, 1)

		if took := time.Since(start); took != shareStatementTimeout {
			t.Errorf("Exec() took %v, want %v", took, shareStatementTimeout)
		}
		assertRolledBack(t, "Exec()", err)
		if !errors.Is(err, fakeBroken) {
			t.Errorf("Exec() error = %v, want it to match the driver's %v too", err, fakeBroken)
		}
		fake.set(openCheck, func(a *fakeAnswer) { a.gate, a.err = nil, sqliteErrorCode })
		assertSameError(t, "a later Exec()", shareExec(t.Context(), tx, shareRead), dbkit.ErrTransactionRolledBack)
		assertSameError(t, "Commit()", tx.Commit(), dbkit.ErrTransactionRolledBack)
		wantCalls(t, fake, "begin", "exec INSERT INTO t VALUES (?1)", "exec "+openCheck, "rollback")
	})
}
