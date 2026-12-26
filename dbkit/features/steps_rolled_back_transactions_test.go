// SPDX-License-Identifier: Apache-2.0

package features_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/cucumber/godog"

	"github.com/gopherium/framework/dbkit"
)

const (
	// shareSlots is how many slots the share of a scenario holds.
	shareSlots = 1
	// shareStatementTimeout is a statement timeout no statement of a scenario waits out.
	shareStatementTimeout = 20 * time.Second
	// shareTransactionTimeout is a transaction timeout no transaction of a scenario waits out.
	shareTransactionTimeout = 40 * time.Second
	// endlessStatementTimeout is how long the plugin lets an endless statement run.
	endlessStatementTimeout = 500 * time.Millisecond
	// createNotesTable creates the table a plugin keeps its notes in.
	createNotesTable = "CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT NOT NULL)"
	// insertNote writes one note.
	insertNote = "INSERT INTO notes (body) VALUES ($1)"
	// insertTwoNotesReturningIDs writes two notes and returns their ids.
	insertTwoNotesReturningIDs = "INSERT INTO notes (body) VALUES ('returned'), ('returned') RETURNING id"
	// endlessNumbers names the numbers from 1 with no end.
	endlessNumbers = "WITH RECURSIVE endless(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM endless) "
	// endlessInsert is a write that never ends.
	endlessInsert = "INSERT INTO notes (body) " + endlessNumbers + "SELECT 'endless' FROM endless WHERE n < 0"
	// endlessSelect is a read that never ends.
	endlessSelect = endlessNumbers + "SELECT count(*) FROM endless"
	// sqliteInterruptCode is the SQLite result code of a statement an interrupt stops.
	sqliteInterruptCode = 9
	// sqliteFullCode is the SQLite result code of a write the database has no room for.
	sqliteFullCode = 13
	// sqliteConstraintCode is the primary SQLite result code of a write a constraint stops.
	sqliteConstraintCode = 19
)

// rolledBackTransactionWorld is the state of one scenario of a transaction SQLite rolled back by itself.
type rolledBackTransactionWorld struct {
	// db is the scenario's database.
	db *sql.DB
	// share is the plugin's share of db.
	share *dbkit.Share
	// tx is the transaction the plugin began.
	tx *dbkit.Tx
	// openRows are the rows the plugin reads and has not closed.
	openRows *dbkit.Rows
	// statementErr is the error the failed statement returned.
	statementErr error
	// readErr is the error the rows returned.
	readErr error
}

// createNotes creates the empty table of notes.
func (w *rolledBackTransactionWorld) createNotes(ctx context.Context) error {
	if _, err := w.db.ExecContext(ctx, createNotesTable); err != nil {
		return fmt.Errorf("create the table of notes: %w", err)
	}
	return nil
}

// beginAndWrite begins the plugin's transaction and writes note in it.
func (w *rolledBackTransactionWorld) beginAndWrite(ctx context.Context, note string) (err error) {
	if w.tx, err = w.share.Begin(ctx); err != nil {
		return fmt.Errorf("begin the transaction: %w", err)
	}
	if _, err := w.tx.Exec(ctx, insertNote, note); err != nil {
		return fmt.Errorf("write the note %q: %w", note, err)
	}
	return nil
}

// openRowsOf runs query in the transaction and reads its first row, keeping the rows open.
func (w *rolledBackTransactionWorld) openRowsOf(ctx context.Context, query string) (err error) {
	if w.openRows, err = w.tx.Query(ctx, query); err != nil {
		return fmt.Errorf("run %q: %w", query, err)
	}
	if !w.openRows.Next() {
		return fmt.Errorf("%q answers no row and the error %v, want a row", query, w.openRows.Err())
	}
	return nil
}

// readNotes starts to read the notes of the transaction.
func (w *rolledBackTransactionWorld) readNotes(ctx context.Context) error {
	return w.openRowsOf(ctx, "SELECT id FROM notes")
}

