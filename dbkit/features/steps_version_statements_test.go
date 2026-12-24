// SPDX-License-Identifier: Apache-2.0

package features_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/cucumber/godog"
	"github.com/pressly/goose/v3"

	"github.com/gopherium/framework/dbkit/postgres"
	"github.com/gopherium/framework/dbkit/postgres/pgtest"
	"github.com/gopherium/framework/dbkit/sqlite"
	"github.com/gopherium/framework/dbkit/sqlite/sqlitetest"
)

const (
	// serverVariable names the environment variable that holds the address of the PostgreSQL test server.
	serverVariable = "DBKIT_TEST_POSTGRES_URL"
	// versionTable is the owner's version table on either engine.
	versionTable = "owner_versions"
	// missingTable names a table no database of a scenario holds.
	missingTable = "missing_rows"
	// appliedVersionsQuery lists the versions the version table records as applied, in order, without goose's 0.
	appliedVersionsQuery = "SELECT version_id FROM " + versionTable + " WHERE is_applied AND version_id <> 0 ORDER BY id"
	// numberList matches a list of numbers such as 1, 1 and 2, or 1, 2 and 3.
	numberList = `(\d+(?:(?:, | and )\d+)*)`
	// postgresMaxConns caps the connections of each PostgreSQL handle.
	postgresMaxConns = 2
	// postgresFirstPlaceholder is the placeholder of the first argument of a PostgreSQL statement.
	postgresFirstPlaceholder = "$1"
	// postgresTableLookup answers whether the PostgreSQL table its one argument names exists.
	postgresTableLookup = "SELECT to_regclass($1) IS NOT NULL"
	// sqliteBusyTimeout is how long a SQLite connection waits for a lock.
	sqliteBusyTimeout = 5 * time.Second
	// sqliteBusyPoll is how often a busy SQLite open tries again.
	sqliteBusyPoll = 5 * time.Millisecond
	// sqliteCacheSize is the page cache of each SQLite connection in kibibytes.
	sqliteCacheSize = 2000
	// sqliteMaxConns caps the connections of each SQLite handle.
	sqliteMaxConns = 2
	// sqliteLockWait is how long a SQLite run of Migrate waits for the migration lock.
	sqliteLockWait = 20 * time.Second
	// sqliteLockPoll is how often a waiting SQLite run of Migrate tries the migration lock.
	sqliteLockPoll = 5 * time.Millisecond
	// sqliteFirstPlaceholder is the placeholder of the first argument of a SQLite statement.
	sqliteFirstPlaceholder = "?1"
	// sqliteTableLookup answers whether the SQLite table its one argument names exists.
	sqliteTableLookup = "SELECT EXISTS (SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = ?1)"
)

var (
	// numberPattern matches each number of a list.
	numberPattern = regexp.MustCompile(`\d+`)
	// emptyMigrator builds a PostgreSQL template that holds no table.
	emptyMigrator = pgtest.Migrator("dbkit-features-empty", func(context.Context, *sql.DB) error { return nil })
)

// engine is a database engine the scenarios run on.
type engine interface {
	// open returns a handle on a fresh database of the engine, closed when the test ends.
	open() (*sql.DB, error)
	// migrate runs the Migrate of the engine on db with the migrations of owner.
	migrate(ctx context.Context, db *sql.DB, owner ownerMigrations) error
	// firstPlaceholder returns the placeholder of the first argument of a statement.
	firstPlaceholder() string
	// tableLookup returns the query that answers whether the table its one argument names exists.
	tableLookup() string
}

// postgresEngine runs the scenarios on fresh databases of the server DBKIT_TEST_POSTGRES_URL names.
type postgresEngine struct {
	// t is the test whose end drops each database.
	t *testing.T
}

