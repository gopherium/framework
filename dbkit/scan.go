// SPDX-License-Identifier: Apache-2.0

package dbkit

import "strings"

// byteOrderMark is the UTF-8 byte order mark.
const byteOrderMark = "\xef\xbb\xbf"

// scanned is what one scan learns about a query.
type scanned struct {
	// text is the query as the driver must receive it.
	text string
	// writes reports whether the statement may write.
	writes bool
	// placeholder reports a SQLite question mark, or a $N after a named parameter, outside quotes and comments.
	placeholder bool
	// control is how the statements outside a body act on a transaction, a start or end winning over a savepoint.
	control txControl
}

// scanner is the state of one pass over a query.
type scanner struct {
	// query is the text as the caller wrote it.
	query string
	// sqlite reports whether the engine reads SQLite's quote forms, parameters and spaces.
	sqlite bool
	// isBackslashEscapePass reports whether the pass reads plain PostgreSQL strings with standard_conforming_strings off.
	isBackslashEscapePass bool
	// hasBackslashString reports whether a plain PostgreSQL string read so far holds a backslash.
	hasBackslashString bool
	// pos is the index of the next byte to read.
	pos int
	// out is the driver text built so far, empty until the first swap.
	out strings.Builder
	// copied is the index of the first query byte not yet in out.
	copied int
	// writes reports whether a token read so far makes the statement write.
	writes bool
	// sawWord reports whether a word was read.
	sawWord bool
	// afterSemicolon reports whether a semicolon was read.
	afterSemicolon bool
	// placeholder reports whether a question mark, or a $N after a named parameter, was read on SQLite.
	placeholder bool
	// named reports whether a named parameter was read on SQLite.
	named bool
	// prev is the previous token when it was a word, and empty otherwise.
	prev string
	// prev2 is the token before prev when it and prev were words, and empty otherwise.
	prev2 string
	// prev3 is the token before prev2 when it, prev2 and prev were words, and empty otherwise.
	prev3 string
	// statementWordCount counts the words read in the current statement after any EXPLAIN prefix, or since a body opened.
	statementWordCount int
	// statementControl is how the current statement acts on a transaction, from the words read so far.
	statementControl txControl
	// control is how the statements read so far act on a transaction, a start or end winning over a savepoint.
	control txControl
	// parenDepth counts the parentheses open in the current statement.
	parenDepth int
	// canOpenBody reports whether the current statement creates a trigger, function or procedure.
	canOpenBody bool
	// isInBody reports whether the scan is inside the body of a trigger, function or procedure.
	isInBody bool
}

// scan reads query for engine and returns what it learns, reading it twice when a PostgreSQL string holds a backslash.
func scan(query string, engine Engine) scanned {
	s := scanner{query: query, sqlite: engine == SQLite}
	s.readAll()
	control := s.control
	if s.hasBackslashString {
		control = max(control, backslashEscapesControl(query))
	}
	return scanned{text: s.text(), writes: s.writes || !s.sawWord, placeholder: s.placeholder, control: control}
}

// readAll reads every token of the query and ends its last statement.
func (s *scanner) readAll() {
	for s.pos < len(s.query) {
		s.step()
	}
	s.endStatement()
}

// text returns the driver text, the query itself when nothing was swapped.
func (s *scanner) text() string {
	if s.out.Cap() == 0 {
		return s.query
	}
	s.out.WriteString(s.query[s.copied:])
	return s.out.String()
}

// swap puts a question mark in place of the dollar sign at index at.
func (s *scanner) swap(at int) {
	if s.out.Cap() == 0 {
		s.out.Grow(len(s.query))
	}
	s.out.WriteString(s.query[s.copied:at])
	s.out.WriteByte('?')
	s.copied = at + 1
}

// step reads one token.
func (s *scanner) step() {
	c := s.query[s.pos]
	switch {
	case isSpaceByte(c):
		s.pos++
	case s.sqlite && strings.HasPrefix(s.query[s.pos:], byteOrderMark):
		s.pos += len(byteOrderMark)
	case isWordStart(c):
		s.word()
	case isDigitByte(c):
		s.number()
	case c == '(' || c == ')':
		s.readParen(c)
	default:
		s.symbol(c)
	}
}

// readParen reads a parenthesis and counts how deep the current statement nests them.
func (s *scanner) readParen(c byte) {
	if c == '(' {
		s.parenDepth++
	} else {
		s.parenDepth--
	}
	s.plain()
}

