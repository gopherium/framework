// SPDX-License-Identifier: Apache-2.0

package dbkit_test

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gopherium/framework/dbkit"
)

// txControlEngines are the engines a share rejects transaction statements on.
var txControlEngines = []dbkit.Engine{dbkit.Postgres, dbkit.SQLite}

// txControlStartOrEndTexts are statements that start or end a transaction, rejected wherever they run.
var txControlStartOrEndTexts = []string{
	"BEGIN IMMEDIATE",
	"begin",
	"START TRANSACTION",
	"COMMIT",
	"END",
	"ROLLBACK",
	"ABORT",
	"PREPARE TRANSACTION 'x'",
	"COMMIT PREPARED 'x'",
	"ROLLBACK PREPARED 'x'",
	"SELECT 1; COMMIT",
	"-- note\nBEGIN",
	"SAVEPOINT a; COMMIT",
}

// txControlSavepointTexts are statements that set, release or roll back to a savepoint.
var txControlSavepointTexts = []string{
	"SAVEPOINT a",
	"RELEASE a",
	"RELEASE SAVEPOINT a",
	"ROLLBACK TO a",
	"ROLLBACK TO SAVEPOINT a",
	"ROLLBACK TRANSACTION TO SAVEPOINT a",
	"ROLLBACK WORK TO a",
}

// txControlAssertNoText fails t when the driver received any statement text.
func txControlAssertNoText(t *testing.T, fake *fakeDriver) {
	t.Helper()
	for _, call := range fake.received() {
		if call.text != "" {
			t.Errorf("driver calls = %v, want no statement text", fake.log())
			return
		}
	}
}

// txControlAssertFreeSlot fails t unless an Exec of shareRead on share finds a free slot.
func txControlAssertFreeSlot(t *testing.T, share *dbkit.Share) {
	t.Helper()
	if _, err := share.Exec(t.Context(), shareRead); err != nil {
		t.Errorf("Exec() error = %v, want a free slot", err)
	}
}

func TestErrTransactionControlNamesBeginCommitAndRollback(t *testing.T) {
	t.Parallel()

	want := "dbkit: start and end a transaction with Begin, Commit and Rollback"
	if got := dbkit.ErrTransactionControl.Error(); got != want {
		t.Errorf("ErrTransactionControl = %q, want %q", got, want)
	}
}

func TestAShareRejectsAStatementThatStartsOrEndsATransaction(t *testing.T) {
	t.Parallel()

	for _, engine := range txControlEngines {
		for _, where := range shareWheres {
			for _, kind := range shareKinds {
				t.Run(engine.String()+" "+kind.name+" "+where.name, func(t *testing.T) {
					t.Parallel()
					share, fake := shareOpen(t, engine, shareOptions(1))
					shareOrTx := where.on(t, share)

					for _, text := range txControlStartOrEndTexts {
						if err := kind.run(t.Context(), shareOrTx, text); !errors.Is(err, dbkit.ErrTransactionControl) {
							t.Errorf("%s(%q) error = %v, want %v", kind.name, text, err, dbkit.ErrTransactionControl)
						}
					}

					txControlAssertNoText(t, fake)
				})
			}
		}
	}
}

func TestARejectedTransactionStatementTakesNoSlot(t *testing.T) {
	t.Parallel()

	for _, engine := range txControlEngines {
		t.Run(engine.String(), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				share, fake, seen := shareWatched(t, engine)
				ctx := shareBudget(t, 10).Attach(t.Context())
				openRows := shareMustQuery(t, share)
				shareDrain(seen)
				start := time.Now()

				var observerQueries []string
				for _, kind := range shareKinds {
					for _, text := range []string{"COMMIT", "SAVEPOINT a"} {
						if err := kind.run(ctx, share, text); !errors.Is(err, dbkit.ErrTransactionControl) {
							t.Errorf("%s(%q) error = %v, want %v", kind.name, text, err, dbkit.ErrTransactionControl)
						}
					}
					for _, s := range shareDrain(seen) {
						observerQueries = append(observerQueries, s.Query)
					}
				}

				if waitTime := time.Since(start); waitTime != 0 {
					t.Errorf("rejected statements waited %v, want no wait for the taken slot", waitTime)
				}
				want := []string{"COMMIT", "SAVEPOINT a", "COMMIT", "SAVEPOINT a", "COMMIT", "SAVEPOINT a"}
				if !slices.Equal(observerQueries, want) {
					t.Errorf("observer queries = %v, want %v", observerQueries, want)
				}
				if got := fake.log(); !slices.Equal(got, []string{"query " + shareRead}) {
					t.Errorf("driver calls = %v, want only the held query", got)
				}
				if count, _ := dbkit.QueriesIn(ctx); count.Total != 6 {
					t.Errorf("QueriesIn().Total = %d, want the 6 rejected statements counted", count.Total)
				}
				if err := openRows.Close(); err != nil {
					t.Errorf("Close() error = %v, want nil", err)
				}
				txControlAssertFreeSlot(t, share)
			})
		})
	}
}

func TestASavepointRunsOnlyInsideAShareTransaction(t *testing.T) {
	t.Parallel()

	for _, engine := range txControlEngines {
		for _, kind := range shareKinds {
			t.Run(engine.String()+" "+kind.name, func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					share, fake := shareOpen(t, engine, shareOptions(1))

					for _, text := range txControlSavepointTexts {
						if err := kind.run(t.Context(), share, text); !errors.Is(err, dbkit.ErrTransactionControl) {
							t.Errorf("%s(%q) on the share error = %v, want %v",
								kind.name, text, err, dbkit.ErrTransactionControl)
						}
					}
					txControlAssertNoText(t, fake)
					tx := shareMustBegin(t, share)
					for _, text := range txControlSavepointTexts {
						if err := kind.run(t.Context(), tx, text); err != nil {
							t.Errorf("Tx.%s(%q) error = %v, want nil", kind.name, text, err)
						}
						if !fake.saw(kind.op, text) {
							t.Errorf("driver calls = %v, want %q", fake.log(), kind.op+" "+text)
						}
					}

					if err := tx.Commit(); err != nil {
						t.Errorf("Commit() error = %v, want nil", err)
					}
					txControlAssertFreeSlot(t, share)
				})
			})
		}
	}
}

func TestARejectedStatementLeavesTheShareTransactionOpen(t *testing.T) {
	t.Parallel()

	for _, engine := range txControlEngines {
		t.Run(engine.String(), func(t *testing.T) {
			t.Parallel()
			share, fake := shareOpen(t, engine, shareOptions(1))
			tx := shareMustBegin(t, share)

			if _, err := tx.Exec(t.Context(), "COMMIT"); !errors.Is(err, dbkit.ErrTransactionControl) {
				t.Errorf("Tx.Exec(COMMIT) error = %v, want %v", err, dbkit.ErrTransactionControl)
			}
			if _, err := tx.Exec(t.Context(), shareRead); err != nil {
				t.Errorf("Tx.Exec() after the rejected COMMIT error = %v, want nil", err)
			}
			if err := tx.Commit(); err != nil {
				t.Errorf("Commit() error = %v, want nil", err)
			}

			want := []string{"begin", "exec " + shareRead, "commit"}
			if got := fake.log(); !slices.Equal(got, want) {
				t.Errorf("driver calls = %v, want %v", got, want)
			}
		})
	}
}