// open returns a handle on a fresh empty database of the test server, closed when the test ends.
func (e postgresEngine) open() (*sql.DB, error) {
	server := os.Getenv(serverVariable)
	if err := pgtest.CheckAddress(server); err != nil {
		return nil, fmt.Errorf("dbkit: the tests need %s, the address of a PostgreSQL server pgtest takes: %w",
			serverVariable, err)
	}
	handle, err := postgres.Open(pgtest.New(e.t, server, emptyMigrator), postgres.Options{MaxConns: postgresMaxConns})
	if err != nil {
		return nil, err
	}
	e.t.Cleanup(func() { closeAtEnd(e.t, handle) })
	return handle.DB, nil
}

// migrate runs the PostgreSQL Migrate on db with the migrations of owner.
func (postgresEngine) migrate(ctx context.Context, db *sql.DB, owner ownerMigrations) error {
	return postgres.Migrate(ctx, db, postgres.Migrations{
		Table:               versionTable,
		FS:                  owner.files,
		Go:                  owner.goMigrations,
		StatementsByVersion: statementsAs[postgres.VersionStatement](owner.statementsByVersion),
	})
}

// firstPlaceholder returns the placeholder of the first argument of a PostgreSQL statement.
func (postgresEngine) firstPlaceholder() string {
	return postgresFirstPlaceholder
}

// tableLookup returns the query that answers whether the PostgreSQL table its one argument names exists.
func (postgresEngine) tableLookup() string {
	return postgresTableLookup
}

// sqliteEngine runs the scenarios on fresh SQLite files in folders of a test.
type sqliteEngine struct {
	// t is the test whose end removes each file.
	t *testing.T
}

// open returns a handle on a fresh SQLite file, closed when the test ends.
func (e sqliteEngine) open() (*sql.DB, error) {
	return sqlitetest.Open(e.t, sqlite.Options{
		BusyTimeout: sqliteBusyTimeout,
		BusyPoll:    sqliteBusyPoll,
		CacheSize:   sqliteCacheSize,
		MaxConns:    sqliteMaxConns,
		Synchronous: sqlite.SynchronousNormal,
	}), nil
}

// migrate runs the SQLite Migrate on db with the migrations of owner.
func (sqliteEngine) migrate(ctx context.Context, db *sql.DB, owner ownerMigrations) error {
	return sqlite.Migrate(ctx, db, sqlite.Migrations{
		Table:               versionTable,
		FS:                  owner.files,
		Go:                  owner.goMigrations,
		LockWait:            sqliteLockWait,
		LockPoll:            sqliteLockPoll,
		StatementsByVersion: statementsAs[sqlite.VersionStatement](owner.statementsByVersion),
	})
}

// firstPlaceholder returns the placeholder of the first argument of a SQLite statement.
func (sqliteEngine) firstPlaceholder() string {
	return sqliteFirstPlaceholder
}

// tableLookup returns the query that answers whether the SQLite table its one argument names exists.
func (sqliteEngine) tableLookup() string {
	return sqliteTableLookup
}

// closeAtEnd closes c and fails t when it cannot.
func closeAtEnd(t *testing.T, c io.Closer) {
	if err := c.Close(); err != nil {
		t.Errorf("dbkit: close a test database: %v", err)
	}
}

// versionStatement is a statement and the values of its placeholders, in the shape of each engine's VersionStatement.
type versionStatement struct {
	// Query is the SQL text, with the placeholders of the scenario's engine.
	Query string
	// Args are the values of the placeholders of Query, in order.
	Args []any
}

// statementsAs returns statementsByVersion with each statement as the engine type S, and nil for a nil map.
func statementsAs[S postgres.VersionStatement | sqlite.VersionStatement](
	statementsByVersion map[int64]versionStatement,
) map[int64]S {
	if statementsByVersion == nil {
		return nil
	}
	statements := make(map[int64]S, len(statementsByVersion))
	for version, statement := range statementsByVersion {
		statements[version] = S(statement)
	}
	return statements
}

