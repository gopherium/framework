// SPDX-License-Identifier: Apache-2.0

package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
)

// Migrations are the migrations of one owner and how a run of them waits for the migration lock.
type Migrations struct {
	// Table is the owner's version table, a plain identifier that is no SQLite keyword and starts with no sqlite_.
	Table string
	// FS holds the owner's SQL migration files at its root, and nil means none.
	FS fs.FS
	// Go are the owner's Go migrations, each built with goose.NewGoMigration.
	Go []*goose.Migration
	// LockWait is how long a run waits for the migration lock, above zero.
	LockWait time.Duration
	// LockPoll is how often a waiting run tries the migration lock, above zero.
	LockPoll time.Duration
	// StatementsByVersion are the statements by SQL migration version, each run in the transaction of its version.
	StatementsByVersion map[int64]VersionStatement
}

// VersionStatement is a statement Migrate runs in the transaction of one SQL migration version.
type VersionStatement struct {
	// Query is the SQL text, with placeholders such as ?1 and ?2, and must not start or end a transaction.
	Query string
	// Args are the values of the placeholders of Query, in order.
	Args []any
}

const (
	// mainPath reads the path of the main database file of a connection.
	mainPath = "SELECT file FROM pragma_database_list WHERE name = 'main'"
	// lockSuffix ends the name of the migration lock file beside a database file.
	lockSuffix = ".migrate.lock"
	// migrationLockName names the migration lock in its errors.
	migrationLockName = "migration lock"
	// reservedPrefix starts every table name SQLite keeps for itself, in upper case.
	reservedPrefix = "SQLITE_"
)

var (
	// plainIdentifier matches a name of ASCII letters, digits and underscores that starts with no digit.
	plainIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// keywords are the SQLite keywords in upper case.
	keywords = []string{
		"ABORT", "ACTION", "ADD", "AFTER", "ALL", "ALTER", "ALWAYS", "ANALYZE", "AND", "AS", "ASC", "ATTACH",
		"AUTOINCREMENT", "BEFORE", "BEGIN", "BETWEEN", "BY", "CASCADE", "CASE", "CAST", "CHECK", "COLLATE",
		"COLUMN", "COMMIT", "CONFLICT", "CONSTRAINT", "CREATE", "CROSS", "CURRENT", "CURRENT_DATE", "CURRENT_TIME",
		"CURRENT_TIMESTAMP", "DATABASE", "DEFAULT", "DEFERRABLE", "DEFERRED", "DELETE", "DESC", "DETACH",
		"DISTINCT", "DO", "DROP", "EACH", "ELSE", "END", "ESCAPE", "EXCEPT", "EXCLUDE", "EXCLUSIVE", "EXISTS",
		"EXPLAIN", "FAIL", "FILTER", "FIRST", "FOLLOWING", "FOR", "FOREIGN", "FROM", "FULL", "GENERATED", "GLOB",
		"GROUP", "GROUPS", "HAVING", "IF", "IGNORE", "IMMEDIATE", "IN", "INDEX", "INDEXED", "INITIALLY", "INNER",
		"INSERT", "INSTEAD", "INTERSECT", "INTO", "IS", "ISNULL", "JOIN", "KEY", "LAST", "LEFT", "LIKE", "LIMIT",
		"MATCH", "MATERIALIZED", "NATURAL", "NO", "NOT", "NOTHING", "NOTNULL", "NULL", "NULLS", "OF", "OFFSET",
		"ON", "OR", "ORDER", "OTHERS", "OUTER", "OVER", "PARTITION", "PLAN", "PRAGMA", "PRECEDING", "PRIMARY",
		"QUERY", "RAISE", "RANGE", "RECURSIVE", "REFERENCES", "REGEXP", "REINDEX", "RELEASE", "RENAME", "REPLACE",
		"RESTRICT", "RETURNING", "RIGHT", "ROLLBACK", "ROW", "ROWS", "SAVEPOINT", "SELECT", "SET", "TABLE", "TEMP",
		"TEMPORARY", "THEN", "TIES", "TO", "TRANSACTION", "TRIGGER", "UNBOUNDED", "UNION", "UNIQUE", "UPDATE",
		"USING", "VACUUM", "VALUES", "VIEW", "VIRTUAL", "WHEN", "WHERE", "WINDOW", "WITH", "WITHOUT",
	}
	// errNoHandle rejects a nil handle.
	errNoHandle = errors.New("dbkit: Migrate needs a database handle, got nil")
	// errNoFile rejects a handle whose main database has no file.
	errNoFile = errors.New("dbkit: Migrate needs a database file, and the handle has none")
)