// number reads a number, with the identifier bytes after it on SQLite and its digits alone on PostgreSQL.
func (s *scanner) number() {
	if s.sqlite {
		s.pos = s.identEnd(s.pos + 1)
	} else {
		s.pos = s.digitsEnd(s.pos + 1)
	}
	s.other()
}

// symbol reads a token that starts with a byte outside spaces, words and numbers.
func (s *scanner) symbol(c byte) {
	switch c {
	case '\'', '"':
		s.quoted(c)
	case '`', '[':
		s.sqliteQuote(c)
	case ':', '@', '#':
		s.sqliteVariable()
	case '-':
		s.dash()
	case '/':
		s.slash()
	case '$':
		s.dollar()
	case '?':
		s.question()
	case ';':
		s.semicolon()
	default:
		s.plain()
	}
}

// plain reads one byte that is a token of its own.
func (s *scanner) plain() {
	s.pos++
	s.other()
}

// semicolon reads a semicolon, which ends the current statement.
func (s *scanner) semicolon() {
	s.plain()
	s.afterSemicolon = true
	s.endStatement()
}

// other records a token that is neither a space, a comment nor a word.
func (s *scanner) other() {
	if s.afterSemicolon {
		s.writes = true
	}
	s.prev3, s.prev2, s.prev = "", "", ""
}

// word reads a word, with the escape string it opens, and records whether it writes and how it acts on a transaction.
func (s *scanner) word() {
	start := s.pos
	s.pos = s.identEnd(start + 1)
	w := s.query[start:s.pos]
	isEscapePrefix := s.opensEscapeString(w)
	if s.afterSemicolon || isEscapePrefix || s.keywordWrites(w) {
		s.writes = true
	}
	s.sawWord = true
	s.statementWordCount++
	s.recordTxWord(w)
	s.prev3, s.prev2, s.prev = s.prev2, s.prev, w
	if isEscapePrefix {
		s.readEscapeString()
	}
}

// keywordWrites reports whether w makes the statement write in its place among the words read so far.
func (s *scanner) keywordWrites(w string) bool {
	if !s.sawWord {
		return !opensRead(w)
	}
	if isKeyword(w, "UPDATE") {
		forNoKey := isKeyword(s.prev, "KEY") && isKeyword(s.prev2, "NO") && isKeyword(s.prev3, "FOR")
		return !isKeyword(s.prev, "FOR") && !forNoKey
	}
	return isKeyword(w, "INSERT") || isKeyword(w, "DELETE") || isKeyword(w, "INTO")
}

// opensEscapeString reports whether w opens a PostgreSQL escape string.
func (s *scanner) opensEscapeString(w string) bool {
	return !s.sqlite && (w == "E" || w == "e") && s.byteIs(s.pos, '\'')
}

// readEscapeString reads a PostgreSQL escape string, with its backslash escapes and any quote that carries it on.
func (s *scanner) readEscapeString() {
	for i := s.pos + 1; i < len(s.query); i++ {
		switch {
		case s.query[i] == '\\', s.query[i] == '\'' && s.byteIs(i+1, '\''):
			i++
		case s.query[i] == '\'':
			continuationIndex := s.continuationQuote(i + 1)
			if continuationIndex < 0 {
				s.pos = i + 1
				s.other()
				return
			}
			i = continuationIndex
		}
	}
	s.unclosed()
}

// continuationQuote returns the index of the quote that carries on a string closed before i, or -1 when none does.
func (s *scanner) continuationQuote(i int) int {
	end := s.whitespaceEnd(i)
	if s.byteIs(end, '\'') && strings.ContainsAny(s.query[i:end], "\n\r") {
		return end
	}
	return -1
}

// whitespaceEnd returns the index after the run of spaces and line comments that starts at i.
func (s *scanner) whitespaceEnd(i int) int {
	for i < len(s.query) {
		switch {
		case isSpaceByte(s.query[i]):
			i++
		case s.query[i] == '-' && s.byteIs(i+1, '-'):
			end := s.lineEnd(i + 2)
			if end < 0 {
				return len(s.query)
			}
			i += end + 2
		default:
			return i
		}
	}
	return i
}

// spacesAndCommentsEnd returns the index after the run of spaces, line comments and block comments that starts at i.
func (s *scanner) spacesAndCommentsEnd(i int) int {
	i = s.whitespaceEnd(i)
	for s.byteIs(i, '/') && s.byteIs(i+1, '*') {
		end := s.commentEnd(i + 2)
		if end < 0 {
			return len(s.query)
		}
		i = s.whitespaceEnd(end)
	}
	return i
}

