// SPDX-License-Identifier: Apache-2.0

package dbkit

import "testing"

// txControlCase pairs a query with how its statements outside a body act on a transaction.
type txControlCase struct {
	query   string
	control txControl
}

// txControlNames names each transaction control in a test message.
var txControlNames = map[txControl]string{
	txControlNone:       "none",
	txControlSavepoint:  "savepoint",
	txControlStartOrEnd: "start or end",
}

// txControlCommonCases read the same on both engines.
var txControlCommonCases = []txControlCase{
	{"", txControlNone},
	{"SELECT 1", txControlNone},
	{";;", txControlNone},
	{" ; ;\n", txControlNone},
	{"BEGIN", txControlStartOrEnd},
	{"begin", txControlStartOrEnd},
	{"BeGiN tRaNsAcTiOn", txControlStartOrEnd},
	{"BEGIN DEFERRED", txControlStartOrEnd},
	{"BEGIN IMMEDIATE TRANSACTION", txControlStartOrEnd},
	{"BEGIN EXCLUSIVE", txControlStartOrEnd},
	{"BEGIN WORK", txControlStartOrEnd},
	{"BEGIN ISOLATION LEVEL SERIALIZABLE", txControlStartOrEnd},
	{"START TRANSACTION", txControlStartOrEnd},
	{"start transaction read only", txControlStartOrEnd},
	{"COMMIT", txControlStartOrEnd},
	{"commit transaction", txControlStartOrEnd},
	{"COMMIT WORK AND CHAIN", txControlStartOrEnd},
	{"COMMIT PREPARED 'x'", txControlStartOrEnd},
	{"END", txControlStartOrEnd},
	{"END TRANSACTION", txControlStartOrEnd},
	{"end work", txControlStartOrEnd},
	{"ROLLBACK", txControlStartOrEnd},
	{"ROLLBACK TRANSACTION", txControlStartOrEnd},
	{"rollback work", txControlStartOrEnd},
	{"ROLLBACK AND NO CHAIN", txControlStartOrEnd},
	{"ROLLBACK PREPARED 'x'", txControlStartOrEnd},
	{"ROLLBACK TRANSACTION WORK TO a", txControlStartOrEnd},
	{"ROLLBACK, TO a", txControlStartOrEnd},
	{"ABORT", txControlStartOrEnd},
	{"ABORT TRANSACTION", txControlStartOrEnd},
	{"PREPARE TRANSACTION 'x'", txControlStartOrEnd},
	{"prepare transaction 'x'", txControlStartOrEnd},
	{"PREPARE p AS SELECT 1", txControlNone},
	{"PREPARE transactions AS SELECT 1", txControlNone},
	{"PREPARE transaction AS SELECT 1", txControlNone},
	{"prepare transaction (int) AS SELECT 1", txControlNone},
	{"PREPARE transaction(int, text) AS SELECT 1", txControlNone},
	{"PREPARE TRANSACTION\n'x'", txControlStartOrEnd},
	{"PREPARE TRANSACTION /* as */ 'x'", txControlStartOrEnd},
	{"PREPARE transaction /* note */ AS SELECT 1", txControlNone},
	{"PREPARE transaction -- note\nAS SELECT 1", txControlNone},
	{"PREPARE transaction /* note */ (int) AS SELECT 1", txControlNone},
	{"PREPARE transaction /* a */ /* b */ AS SELECT 1", txControlNone},
	{"PREPARE transaction /* a */ -- b\n/* c */ AS SELECT 1", txControlNone},
	{"PREPARE TRANSACTION /* note */ 'x'", txControlStartOrEnd},
	{"PREPARE TRANSACTION -- note\n'x'", txControlStartOrEnd},
	{"PREPARE TRANSACTION /* note", txControlStartOrEnd},
	{"SAVEPOINT a", txControlSavepoint},
	{"savepoint a", txControlSavepoint},
	{"RELEASE a", txControlSavepoint},
	{"RELEASE SAVEPOINT a", txControlSavepoint},
	{"ROLLBACK TO a", txControlSavepoint},
	{"ROLLBACK TO SAVEPOINT a", txControlSavepoint},
	{"rollback transaction to a", txControlSavepoint},
	{"ROLLBACK TRANSACTION TO SAVEPOINT a", txControlSavepoint},
	{"ROLLBACK WORK TO SAVEPOINT a", txControlSavepoint},
	{"ROLLBACK /* back */ TO a", txControlSavepoint},
	{"SELECT 1; COMMIT", txControlStartOrEnd},
	{"SELECT 1;COMMIT", txControlStartOrEnd},
	{"SELECT 1;\nbegin", txControlStartOrEnd},
	{";; BEGIN", txControlStartOrEnd},
	{"BEGIN;;", txControlStartOrEnd},
	{"SELECT 1; SAVEPOINT a", txControlSavepoint},
	{"SAVEPOINT a; SELECT 1; RELEASE a", txControlSavepoint},
	{"SAVEPOINT a; COMMIT", txControlStartOrEnd},
	{"COMMIT; SAVEPOINT a", txControlStartOrEnd},
	{"SELECT 1; COMMITTED", txControlNone},
	{"-- note\nBEGIN", txControlStartOrEnd},
	{"/* note */ BEGIN", txControlStartOrEnd},
	{"/* note */ COMMIT -- done", txControlStartOrEnd},
	{"\t\r\n BEGIN", txControlStartOrEnd},
	{"SELECT 1 --\n; COMMIT", txControlStartOrEnd},
	{"SELECT 1 --\nCOMMIT", txControlNone},
	{"SELECT begin, commit, end, rollback, abort, savepoint, release FROM t", txControlNone},
	{"UPDATE t SET begin = 1", txControlNone},
	{"INSERT OR ROLLBACK INTO t VALUES (1)", txControlNone},
	{"INSERT OR ABORT INTO t VALUES (1)", txControlNone},
	{"SELECT CASE WHEN a THEN 1 END FROM t", txControlNone},
	{"SELECT begin FROM t; COMMIT", txControlStartOrEnd},
	{"UPDATE t SET begin = 1; END", txControlStartOrEnd},
	{"CREATE TABLE t (begin INTEGER, end INTEGER); COMMIT", txControlStartOrEnd},
	{"CREATE VIEW v AS SELECT begin FROM t; ROLLBACK", txControlStartOrEnd},
	{"CREATE TABLE trigger (begin INTEGER); COMMIT", txControlStartOrEnd},
	{"SELECT 'x; COMMIT'", txControlNone},
	{"SELECT 'it''s; BEGIN'", txControlNone},
	{`SELECT "a; COMMIT" FROM t`, txControlNone},
	{`SELECT 1; "BEGIN"`, txControlNone},
	{"SELECT 1 -- ; COMMIT", txControlNone},
	{"SELECT 1 /* ; COMMIT */", txControlNone},
	{`SELECT 'a\'; COMMIT --'`, txControlStartOrEnd},
}