// fileLocker holds an exclusive lock on one lock file.
type fileLocker struct {
	// name names the lock in its errors.
	name string
	// path is the path of the lock file.
	path string
	// database is the path of the database file whose owner a run as root gives a lock file it creates.
	database string
	// wait is how long lock waits for the lock.
	wait time.Duration
	// poll is how often lock tries the lock while it waits.
	poll time.Duration
	// file is the open lock file while the lock is held.
	file *os.File
}

// unlock releases the lock and keeps the lock file.
func (l *fileLocker) unlock() error {
	return l.file.Close()
}

// noLocker is a goose session locker that locks nothing.
type noLocker struct{}

// SessionLock locks nothing.
func (noLocker) SessionLock(context.Context, *sql.Conn) error {
	return nil
}

// SessionUnlock unlocks nothing.
func (noLocker) SessionUnlock(context.Context, *sql.Conn) error {
	return nil
}

// check returns the error for the first option Migrate rejects before it reads the migrations.
func (m Migrations) check() error {
	switch {
	case m.Table == "":
		return errors.New("dbkit: the option Table must name the version table")
	case !plainTable(m.Table):
		return fmt.Errorf("dbkit: the option Table must be a plain identifier of ASCII letters, digits and "+
			"underscores, got %q", m.Table)
	case m.LockWait <= 0:
		return fmt.Errorf("dbkit: the option LockWait must stand above zero, got %v", m.LockWait)
	case m.LockPoll <= 0:
		return fmt.Errorf("dbkit: the option LockPoll must stand above zero, got %v", m.LockPoll)
	}
	if i := slices.Index(m.Go, nil); i >= 0 {
		return fmt.Errorf("dbkit: the option Go holds nil at index %d", i)
	}
	return nil
}

// checkStatements returns the error for the first statement of m that no migration of sources can run.
func (m Migrations) checkStatements(sources []*goose.Source) error {
	for _, version := range slices.Sorted(maps.Keys(m.StatementsByVersion)) {
		i := slices.IndexFunc(sources, func(source *goose.Source) bool { return source.Version == version })
		switch {
		case m.StatementsByVersion[version].Query == "":
			return fmt.Errorf("dbkit: the option StatementsByVersion holds version %d with an empty Query", version)
		case i < 0:
			return fmt.Errorf("dbkit: the option StatementsByVersion holds version %d, which no migration has", version)
		case sources[i].Type != goose.TypeSQL:
			return fmt.Errorf("dbkit: the option StatementsByVersion holds version %d, a Go migration, "+
				"but only a SQL migration runs a statement in its transaction", version)
		}
	}
	return nil
}

// plainTable reports whether name is a plain identifier that is no SQLite keyword and has no reserved prefix.
func plainTable(name string) bool {
	upper := strings.ToUpper(name)
	return plainIdentifier.MatchString(name) && !slices.Contains(keywords, upper) &&
		!strings.HasPrefix(upper, reservedPrefix)
}

// checkTransactions returns the error for the first SQL migration of fsys that goose would run outside a transaction.
func checkTransactions(fsys fs.FS) error {
	if fsys == nil {
		return nil
	}
	names, err := fs.Glob(fsys, "*.sql")
	if err != nil {
		return fmt.Errorf("dbkit: list the SQL migrations: %w", err)
	}
	for _, name := range names {
		text, err := fs.ReadFile(fsys, name)
		if err != nil {
			return fmt.Errorf("dbkit: read the SQL migration %s: %w", name, err)
		}
		if isMarkedNoTransaction(string(text)) {
			return fmt.Errorf("dbkit: the SQL migration %s is marked NO TRANSACTION, "+
				"and Migrate runs every SQL migration in one transaction", name)
		}
	}
	return nil
}

