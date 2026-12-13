// SPDX-License-Identifier: Apache-2.0

package dbkit_test

import (
	"context"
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

// txControlShareCase is one engine and statement kind a share test runs, with the place it sends its statements to.
type txControlShareCase struct {
	name   string
	engine dbkit.Engine
	kind   shareKind
	where  shareWhere
}

// txControlEngineKindCases returns each engine paired with each statement kind.
func txControlEngineKindCases() []txControlShareCase {
	cases := make([]txControlShareCase, 0, len(txControlEngines)*len(shareKinds))
	for _, engine := range txControlEngines {
		for _, kind := range shareKinds {
			cases = append(cases, txControlShareCase{name: engine.String() + " " + kind.name, engine: engine, kind: kind})
		}
	}
	return cases
}

// txControlEngineKindWhereCases returns each engine and statement kind paired with each place a statement is sent to.
func txControlEngineKindWhereCases() []txControlShareCase {
	cases := make([]txControlShareCase, 0, len(txControlEngines)*len(shareKinds)*len(shareWheres))
	for _, engineKindCase := range txControlEngineKindCases() {
		for _, where := range shareWheres {
			cases = append(cases, txControlShareCase{
				name:   engineKindCase.name + " " + where.name,
				engine: engineKindCase.engine,
				kind:   engineKindCase.kind,
				where:  where,
			})
		}
	}
	return cases
}

// assertTxControlRejected fails t unless k rejects each of texts on shareOrTx under ctx with ErrTransactionControl.
func (k shareKind) assertTxControlRejected(
	t *testing.T, ctx context.Context, shareOrTx shareStatements, texts []string,
) {
	t.Helper()
	for _, text := range texts {
		if err := k.run(ctx, shareOrTx, text); !errors.Is(err, dbkit.ErrTransactionControl) {
			t.Errorf("%s(%q) error = %v, want %v", k.name, text, err, dbkit.ErrTransactionControl)
		}
	}
}

// txControlAssertSavepointsRun fails t unless kind runs each savepoint text in tx and the driver receives it.
func txControlAssertSavepointsRun(t *testing.T, kind shareKind, tx *dbkit.Tx, fake *fakeDriver) {
	t.Helper()
	for _, text := range txControlSavepointTexts {
		if err := kind.run(t.Context(), tx, text); err != nil {
			t.Errorf("Tx.%s(%q) error = %v, want nil", kind.name, text, err)
		}
		if !fake.saw(kind.op, text) {
			t.Errorf("driver calls = %v, want %q", fake.log(), kind.op+" "+text)
		}
	}
}

// txControlStatementQueries returns the query of each statement, in order.
func txControlStatementQueries(statements []dbkit.Statement) []string {
	queries := make([]string, len(statements))
	for i, statement := range statements {
		queries[i] = statement.Query
	}
	return queries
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

	for _, shareCase := range txControlEngineKindWhereCases() {
		t.Run(shareCase.name, func(t *testing.T) {
			t.Parallel()
			share, fake := shareOpen(t, shareCase.engine, shareOptions(1))
			shareOrTx := shareCase.where.on(t, share)

			shareCase.kind.assertTxControlRejected(t, t.Context(), shareOrTx, txControlStartOrEndTexts)

			txControlAssertNoText(t, fake)
		})
	}
}

func TestARejectedTransactionStatementTakesNoSlot(t *testing.T) {
	t.Parallel()

	for _, engine := range txControlEngines {
		t.Run(engine.String(), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				share, fake, observerStatements := shareWatched(t, engine)
				ctx := shareBudget(t, 10).Attach(t.Context())
				openRows := shareMustQuery(t, share)
				shareDrain(observerStatements)
				start := time.Now()

				var observerQueries []string
				for _, kind := range shareKinds {
					kind.assertTxControlRejected(t, ctx, share, []string{"COMMIT", "SAVEPOINT a"})
					observerQueries = append(observerQueries, txControlStatementQueries(shareDrain(observerStatements))...)
				}

				if waitTime := time.Since(start); waitTime != 0 {
					t.Errorf("rejected statements waited %v, want no wait for the taken slot", waitTime)
				}
				want := []string{"COMMIT", "SAVEPOINT a", "COMMIT", "SAVEPOINT a", "COMMIT", "SAVEPOINT a"}
				if !slices.Equal(observerQueries, want) {
					t.Errorf("observer queries = %v, want %v", observerQueries, want)
				}
				wantCalls(t, fake, "query "+shareRead)
				shareCounted(t, ctx, dbkit.QueryCount{Total: 6, ByID: map[string]int{shareID: 6}})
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

	for _, shareCase := range txControlEngineKindCases() {
		t.Run(shareCase.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				share, fake := shareOpen(t, shareCase.engine, shareOptions(1))

				shareCase.kind.assertTxControlRejected(t, t.Context(), share, txControlSavepointTexts)
				txControlAssertNoText(t, fake)
				tx := shareMustBegin(t, share)
				txControlAssertSavepointsRun(t, shareCase.kind, tx, fake)

				if err := tx.Commit(); err != nil {
					t.Errorf("Commit() error = %v, want nil", err)
				}
				txControlAssertFreeSlot(t, share)
			})
		})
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

			wantCalls(t, fake, "begin", "exec "+shareRead, "commit")
		})
	}
}