// ownerMigrations are the migrations of the scenario's owner and the statements of their versions.
type ownerMigrations struct {
	// files holds the owner's SQL migration files.
	files fstest.MapFS
	// goMigrations are the owner's Go migrations.
	goMigrations []*goose.Migration
	// statementsByVersion holds the statement of each version, nil until a step adds one.
	statementsByVersion map[int64]versionStatement
}

// versionStatementsWorld is the state of one version statement scenario.
type versionStatementsWorld struct {
	// engine is the database engine the scenario runs on.
	engine engine
	// db is the scenario's database.
	db *sql.DB
	// owner holds the migrations and statements Migrate runs.
	owner ownerMigrations
	// migrationVersions are the versions of the owner's migrations, in the order the steps added them.
	migrationVersions []int64
	// migrateErr is the error the last run of Migrate returned.
	migrateErr error
}

// migrationFileName returns the name of the SQL migration file of version.
func migrationFileName(version int64) string {
	return fmt.Sprintf("%05d_migration.sql", version)
}

// migrationTable returns the name of the table the migration of version creates.
func migrationTable(version int64) string {
	return fmt.Sprintf("migration_%d_rows", version)
}

// createTableStatement returns the statement that creates the table of the migration of version.
func createTableStatement(version int64) string {
	return "CREATE TABLE " + migrationTable(version) + " (version integer NOT NULL)"
}

// numbersOf returns the numbers of list, in order.
func numbersOf(list string) ([]int64, error) {
	var numbers []int64
	for _, digits := range numberPattern.FindAllString(list, -1) {
		number, err := strconv.ParseInt(digits, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("read the number %s: %w", digits, err)
		}
		numbers = append(numbers, number)
	}
	return numbers, nil
}

// openDatabaseWithTable opens a fresh database of the scenario's engine and creates table in it.
func (w *versionStatementsWorld) openDatabaseWithTable(ctx context.Context, table string) error {
	db, err := w.engine.open()
	if err != nil {
		return err
	}
	w.db = db
	if _, err := db.ExecContext(ctx, "CREATE TABLE "+table+" (version integer NOT NULL)"); err != nil {
		return fmt.Errorf("create the table %s: %w", table, err)
	}
	return nil
}

// addMigrationFile adds the SQL migration file of version that holds text.
func (w *versionStatementsWorld) addMigrationFile(version int64, text string) {
	w.owner.files[migrationFileName(version)] = &fstest.MapFile{Data: []byte(text)}
	w.migrationVersions = append(w.migrationVersions, version)
}

// addTableMigrations adds, for each version of list, a SQL migration that creates its own table.
func (w *versionStatementsWorld) addTableMigrations(list string) error {
	versions, err := numbersOf(list)
	if err != nil {
		return err
	}
	for _, version := range versions {
		w.addMigrationFile(version, "-- +goose Up\n"+createTableStatement(version)+";\n")
	}
	return nil
}

// addFailingMigration adds a SQL migration of version that deletes from a table no database holds.
func (w *versionStatementsWorld) addFailingMigration(version int64) {
	w.addMigrationFile(version, "-- +goose Up\nDELETE FROM "+missingTable+";\n")
}

// addNoTransactionMigration adds a SQL migration of version, marked NO TRANSACTION, that creates its own table.
func (w *versionStatementsWorld) addNoTransactionMigration(version int64) {
	w.addMigrationFile(version, "-- +goose NO TRANSACTION\n-- +goose Up\n"+createTableStatement(version)+";\n")
}

// addGoMigration adds a Go migration of version that creates its own table in a transaction.
func (w *versionStatementsWorld) addGoMigration(version int64) {
	createTable := func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, createTableStatement(version))
		return err
	}
	w.owner.goMigrations = append(w.owner.goMigrations,
		goose.NewGoMigration(version, &goose.GoFunc{RunTx: createTable}, nil))
	w.migrationVersions = append(w.migrationVersions, version)
}

