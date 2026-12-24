// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
	"github.com/pressly/goose/v3/lock"
)

// Migrations are the migrations of one owner.
type Migrations struct {
	// Table is the version table, table or schema.table, lowercase parts of up to 63 bytes, none reserved, no pg_ schema.
	Table string
	// FS holds the owner's SQL migration files at its root, and nil means none.
	FS fs.FS
	// Go are the owner's Go migrations, each built with goose.NewGoMigration.
	Go []*goose.Migration
	// StatementsByVersion are the statements by SQL migration version, each run in the transaction of its version.
	StatementsByVersion map[int64]VersionStatement
}

// VersionStatement is a statement Migrate runs in the transaction of one SQL migration version.
type VersionStatement struct {
	// Query is the SQL text, with placeholders such as $1 and $2, and must not start or end a transaction.
	Query string
	// Args are the values of the placeholders of Query, in order.
	Args []any
}

var (
	// plainName matches one or two lowercase plain identifiers of at most 63 bytes each, joined by a dot.
	plainName = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}(\.[a-z_][a-z0-9_]{0,62})?$`)
	// reservedKeywords are the PostgreSQL 18 keywords of the categories R and T in pg_get_keywords().
	reservedKeywords = []string{
		"all", "analyse", "analyze", "and", "any", "array", "as", "asc", "asymmetric", "authorization", "binary",
		"both", "case", "cast", "check", "collate", "collation", "column", "concurrently", "constraint", "create",
		"cross", "current_catalog", "current_date", "current_role", "current_schema", "current_time",
		"current_timestamp", "current_user", "default", "deferrable", "desc", "distinct", "do", "else", "end",
		"except", "false", "fetch", "for", "foreign", "freeze", "from", "full", "grant", "group", "having", "ilike",
		"in", "initially", "inner", "intersect", "into", "is", "isnull", "join", "lateral", "leading", "left", "like",
		"limit", "localtime", "localtimestamp", "natural", "not", "notnull", "null", "offset", "on", "only", "or",
		"order", "outer", "overlaps", "placing", "primary", "references", "returning", "right", "select",
		"session_user", "similar", "some", "symmetric", "system_user", "table", "tablesample", "then", "to",
		"trailing", "true", "union", "unique", "user", "using", "variadic", "verbose", "when", "where", "window",
		"with",
	}
	// errNoHandle rejects a nil handle.
	errNoHandle = errors.New("dbkit: Migrate needs a database handle, got nil")
)

const (
	// schemaAbsent asks whether pg_namespace lacks the schema its one argument names.
	schemaAbsent = "SELECT NOT EXISTS (SELECT FROM pg_namespace WHERE nspname = $1)"
	// systemPrefix starts every schema name PostgreSQL keeps for itself.
	systemPrefix = "pg_"
)

// check returns the error for the first option Migrate rejects before it reads the migrations.
func (m Migrations) check() error {
	switch {
	case m.Table == "":
		return errors.New("dbkit: the option Table must name the version table")
	case !plainTable(m.Table):
		return fmt.Errorf("dbkit: the option Table must be a lowercase plain identifier of at most 63 bytes, "+
			"alone or after a schema and a dot, got %q", m.Table)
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
		}
		if err := m.checkStatementSource(sources[i]); err != nil {
			return err
		}
	}
	return nil
}

// checkStatementSource returns the error for a source that is no SQL migration goose runs in a transaction.
func (m Migrations) checkStatementSource(source *goose.Source) error {
	if source.Type != goose.TypeSQL {
		return fmt.Errorf("dbkit: the option StatementsByVersion holds version %d, a Go migration, "+
			"but only a SQL migration runs a statement in its transaction", source.Version)
	}
	text, err := fs.ReadFile(m.FS, source.Path)
	if err != nil {
		return fmt.Errorf("dbkit: read the SQL migration %s: %w", source.Path, err)
	}
	if isMarkedNoTransaction(string(text)) {
		return fmt.Errorf("dbkit: the option StatementsByVersion holds version %d, "+
			"whose SQL migration %s is marked NO TRANSACTION", source.Version, source.Path)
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

// plainTable reports whether table is a plain name with no reserved keyword as a part and no system prefix on a schema.
func plainTable(table string) bool {
	first, second, qualified := strings.Cut(table, ".")
	if qualified && strings.HasPrefix(first, systemPrefix) {
		return false
	}
	return plainName.MatchString(table) && !slices.Contains(reservedKeywords, first) &&
		!slices.Contains(reservedKeywords, second)
}

// schemaStore is goose's own PostgreSQL store of a schema-qualified version table that creates its absent schema.
type schemaStore struct {
	// StoreExtender is goose's own PostgreSQL store of the version table.
	database.StoreExtender
	// schema is the schema of the version table.
	schema string
}

// CreateVersionTable creates the schema of the version table when pg_namespace lacks it, then the version table.
func (s schemaStore) CreateVersionTable(ctx context.Context, db database.DBTxConn) error {
	var absent bool
	err := db.QueryRowContext(ctx, schemaAbsent, s.schema).Scan(&absent)
	if err == nil && absent {
		_, err = db.ExecContext(ctx, "CREATE SCHEMA "+pgx.Identifier{s.schema}.Sanitize())
	}
	if err != nil {
		return fmt.Errorf("dbkit: create the schema %s: %w", s.schema, err)
	}
	return s.StoreExtender.CreateVersionTable(ctx, db)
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

// storeOf returns goose's own PostgreSQL store of the version table of m, which runs the statements of m.
func storeOf(m Migrations) database.Store {
	store := must(database.NewStore(database.DialectPostgres, m.Table)).(database.StoreExtender)
	if schema, _, isQualified := strings.Cut(m.Table, "."); isQualified {
		store = schemaStore{StoreExtender: store, schema: schema}
	}
	return statementStore{StoreExtender: store, statementsByVersion: m.StatementsByVersion}
}

// providerOf returns goose's runner of m on db, or the error for a statement of m its version cannot run.
func providerOf(db *sql.DB, m Migrations) (*goose.Provider, error) {
	provider, err := goose.NewProvider(goose.DialectCustom, db, m.FS,
		goose.WithStore(storeOf(m)),
		goose.WithDisableGlobalRegistry(true),
		goose.WithGoMigrations(m.Go...),
		goose.WithSessionLocker(must(lock.NewPostgresSessionLocker())),
	)
	if err != nil {
		return nil, fmt.Errorf("dbkit: build the migration runner of %s: %w", m.Table, err)
	}
	if err := m.checkStatements(provider.ListSources()); err != nil {
		return nil, err
	}
	return provider, nil
}

// Migrate applies every pending migration of m to db under goose's advisory lock, creating an absent schema of Table.
func Migrate(ctx context.Context, db *sql.DB, m Migrations) error {
	if db == nil {
		return errNoHandle
	}
	if err := m.check(); err != nil {
		return err
	}
	provider, err := providerOf(db, m)
	if err != nil {
		return err
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("dbkit: run the migrations of %s: %w", m.Table, err)
	}
	return nil
}