// readWrittenRows starts to read the rows of a write that returns them.
func (w *rolledBackTransactionWorld) readWrittenRows(ctx context.Context) error {
	return w.openRowsOf(ctx, insertTwoNotesReturningIDs)
}

// readNextRow reads the next open row and keeps the error of the rows.
func (w *rolledBackTransactionWorld) readNextRow() error {
	if w.openRows.Next() {
		return errors.New("the rows answer another row, want none after the failure")
	}
	w.readErr = w.openRows.Err()
	return nil
}

// closeRows closes the open rows.
func (w *rolledBackTransactionWorld) closeRows() error {
	return w.openRows.Close()
}

// runEndlessWrite runs a write that never ends in the transaction until its deadline and keeps its error.
func (w *rolledBackTransactionWorld) runEndlessWrite(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, endlessStatementTimeout)
	defer cancel()
	_, w.statementErr = w.tx.Exec(ctx, endlessInsert)
}

// runEndlessReturningWrite runs a write that never ends as a query until its deadline and keeps its error.
func (w *rolledBackTransactionWorld) runEndlessReturningWrite(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, endlessStatementTimeout)
	defer cancel()
	var id int64
	w.statementErr = w.tx.QueryRow(ctx, endlessInsert+" RETURNING id").Scan(&id)
}

// runEndlessRead runs a read that never ends in the transaction until its deadline and keeps its error.
func (w *rolledBackTransactionWorld) runEndlessRead(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, endlessStatementTimeout)
	defer cancel()
	var count int64
	w.statementErr = w.tx.QueryRow(ctx, endlessSelect).Scan(&count)
}

// writeToFullDatabase caps the database at its size, writes a note too big for it and keeps the error.
func (w *rolledBackTransactionWorld) writeToFullDatabase(ctx context.Context) error {
	var pageCount int64
	if err := w.tx.QueryRow(ctx, "PRAGMA page_count").Scan(&pageCount); err != nil {
		return fmt.Errorf("read the size of the database: %w", err)
	}
	if _, err := w.tx.Exec(ctx, fmt.Sprintf("PRAGMA max_page_count = %d", pageCount)); err != nil {
		return fmt.Errorf("cap the size of the database: %w", err)
	}
	_, w.statementErr = w.tx.Exec(ctx, "INSERT INTO notes (body) VALUES (hex(zeroblob(1000000)))")
	return nil
}

// repeatNoteID writes a note under the id of the first one with the verb given and keeps the error.
func (w *rolledBackTransactionWorld) repeatNoteID(ctx context.Context, verb string) {
	_, w.statementErr = w.tx.Exec(ctx, verb+" INTO notes (id, body) SELECT id, 'repeated' FROM notes")
}

// rollBack rolls the transaction back.
func (w *rolledBackTransactionWorld) rollBack() error {
	return w.tx.Rollback()
}

// writeInNewTransaction writes note in a new transaction of the share and commits it.
func (w *rolledBackTransactionWorld) writeInNewTransaction(ctx context.Context, note string) error {
	if err := w.beginAndWrite(ctx, note); err != nil {
		return err
	}
	return w.tx.Commit()
}

// checkRolledBackError checks that err matches the rolled back error.
func checkRolledBackError(err error) error {
	if !errors.Is(err, dbkit.ErrTransactionRolledBack) {
		return fmt.Errorf("the error is %v, want one matching %v", err, dbkit.ErrTransactionRolledBack)
	}
	return nil
}

// checkNoRolledBackError checks that err does not match the rolled back error.
func checkNoRolledBackError(err error) error {
	if errors.Is(err, dbkit.ErrTransactionRolledBack) {
		return fmt.Errorf("the error is %v, want none matching %v", err, dbkit.ErrTransactionRolledBack)
	}
	return nil
}

// checkSQLiteCode checks that err carries the primary SQLite result code want.
func checkSQLiteCode(err error, want int) error {
	var sqliteErr interface{ Code() int }
	if !errors.As(err, &sqliteErr) || sqliteErr.Code()&0xff != want {
		return fmt.Errorf("the error is %v, want the SQLite result code %d", err, want)
	}
	return nil
}