// isMarkedNoTransaction reports whether text holds a line goose reads as its NO TRANSACTION annotation.
func isMarkedNoTransaction(text string) bool {
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "--") || !strings.Contains(line, "+goose") {
			continue
		}
		annotation := strings.Replace(strings.ReplaceAll(line, "--", ""), "+goose", "", 1)
		if strings.EqualFold(strings.TrimSpace(annotation), "NO TRANSACTION") {
			return true
		}
	}
	return false
}

// mainFilePath returns the path of the main database file of db, or "" when its main database has no file.
func mainFilePath(ctx context.Context, db *sql.DB) (string, error) {
	var path string
	err := db.QueryRowContext(ctx, mainPath).Scan(&path)
	if _, isOpenError := errors.AsType[*openError](err); isOpenError {
		return "", err
	}
	if err != nil {
		return "", fmt.Errorf("dbkit: read the database path: %w", err)
	}
	return path, nil
}

// databasePath returns the path of the main database file of db.
func databasePath(ctx context.Context, db *sql.DB) (string, error) {
	path, err := mainFilePath(ctx, db)
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", errNoFile
	}
	return path, nil
}

// statementStore is a store of the version table that runs the statement of each version after the version's row.
type statementStore struct {
	// StoreExtender is the store that writes the rows of the version table.
	database.StoreExtender
	// statementsByVersion are the statements by SQL migration version.
	statementsByVersion map[int64]VersionStatement
}

// Insert writes the row of the version of req on db, then runs the statement of the version on db.
func (s statementStore) Insert(ctx context.Context, db database.DBTxConn, req database.InsertRequest) error {
	if err := s.StoreExtender.Insert(ctx, db, req); err != nil {
		return err
	}
	statement, hasStatement := s.statementsByVersion[req.Version]
	if !hasStatement {
		return nil
	}
	if _, err := db.ExecContext(ctx, statement.Query, statement.Args...); err != nil {
		return fmt.Errorf("dbkit: run the statement of version %d: %w", req.Version, err)
	}
	return nil
}

// must returns value, and panics with err when err is set.
func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

// storeOf returns goose's own SQLite store of the version table of m, which runs the statements of m.
func storeOf(m Migrations) database.Store {
	store := must(database.NewStore(database.DialectSQLite3, m.Table)).(database.StoreExtender)
	return statementStore{StoreExtender: store, statementsByVersion: m.StatementsByVersion}
}

// providerOf returns goose's runner of m on db, or the error for a statement of m its version cannot run.
func providerOf(db *sql.DB, m Migrations) (*goose.Provider, error) {
	provider, err := goose.NewProvider(goose.DialectCustom, db, m.FS,
		goose.WithStore(storeOf(m)),
		goose.WithDisableGlobalRegistry(true),
		goose.WithGoMigrations(m.Go...),
		goose.WithSessionLocker(noLocker{}),
	)
	if err != nil {
		return nil, fmt.Errorf("dbkit: build the migration runner of %s: %w", m.Table, err)
	}
	if err := m.checkStatements(provider.ListSources()); err != nil {
		return nil, err
	}
	return provider, nil
}

// Migrate applies every pending migration of m to the database of db while it holds the lock file beside it.
func Migrate(ctx context.Context, db *sql.DB, m Migrations) (err error) {
	if db == nil {
		return errNoHandle
	}
	if err := m.check(); err != nil {
		return err
	}
	if err := checkTransactions(m.FS); err != nil {
		return err
	}
	provider, err := providerOf(db, m)
	if err != nil {
		return err
	}
	path, err := databasePath(ctx, db)
	if err != nil {
		return err
	}
	locker := &fileLocker{
		name: migrationLockName, path: path + lockSuffix, database: path, wait: m.LockWait, poll: m.LockPoll,
	}
	if err := locker.lock(ctx); err != nil {
		return fmt.Errorf("dbkit: run the migrations of %s: %w", m.Table, err)
	}
	defer func() { err = errors.Join(err, locker.unlock()) }()
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("dbkit: run the migrations of %s: %w", m.Table, err)
	}
	return nil
}