// txControlSQLiteCases read as shown on SQLite only.
var txControlSQLiteCases = []txControlCase{
	{"CREATE TRIGGER tr AFTER INSERT ON t BEGIN INSERT INTO log VALUES (new.id); UPDATE n SET c = c + 1; END",
		txControlNone},
	{"CREATE TRIGGER tr AFTER INSERT ON t BEGIN UPDATE n SET c = CASE WHEN new.id > 0 THEN 1 ELSE 0 END; " +
		"DELETE FROM d WHERE id = new.id; END;", txControlNone},
	{"create temp trigger tr after insert on t begin select 1; end", txControlNone},
	{"CREATE TEMPORARY TRIGGER IF NOT EXISTS tr AFTER INSERT ON t BEGIN SELECT 1; END", txControlNone},
	{"CREATE TRIGGER tr BEFORE DELETE ON t BEGIN SELECT RAISE(ROLLBACK, 'kept'); END", txControlNone},
	{"CREATE TRIGGER tr AFTER INSERT ON t BEGIN SELECT '; END; COMMIT'; END", txControlNone},
	{"CREATE TRIGGER a AFTER INSERT ON t BEGIN SELECT 1; END; CREATE TRIGGER b AFTER DELETE ON t BEGIN SELECT 2; END",
		txControlNone},
	{"CREATE TRIGGER tr AFTER INSERT ON t BEGIN SELECT 1; END; COMMIT", txControlStartOrEnd},
	{"CREATE TRIGGER tr AFTER INSERT ON t BEGIN SELECT 1; -- done\n/* body */ END; COMMIT", txControlStartOrEnd},
	{"CREATE TRIGGER tr AFTER INSERT ON t BEGIN SELECT 1; END; SAVEPOINT a", txControlSavepoint},
	{"CREATE TRIGGER tr AFTER INSERT ON t BEGIN UPDATE n SET c = CASE WHEN 1 THEN 2 END; END; ROLLBACK",
		txControlStartOrEnd},
	{"CREATE TRIGGER tr AFTER UPDATE OF begin ON t WHEN new.begin < new.end BEGIN SELECT 1; END; COMMIT",
		txControlStartOrEnd},
	{"CREATE TRIGGER tr AFTER INSERT ON t WHEN (SELECT begin FROM x) BEGIN SELECT (1); END", txControlNone},
	{"CREATE TRIGGER tr AFTER INSERT ON t WHEN (SELECT begin FROM x) BEGIN SELECT (1); END; COMMIT",
		txControlStartOrEnd},
	{"\xef\xbb\xbfBEGIN", txControlStartOrEnd},
	{"SELECT 1;\xef\xbb\xbfCOMMIT", txControlStartOrEnd},
	{"SELECT [a; COMMIT]", txControlNone},
	{"SELECT `a; COMMIT`", txControlNone},
	{"SELECT 1 /* a /* b */ ; COMMIT */", txControlStartOrEnd},
	{"SELECT 1; -- note\rCOMMIT", txControlNone},
	{"EXPLAIN CREATE TRIGGER tr AFTER INSERT ON t BEGIN SELECT 1; END", txControlNone},
	{"explain query plan create temp trigger tr after insert on t begin select 1; end", txControlNone},
	{"EXPLAIN CREATE TRIGGER tr AFTER INSERT ON t BEGIN SELECT 1; END; COMMIT", txControlStartOrEnd},
	{"EXPLAIN SELECT 1; COMMIT", txControlStartOrEnd},
	{"SELECT explain FROM t; COMMIT", txControlStartOrEnd},
	{"SELECT explain, begin FROM t", txControlNone},
	{"EXPLAIN BEGIN", txControlStartOrEnd},
}