// checkReason checks that the failed statement returned the error a scenario names.
func (w *rolledBackTransactionWorld) checkReason(reason string) error {
	switch reason {
	case "the deadline error":
		if !errors.Is(w.statementErr, context.DeadlineExceeded) {
			return fmt.Errorf("the error is %v, want one matching %v", w.statementErr, context.DeadlineExceeded)
		}
		return nil
	case "SQLite's full error":
		return checkSQLiteCode(w.statementErr, sqliteFullCode)
	case "SQLite's constraint error":
		return checkSQLiteCode(w.statementErr, sqliteConstraintCode)
	}
	return fmt.Errorf("no error is named %q", reason)
}

// checkFailureRolledBack checks that the failed statement returned the rolled back error and the one named reason.
func (w *rolledBackTransactionWorld) checkFailureRolledBack(reason string) error {
	return errors.Join(checkRolledBackError(w.statementErr), w.checkReason(reason))
}

// checkFailureLeftOpen checks that the failed statement returned the error named reason and not the rolled back error.
func (w *rolledBackTransactionWorld) checkFailureLeftOpen(reason string) error {
	return errors.Join(checkNoRolledBackError(w.statementErr), w.checkReason(reason))
}

// checkReadRolledBack checks that the rows returned the rolled back error.
func (w *rolledBackTransactionWorld) checkReadRolledBack() error {
	return checkRolledBackError(w.readErr)
}

// checkReadInterrupted checks that the rows returned SQLite's interrupted error and not the rolled back error.
func (w *rolledBackTransactionWorld) checkReadInterrupted() error {
	return errors.Join(checkNoRolledBackError(w.readErr), checkSQLiteCode(w.readErr, sqliteInterruptCode))
}

// checkWriteRejected checks that writing note in the transaction returns the rolled back error.
func (w *rolledBackTransactionWorld) checkWriteRejected(ctx context.Context, note string) error {
	_, err := w.tx.Exec(ctx, insertNote, note)
	return checkRolledBackError(err)
}

// checkWriteRuns checks that writing note in the transaction returns no error.
func (w *rolledBackTransactionWorld) checkWriteRuns(ctx context.Context, note string) error {
	_, err := w.tx.Exec(ctx, insertNote, note)
	return err
}

// checkCommitRejected checks that Commit returns the rolled back error.
func (w *rolledBackTransactionWorld) checkCommitRejected() error {
	return checkRolledBackError(w.tx.Commit())
}

// checkCommitRuns checks that Commit returns no error.
func (w *rolledBackTransactionWorld) checkCommitRuns() error {
	return w.tx.Commit()
}