// addVersionStatement adds the statement of version that writes version to table.
func (w *versionStatementsWorld) addVersionStatement(version int64, table string) {
	if w.owner.statementsByVersion == nil {
		w.owner.statementsByVersion = map[int64]versionStatement{}
	}
	w.owner.statementsByVersion[version] = versionStatement{
		Query: "INSERT INTO " + table + " (version) VALUES (" + w.engine.firstPlaceholder() + ")",
		Args:  []any{version},
	}
}

// addStatementForEachVersion adds, for each version of the owner's migrations, a statement that writes it to table.
func (w *versionStatementsWorld) addStatementForEachVersion(table string) {
	for _, version := range w.migrationVersions {
		w.addVersionStatement(version, table)
	}
}

// addFailingStatement adds the statement of version that writes to a table no database holds.
func (w *versionStatementsWorld) addFailingStatement(version int64) {
	w.addVersionStatement(version, missingTable)
}

// runMigrateOnce runs the Migrate of the scenario's engine and returns its error.
func (w *versionStatementsWorld) runMigrateOnce(ctx context.Context) error {
	if err := w.engine.migrate(ctx, w.db, w.owner); err != nil {
		return fmt.Errorf("the first run of Migrate: %w", err)
	}
	return nil
}

// runMigrate runs the Migrate of the scenario's engine and keeps its error.
func (w *versionStatementsWorld) runMigrate(ctx context.Context) {
	w.migrateErr = w.engine.migrate(ctx, w.db, w.owner)
}

// checkNoError checks that Migrate returned no error.
func (w *versionStatementsWorld) checkNoError() error {
	if w.migrateErr != nil {
		return fmt.Errorf("the error of Migrate is %v, want none", w.migrateErr)
	}
	return nil
}

// checkErrorFromMigration checks that Migrate returned goose's error of the failed migration of version.
func (w *versionStatementsWorld) checkErrorFromMigration(version int64) error {
	var partial *goose.PartialError
	if !errors.As(w.migrateErr, &partial) || partial.Failed.Source.Version != version {
		return fmt.Errorf("the error of Migrate is %v, want the error of the migration %d", w.migrateErr, version)
	}
	return nil
}

// checkErrorHolds checks that the error of Migrate holds text.
func (w *versionStatementsWorld) checkErrorHolds(text string) error {
	if w.migrateErr == nil || !strings.Contains(w.migrateErr.Error(), text) {
		return fmt.Errorf("the error of Migrate is %v, want one holding %q", w.migrateErr, text)
	}
	return nil
}

// checkErrorIs checks that the error of Migrate reads text.
func (w *versionStatementsWorld) checkErrorIs(text string) error {
	if w.migrateErr == nil || w.migrateErr.Error() != text {
		return fmt.Errorf("the error of Migrate is %v, want %q", w.migrateErr, text)
	}
	return nil
}

// numbersOfQuery returns the one integer column of each row query answers, in order.
func (w *versionStatementsWorld) numbersOfQuery(ctx context.Context, query string) (numbers []int64, err error) {
	rows, err := w.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("run %q: %w", query, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var number int64
		if err := rows.Scan(&number); err != nil {
			return nil, fmt.Errorf("read a row of %q: %w", query, err)
		}
		numbers = append(numbers, number)
	}
	return numbers, rows.Err()
}

// checkNumbersOfQuery checks that query answers exactly the numbers of list, in order.
func (w *versionStatementsWorld) checkNumbersOfQuery(ctx context.Context, query, list string) error {
	want, err := numbersOf(list)
	if err != nil {
		return err
	}
	got, err := w.numbersOfQuery(ctx, query)
	if err != nil {
		return err
	}
	if !slices.Equal(got, want) {
		return fmt.Errorf("%q answers %v, want %v", query, got, want)
	}
	return nil
}

// checkAppliedVersions checks that the version table records exactly the versions of list as applied, in order.
func (w *versionStatementsWorld) checkAppliedVersions(ctx context.Context, list string) error {
	return w.checkNumbersOfQuery(ctx, appliedVersionsQuery, list)
}