// quoted reads a string or quoted identifier closed by delim, where a doubled delim stays inside.
func (s *scanner) quoted(delim byte) {
	if delim == '\'' && s.isBackslashEscapePass {
		s.readEscapeString()
		return
	}
	i := s.pos + 1
	for {
		end := strings.IndexByte(s.query[i:], delim)
		if end < 0 {
			s.unclosed()
			return
		}
		s.backslash(delim, s.query[i:i+end])
		i += end + 1
		if i >= len(s.query) || s.query[i] != delim {
			s.pos = i
			s.other()
			return
		}
		i++
	}
}

// backslash marks a PostgreSQL string whose text holds a backslash as one that writes and that needs a second reading.
func (s *scanner) backslash(delim byte, text string) {
	if !s.sqlite && delim == '\'' && strings.IndexByte(text, '\\') >= 0 {
		s.writes = true
		s.hasBackslashString = true
	}
}

// sqliteQuote reads a backtick or bracket identifier on SQLite and a plain byte elsewhere.
func (s *scanner) sqliteQuote(c byte) {
	switch {
	case !s.sqlite:
		s.plain()
	case c == '[':
		s.bracket()
	default:
		s.quoted(c)
	}
}

// bracket reads a bracket identifier up to the first closing bracket.
func (s *scanner) bracket() {
	end := strings.IndexByte(s.query[s.pos+1:], ']')
	if end < 0 {
		s.unclosed()
		return
	}
	s.pos += end + 2
	s.other()
}

// dash reads a line comment or a minus sign.
func (s *scanner) dash() {
	if !s.byteIs(s.pos+1, '-') {
		s.plain()
		return
	}
	end := s.lineEnd(s.pos + 2)
	if end < 0 {
		s.pos = len(s.query)
		return
	}
	s.pos += end + 3
}

// lineEnd returns the offset from i of the byte that ends a line comment, or -1 when the comment runs to the end.
func (s *scanner) lineEnd(i int) int {
	if s.sqlite {
		return strings.IndexByte(s.query[i:], '\n')
	}
	return strings.IndexAny(s.query[i:], "\n\r")
}

// slash reads a block comment, or a slash.
func (s *scanner) slash() {
	if !s.byteIs(s.pos+1, '*') {
		s.plain()
		return
	}
	end := s.commentEnd(s.pos + 2)
	if end < 0 {
		s.unclosed()
		return
	}
	s.pos = end
}

// commentEnd returns the index after the block comment whose text starts at i, or -1 when it never closes.
func (s *scanner) commentEnd(i int) int {
	if !s.sqlite {
		return s.nestedCommentEnd(i)
	}
	end := strings.Index(s.query[i:], "*/")
	if end < 0 {
		return -1
	}
	return i + end + 2
}

// nestedCommentEnd returns commentEnd on PostgreSQL, where a comment inside a comment writes and needs its own close.
func (s *scanner) nestedCommentEnd(i int) int {
	depth := 1
	for i+1 < len(s.query) {
		switch s.query[i : i+2] {
		case "/*":
			s.writes = true
			depth++
			i += 2
		case "*/":
			depth--
			i += 2
			if depth == 0 {
				return i
			}
		default:
			i++
		}
	}
	return -1
}

// dollar reads a token that starts with a dollar sign.
func (s *scanner) dollar() {
	digitsEnd := s.digitsEnd(s.pos + 1)
	switch {
	case !s.sqlite:
		s.postgresDollar(digitsEnd)
	case digitsEnd > s.pos+1 && !s.identAt(digitsEnd):
		s.placeholder = s.placeholder || s.named
		s.swap(s.pos)
		s.pos = digitsEnd
		s.other()
	default:
		s.variable()
	}
}

// postgresDollar reads a $N parameter, a dollar quote that writes, or a lone dollar sign that writes before a name.
func (s *scanner) postgresDollar(digitsEnd int) {
	if digitsEnd == s.pos+1 {
		tagEnd := s.dollarTagEnd(digitsEnd)
		if s.byteIs(tagEnd, '$') {
			s.readDollarQuote(tagEnd + 1)
			return
		}
		s.writes = s.writes || s.identAt(digitsEnd)
	}
	s.pos = digitsEnd
	s.other()
}