// txControlPostgresCases read as shown on PostgreSQL only.
var txControlPostgresCases = []txControlCase{
	{"CREATE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC SELECT 1; END", txControlNone},
	{"CREATE OR REPLACE PROCEDURE p() LANGUAGE sql BEGIN ATOMIC INSERT INTO t VALUES (1); " +
		"UPDATE t SET a = CASE WHEN a > 0 THEN 1 ELSE 0 END; END", txControlNone},
	{"create procedure p() language sql begin atomic end", txControlNone},
	{"CREATE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC SELECT 1; END; COMMIT", txControlStartOrEnd},
	{"CREATE FUNCTION f() RETURNS void LANGUAGE sql BEGIN ATOMIC END; COMMIT", txControlStartOrEnd},
	{"CREATE FUNCTION f(begin int) RETURNS int LANGUAGE sql RETURN begin; COMMIT", txControlStartOrEnd},
	{"CREATE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC SELECT 1; END; ROLLBACK TO a", txControlSavepoint},
	{"SELECT $$; COMMIT$$", txControlNone},
	{"SELECT $tag$ it's; COMMIT $tag$", txControlNone},
	{"SELECT $a$ $b$; COMMIT $a$", txControlNone},
	{"DO $$ BEGIN PERFORM 1; END $$", txControlNone},
	{"DO $$ BEGIN PERFORM 1; END $$; COMMIT", txControlStartOrEnd},
	{"SELECT $q$x$q$; COMMIT", txControlStartOrEnd},
	{"SELECT $1; COMMIT", txControlStartOrEnd},
	{"SELECT $$; COMMIT", txControlNone},
	{`SELECT E'a\'; COMMIT --'`, txControlNone},
	{`SELECT e'a\\'; COMMIT --'`, txControlStartOrEnd},
	{`SELECT E'it''s'; COMMIT`, txControlStartOrEnd},
	{"SELECT 1 /* a /* b */ ; COMMIT */", txControlNone},
	{"/* a /* b */ ' */ ; COMMIT; --'", txControlStartOrEnd},
	{"SELECT 1 /* /* */ */; COMMIT", txControlStartOrEnd},
	{"SELECT 1; -- note\rCOMMIT", txControlStartOrEnd},
	{"\xef\xbb\xbfBEGIN", txControlNone},
	{"PREPARE p (int) AS SELECT $1", txControlNone},
	{"PREPARE transaction /* note */ (int) AS SELECT $1", txControlNone},
	{"PREPARE transaction /* a /* b */ c */ AS SELECT 1", txControlNone},
	{"PREPARE TRANSACTION $$x$$", txControlStartOrEnd},
	{"SELECT E'x'\n'\\''; COMMIT; --'", txControlStartOrEnd},
	{"SELECT E'x' -- note\n'\\''; BEGIN; --'", txControlStartOrEnd},
	{"SELECT E'x'\n-- note\n\t'\\''; BEGIN; --'", txControlStartOrEnd},
	{"SELECT E'x'\r'\\''; COMMIT; --'", txControlStartOrEnd},
	{"SELECT E'a'\n'\\'; COMMIT; --'", txControlNone},
	{"SELECT E'a'\n\n'b'; COMMIT", txControlStartOrEnd},
	{"SELECT E'a' /* note */\n'\\'; COMMIT; --'", txControlStartOrEnd},
	{"CREATE TABLE atomic (x int); CREATE FUNCTION f(begin atomic) RETURNS int LANGUAGE sql RETURN 1; BEGIN",
		txControlStartOrEnd},
	{"CREATE PROCEDURE p(begin atomic) LANGUAGE sql AS 'SELECT 1'; BEGIN", txControlStartOrEnd},
	{"CREATE FUNCTION f() RETURNS TABLE (begin atomic) LANGUAGE sql AS 'SELECT 1'; COMMIT", txControlStartOrEnd},
	{"CREATE FUNCTION f(begin atomic) RETURNS int LANGUAGE sql BEGIN ATOMIC SELECT (1); END", txControlNone},
	{"CREATE FUNCTION f(begin atomic) RETURNS int LANGUAGE sql BEGIN ATOMIC SELECT (1); END; COMMIT",
		txControlStartOrEnd},
	{"SELECT 'a\\''; BEGIN; --'", txControlStartOrEnd},
	{"INSERT INTO t VALUES ('it\\'s'); COMMIT", txControlStartOrEnd},
	{"SELECT 'a\\''; SAVEPOINT a; --'", txControlSavepoint},
	{"SELECT 'C:\\path', '\\d+'; SELECT 1", txControlNone},
	{"SELECT 'a\\', 'b'; SELECT 1", txControlNone},
}

// txControlRuns pairs each engine with the cases it reads.
var txControlRuns = []struct {
	engine Engine
	cases  []txControlCase
}{
	{SQLite, txControlCommonCases},
	{Postgres, txControlCommonCases},
	{SQLite, txControlSQLiteCases},
	{Postgres, txControlPostgresCases},
}

func TestStatementTransactionControl(t *testing.T) {
	t.Parallel()

	for _, run := range txControlRuns {
		for _, c := range run.cases {
			if got := scan(c.query, run.engine).control; got != c.control {
				t.Errorf("scan(%q, %v).control = %s, want %s",
					c.query, run.engine, txControlNames[got], txControlNames[c.control])
			}
		}
	}
}

func TestTransactionControlTextIsNotCopied(t *testing.T) {
	for _, run := range txControlRuns {
		for _, c := range run.cases {
			scanAssertNotCopied(t, c.query, run.engine)
		}
	}
}