// checkTableNumbers checks that table holds exactly the numbers of list, each once.
func (w *versionStatementsWorld) checkTableNumbers(ctx context.Context, table, list string) error {
	return w.checkNumbersOfQuery(ctx, "SELECT version FROM "+table+" ORDER BY version", list)
}

// checkTableHoldsNoNumber checks that table holds no row.
func (w *versionStatementsWorld) checkTableHoldsNoNumber(ctx context.Context, table string) error {
	return w.checkTableNumbers(ctx, table, "")
}

// checkNoTable checks that the database holds no table named table.
func (w *versionStatementsWorld) checkNoTable(ctx context.Context, table string) error {
	var isPresent bool
	if err := w.db.QueryRowContext(ctx, w.engine.tableLookup(), table).Scan(&isPresent); err != nil {
		return fmt.Errorf("look for the table %s: %w", table, err)
	}
	if isPresent {
		return fmt.Errorf("the database holds the table %s, want none", table)
	}
	return nil
}

// checkNoVersionTable checks that the database holds no version table.
func (w *versionStatementsWorld) checkNoVersionTable(ctx context.Context) error {
	return w.checkNoTable(ctx, versionTable)
}

// checkNoMigrationTable checks that the database holds no table of the migration of version.
func (w *versionStatementsWorld) checkNoMigrationTable(ctx context.Context, version int64) error {
	return w.checkNoTable(ctx, migrationTable(version))
}

// initializeVersionStatements returns the initializer of the version statement steps, each scenario on its engine.
func initializeVersionStatements(scenarioEngine engine) func(*godog.ScenarioContext) {
	return func(sc *godog.ScenarioContext) {
		w := &versionStatementsWorld{engine: scenarioEngine, owner: ownerMigrations{files: fstest.MapFS{}}}
		sc.Step(`^a database that holds the table "([^"]*)"$`, w.openDatabaseWithTable)
		sc.Step(`^the owner's SQL migrations? `+numberList+`, which (?:creates|each create) a table$`,
			w.addTableMigrations)
		sc.Step(`^the owner adds the SQL migration (\d+), which creates a table$`, w.addTableMigrations)
		sc.Step(`^the owner's SQL migration (\d+), which fails$`, w.addFailingMigration)
		sc.Step(`^the owner's SQL migration (\d+), which is marked NO TRANSACTION and creates a table$`,
			w.addNoTransactionMigration)
		sc.Step(`^the owner's Go migration (\d+), which creates a table$`, w.addGoMigration)
		sc.Step(`^a statement for each version that writes its number to "([^"]*)"$`, w.addStatementForEachVersion)
		sc.Step(`^a statement for version (\d+)(?: alone)? that writes its number to "([^"]*)"$`,
			w.addVersionStatement)
		sc.Step(`^a statement for version (\d+) that fails$`, w.addFailingStatement)
		sc.Step(`^the owner ran Migrate once$`, w.runMigrateOnce)
		sc.Step(`^the owner runs Migrate$`, w.runMigrate)
		sc.Step(`^Migrate returns no error$`, w.checkNoError)
		sc.Step(`^Migrate returns an error from the migration (\d+)$`, w.checkErrorFromMigration)
		sc.Step(`^Migrate returns an error holding "([^"]*)"$`, w.checkErrorHolds)
		sc.Step(`^Migrate returns the error "([^"]*)"$`, w.checkErrorIs)
		sc.Step(`^the version table holds the versions? `+numberList+`(?: alone)?$`, w.checkAppliedVersions)
		sc.Step(`^"([^"]*)" holds the numbers? `+numberList+`(?:, once each| alone)?$`, w.checkTableNumbers)
		sc.Step(`^"([^"]*)" holds no number$`, w.checkTableHoldsNoNumber)
		sc.Step(`^the database holds no version table$`, w.checkNoVersionTable)
		sc.Step(`^the database holds no table of the migration (\d+)$`, w.checkNoMigrationTable)
	}
}
