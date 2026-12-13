// SPDX-License-Identifier: Apache-2.0

package dbkit

// txControl is how a statement acts on a transaction, ordered from none to the start or end of one.
type txControl uint8

const (
	// txControlNone is a statement that leaves the transaction alone.
	txControlNone txControl = iota
	// txControlSavepoint is a statement that sets, releases or rolls back to a savepoint.
	txControlSavepoint
	// txControlStartOrEnd is a statement that starts or ends a transaction.
	txControlStartOrEnd
)

// isAllowed reports whether a share runs a statement with control c, inside a share transaction when inTx is true.
func (c txControl) isAllowed(inTx bool) bool {
	switch c {
	case txControlNone:
		return true
	case txControlSavepoint:
		return inTx
	}
	return false
}

// backslashEscapesControl returns how query acts on a transaction on PostgreSQL with standard_conforming_strings off.
func backslashEscapesControl(query string) txControl {
	s := scanner{query: query, isBackslashEscapePass: true}
	s.readAll()
	return s.control
}

// recordTxWord records how w, word number statementWordCount of its statement or body statement, acts on a transaction.
func (s *scanner) recordTxWord(w string) {
	switch {
	case s.isInBody:
		s.isInBody = s.statementWordCount > 1 || !isKeyword(w, "END")
	case s.isExplainPrefix(w):
		s.statementWordCount = 0
	case s.statementWordCount == 1:
		s.statementControl = firstWordControl(w)
	case s.canOpenBody && s.opensBody(w):
		s.isInBody = true
		s.statementWordCount = 0
	case s.statementWordCount <= 4:
		s.recordLaterWord(w)
	}
}

// isExplainPrefix reports whether w, the first word so far on SQLite, is EXPLAIN or a word of the QUERY PLAN after it.
func (s *scanner) isExplainPrefix(w string) bool {
	if !s.sqlite || s.statementWordCount != 1 {
		return false
	}
	switch {
	case isKeyword(w, "EXPLAIN"):
		return true
	case isKeyword(w, "QUERY"):
		return isKeyword(s.prev, "EXPLAIN")
	case isKeyword(w, "PLAN"):
		return isKeyword(s.prev, "QUERY") && isKeyword(s.prev2, "EXPLAIN")
	}
	return false
}

// firstWordControl returns how a statement whose first word is w acts on a transaction, before a later word changes it.
func firstWordControl(w string) txControl {
	switch {
	case isKeyword(w, "SAVEPOINT"), isKeyword(w, "RELEASE"):
		return txControlSavepoint
	case isKeyword(w, "BEGIN"), isKeyword(w, "COMMIT"), isKeyword(w, "END"),
		isKeyword(w, "ROLLBACK"), isKeyword(w, "ABORT"):
		return txControlStartOrEnd
	}
	return txControlNone
}

// recordLaterWord records how w, the second to fourth word of a statement outside a body, changes its control.
func (s *scanner) recordLaterWord(w string) {
	switch {
	case isKeyword(w, "TO") && s.followsRollback():
		s.statementControl = txControlSavepoint
	case isKeyword(w, "TRANSACTION") && s.followsStartOrPrepare() && !s.namesPreparedStatement():
		s.statementControl = txControlStartOrEnd
	case isTriggerOrRoutine(w) && s.followsCreate():
		s.canOpenBody = true
	}
}

// followsRollback reports whether the words before this one are ROLLBACK, ROLLBACK TRANSACTION or ROLLBACK WORK.
func (s *scanner) followsRollback() bool {
	if s.statementWordCount == 2 {
		return isKeyword(s.prev, "ROLLBACK")
	}
	return s.statementWordCount == 3 && isKeyword(s.prev2, "ROLLBACK") &&
		(isKeyword(s.prev, "TRANSACTION") || isKeyword(s.prev, "WORK"))
}

// followsStartOrPrepare reports whether the one word before this one is START or PREPARE.
func (s *scanner) followsStartOrPrepare() bool {
	return s.statementWordCount == 2 && (isKeyword(s.prev, "START") || isKeyword(s.prev, "PREPARE"))
}

// namesPreparedStatement reports whether AS or a parenthesis comes next, so the last word names a prepared statement.
func (s *scanner) namesPreparedStatement() bool {
	tokenStart := s.spacesAndCommentsEnd(s.pos)
	return s.byteIs(tokenStart, '(') || isKeyword(s.query[tokenStart:s.identEnd(tokenStart)], "AS")
}

// followsCreate reports whether the words before this one are CREATE, CREATE TEMP or TEMPORARY, or CREATE OR REPLACE.
func (s *scanner) followsCreate() bool {
	switch s.statementWordCount {
	case 2:
		return isKeyword(s.prev, "CREATE")
	case 3:
		return isKeyword(s.prev2, "CREATE") && (isKeyword(s.prev, "TEMP") || isKeyword(s.prev, "TEMPORARY"))
	case 4:
		return isKeyword(s.prev3, "CREATE") && isKeyword(s.prev2, "OR") && isKeyword(s.prev, "REPLACE")
	}
	return false
}

// isTriggerOrRoutine reports whether w is TRIGGER, FUNCTION or PROCEDURE.
func isTriggerOrRoutine(w string) bool {
	return isKeyword(w, "TRIGGER") || isKeyword(w, "FUNCTION") || isKeyword(w, "PROCEDURE")
}

// opensBody reports whether w opens a body outside parentheses, BEGIN on SQLite and ATOMIC after BEGIN on PostgreSQL.
func (s *scanner) opensBody(w string) bool {
	if s.parenDepth != 0 {
		return false
	}
	if s.sqlite {
		return isKeyword(w, "BEGIN")
	}
	return isKeyword(w, "ATOMIC") && isKeyword(s.prev, "BEGIN")
}

// endStatement adds how the current statement acts on a transaction to the text's, and starts the next statement.
func (s *scanner) endStatement() {
	s.control = max(s.control, s.statementControl)
	s.statementControl = txControlNone
	s.statementWordCount = 0
	s.parenDepth = 0
	s.canOpenBody = false
}