// storedNotes returns the body of each note another connection reads, in the order of their ids.
func (w *rolledBackTransactionWorld) storedNotes(ctx context.Context) (notes []string, err error) {
	rows, err := w.db.QueryContext(ctx, "SELECT body FROM notes ORDER BY id")
	if err != nil {
		return nil, fmt.Errorf("read the notes: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var note string
		if err := rows.Scan(&note); err != nil {
			return nil, fmt.Errorf("read a note: %w", err)
		}
		notes = append(notes, note)
	}
	return notes, rows.Err()
}

// checkNotes checks that the table holds exactly the notes of want, in order.
func (w *rolledBackTransactionWorld) checkNotes(ctx context.Context, want ...string) error {
	notes, err := w.storedNotes(ctx)
	if err != nil {
		return err
	}
	if !slices.Equal(notes, want) {
		return fmt.Errorf("the table holds the notes %q, want %q", notes, want)
	}
	return nil
}

// checkNoNote checks that the table holds no note.
func (w *rolledBackTransactionWorld) checkNoNote(ctx context.Context) error {
	return w.checkNotes(ctx)
}

// checkOneNote checks that the table holds note alone.
func (w *rolledBackTransactionWorld) checkOneNote(ctx context.Context, note string) error {
	return w.checkNotes(ctx, note)
}

// checkTwoNotes checks that the table holds first and second alone.
func (w *rolledBackTransactionWorld) checkTwoNotes(ctx context.Context, first, second string) error {
	return w.checkNotes(ctx, first, second)
}

// checkNoteCount checks that the table holds want notes.
func (w *rolledBackTransactionWorld) checkNoteCount(ctx context.Context, want int) error {
	notes, err := w.storedNotes(ctx)
	if err != nil {
		return err
	}
	if len(notes) != want {
		return fmt.Errorf("the table holds the notes %q, want %d notes", notes, want)
	}
	return nil
}

// openShare returns a SQLite share of db and fails t when it cannot.
func openShare(t *testing.T, db *sql.DB) *dbkit.Share {
	t.Helper()
	share, err := dbkit.NewShare(db, dbkit.SQLite, dbkit.ShareOptions{
		ID:                 "plugin",
		Slots:              shareSlots,
		StatementTimeout:   shareStatementTimeout,
		TransactionTimeout: shareTransactionTimeout,
	})
	if err != nil {
		t.Fatalf("dbkit: open the plugin's share: %v", err)
	}
	return share
}

// initializeRolledBackTransactions returns the initializer of the steps, each scenario on a fresh SQLite file.
func initializeRolledBackTransactions(t *testing.T) func(*godog.ScenarioContext) {
	return func(sc *godog.ScenarioContext) {
		db := sqliteEngine{}.open(t)
		w := &rolledBackTransactionWorld{db: db, share: openShare(t, db)}
		sc.Step(`^a SQLite database whose table "notes" holds no note$`, w.createNotes)
		sc.Step(`^a plugin that began a transaction on its share and wrote the note "([^"]*)"$`, w.beginAndWrite)
		sc.Step(`^the plugin reads the notes of the transaction and has not closed the rows$`, w.readNotes)
		sc.Step(`^the plugin reads the rows of a write that returns them and has not closed them$`, w.readWrittenRows)
		sc.Step(`^the plugin reads the next row$`, w.readNextRow)
		sc.Step(`^the plugin closes the rows$`, w.closeRows)
		sc.Step(`^a write of the transaction runs past its deadline$`, w.runEndlessWrite)
		sc.Step(`^a write that returns rows runs past its deadline$`, w.runEndlessReturningWrite)
		sc.Step(`^a read of the transaction runs past its deadline$`, w.runEndlessRead)
		sc.Step(`^a write of the transaction finds the database full$`, w.writeToFullDatabase)
		sc.Step(`^an (INSERT(?: OR ROLLBACK)?) of the transaction repeats a note's id$`, w.repeatNoteID)
		sc.Step(`^the plugin rolls the transaction back$`, w.rollBack)
		sc.Step(`^the plugin writes the note "([^"]*)" in a new transaction and commits it$`, w.writeInNewTransaction)
		sc.Step(`^the failed statement returns the rolled back error and (.+)$`, w.checkFailureRolledBack)
		sc.Step(`^the failed statement returns (.+) without the rolled back error$`, w.checkFailureLeftOpen)
		sc.Step(`^the read returns the rolled back error$`, w.checkReadRolledBack)
		sc.Step(`^the read returns SQLite's interrupted error without the rolled back error$`, w.checkReadInterrupted)
		sc.Step(`^writing the note "([^"]*)" in the transaction returns the rolled back error$`, w.checkWriteRejected)
		sc.Step(`^writing the note "([^"]*)" in the transaction returns no error$`, w.checkWriteRuns)
		sc.Step(`^Rollback returns no error$`, w.rollBack)
		sc.Step(`^Commit returns the rolled back error$`, w.checkCommitRejected)
		sc.Step(`^Commit returns no error$`, w.checkCommitRuns)
		sc.Step(`^the table "notes" holds no note$`, w.checkNoNote)
		sc.Step(`^the table "notes" holds (\d+) notes$`, w.checkNoteCount)
		sc.Step(`^the table "notes" holds the note "([^"]*)" alone$`, w.checkOneNote)
		sc.Step(`^the table "notes" holds the notes "([^"]*)" and "([^"]*)"$`, w.checkTwoNotes)
	}
}