// dollarTagEnd returns the index after the run of letters, digits and underscores of a dollar quote tag at i.
func (s *scanner) dollarTagEnd(i int) int {
	for i < len(s.query) && (isWordStart(s.query[i]) || isDigitByte(s.query[i])) {
		i++
	}
	return i
}

// readDollarQuote reads a dollar quote that writes, whose opening tag ends before bodyStart.
func (s *scanner) readDollarQuote(bodyStart int) {
	tag := s.query[s.pos:bodyStart]
	end := strings.Index(s.query[bodyStart:], tag)
	if end < 0 {
		s.unclosed()
		return
	}
	s.writes = true
	s.pos = bodyStart + end + len(tag)
	s.other()
}

// sqliteVariable reads a named parameter on SQLite and a plain byte elsewhere.
func (s *scanner) sqliteVariable() {
	if !s.sqlite {
		s.plain()
		return
	}
	s.variable()
}

// variable reads a SQLite named parameter with its double colon and parenthesis forms.
func (s *scanner) variable() {
	end, named := s.variableName(s.pos + 1)
	s.named = true
	s.pos = end
	if named && s.byteIs(end, '(') {
		s.variableCall()
		return
	}
	s.other()
}

// variableName returns the index after the SQLite parameter name that starts at i, and whether it holds a name byte.
func (s *scanner) variableName(i int) (int, bool) {
	named := false
	for i < len(s.query) {
		switch {
		case isIdentByte(s.query[i]):
			named = true
			i++
		case s.query[i] == ':' && s.byteIs(i+1, ':'):
			i += 2
		default:
			return i, named
		}
	}
	return i, named
}

// variableCall reads the parenthesis that ends a SQLite parameter name, up to the first closing parenthesis.
func (s *scanner) variableCall() {
	end := s.pos + 1
	for end < len(s.query) && s.query[end] != ')' && !isSpaceByte(s.query[end]) {
		end++
	}
	if !s.byteIs(end, ')') {
		s.unclosed()
		return
	}
	s.pos = end + 1
	s.other()
}

// question reads a question mark, with the digits SQLite reads after it, and flags it as a placeholder on SQLite.
func (s *scanner) question() {
	s.pos++
	if s.sqlite {
		s.placeholder = true
		s.pos = s.digitsEnd(s.pos)
	}
	s.other()
}

// unclosed ends the scan inside a quote, comment or parameter that never closes.
func (s *scanner) unclosed() {
	s.writes = true
	s.pos = len(s.query)
}

// byteIs reports whether the byte at i exists and equals b.
func (s *scanner) byteIs(i int, b byte) bool {
	return i < len(s.query) && s.query[i] == b
}

// identAt reports whether the byte at i exists and may continue an identifier.
func (s *scanner) identAt(i int) bool {
	return i < len(s.query) && isIdentByte(s.query[i])
}

// identEnd returns the index after the run of identifier bytes that starts at i.
func (s *scanner) identEnd(i int) int {
	for s.identAt(i) {
		i++
	}
	return i
}

// digitsEnd returns the index after the run of ASCII digits that starts at i.
func (s *scanner) digitsEnd(i int) int {
	for i < len(s.query) && isDigitByte(s.query[i]) {
		i++
	}
	return i
}

// opensRead reports whether w may open a statement that only reads.
func opensRead(w string) bool {
	return isKeyword(w, "SELECT") || isKeyword(w, "VALUES") || isKeyword(w, "WITH")
}

// isKeyword reports whether w is the upper case ASCII keyword kw in any letter case.
func isKeyword(w, kw string) bool {
	if len(w) != len(kw) {
		return false
	}
	for i := range len(w) {
		if w[i]&^0x20 != kw[i] {
			return false
		}
	}
	return true
}

// isSpaceByte reports whether c is an ASCII space, tab, line feed, vertical tab, form feed or carriage return.
func isSpaceByte(c byte) bool {
	return c == ' ' || ('\t' <= c && c <= '\r')
}

// isWordStart reports whether c may start a word.
func isWordStart(c byte) bool {
	lower := c | 0x20
	return c >= 0x80 || c == '_' || ('a' <= lower && lower <= 'z')
}

// isDigitByte reports whether c is an ASCII digit.
func isDigitByte(c byte) bool {
	return '0' <= c && c <= '9'
}

// isIdentByte reports whether c may continue an identifier.
func isIdentByte(c byte) bool {
	return isWordStart(c) || isDigitByte(c) || c == '$'
}
