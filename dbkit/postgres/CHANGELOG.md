# Changelog

All notable changes to the `dbkit/postgres` module are documented in
this file. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the
module follows [Semantic Versioning](https://semver.org/). While at
v0.x, minor releases may contain breaking changes.

Releases of this module are tagged `dbkit/postgres/vX.Y.Z`.

## [Unreleased]

### Added

- `Options.LockTimeout`, which caps each lock wait in PostgreSQL on every connection. Zero keeps the address or server setting. `Migrate` still waits for another `Migrate` to finish.
- `PoolSizeSettingError`, whose `Key` names the pool size setting that `Open` rejects in an address.
- `Migrations.StatementsByVersion`, a statement for each SQL migration version, which `Migrate` runs in the version's own transaction.

### Changed

- The module needs Go 1.27.5.
- **Breaking.** `Open` rejects a `pool_max_conn_idle_time` of zero or less.

## [0.4.0] - 2026-11-02

### Added

- `HandOver`, which gives a plain role a database and what it holds, and `OwnerSteps`, which lists the steps first.
- `ErrNotSuperuser`, `ErrNotPlainRole` and `ErrRoleName`, which refuse a connection that is no superuser, a role that can reach the database server, and a role name that is empty or longer than the server keeps.
- `ReachesServer`, which reports whether the role a connection logs in as can reach the database server, by the same list `HandOver` refuses.

### Changed

- The module needs Go 1.27.3.

## [0.3.0] - 2026-10-12

### Added

- `pgtest.CheckAddress`, which returns every refusal of `pgtest.New`, those of `postgres.CheckAddress` included, marked `dbkit.ErrAddress` and never echoing the address.

### Changed

- `pgtest.New` and `pgtest.NewSwept` refuse a `pool_` key with no dot in the server address or its service file.

### Fixed

- `pgtest.NewSwept` checks the address before it sweeps, so a refused address never connects to the server.
- `Classify` classes 23001 as `dbkit.ErrForeignKey`, the code PostgreSQL 18 raises when an `ON DELETE RESTRICT` or `ON UPDATE RESTRICT` key stops a change.

## [0.2.0] - 2026-10-10

### Added

- `pgtest.NewSwept`, which sweeps a server's stale test databases at
  most once per test process and address, then answers `New`. A failed
  sweep is logged on the test and the tests go on.

## [0.1.0] - 2026-10-09

### Added

- `CheckAddress`, which checks a PostgreSQL address before pgx reads it, every refused address marked `dbkit.ErrAddress` and never echoed.
- `CheckAddress` refuses a URL address with more than one `@` before the first `/`, or an `@` there after a `?` or `#`, and says to write `?` as `%3F`, `#` as `%23` and `@` as `%40`.
- `CheckAddress` refuses a raw `#` anywhere in a URL address and says to write `%23`.
- `CheckAddress` refuses a raw space or control character, a `%` that starts no escape or escapes a NUL, and a user or password character pgx 5.10 cannot read, in a URL address.
- `CheckAddress` refuses a raw `+`, a semicolon, a pair with no `=` or two, a key set twice (`dbname` and `database` count as one) and the `ssl` key in the query of a URL address.
- `CheckAddress` refuses a URL host list with an empty host or with a port on some hosts only, and a path whose database name starts with `/`.
- `CheckAddress` refuses a backslash, and an empty host in a `host` list, in a keyword and value address.
- `CheckAddress` refuses an empty or blank address, which pgx would fill from the `PG*` environment variables.
- `CheckAddress` accepts a keyword and value address, such as `host=db user=u`.
- `Options`, with `MaxConns` required, from 2 to 2147483647.
- `Open`, a `Handle` with one `pgxpool.Pool` and a `database/sql` view of it, both under the one cap of `MaxConns`.
- `Open` connects to nothing, the pool keeps no minimum of idle connections, and the view keeps no idle connection of its own.
- `Open` refuses `pool_max_conns`, `pool_min_conns` and `pool_min_idle_conns` in the address and names the key.
- `Open` refuses `pool_health_check_period` and `pool_max_conn_lifetime` at zero or below, and `pool_max_conn_lifetime_jitter` below zero, and names the key but never its value.
- `Open` refuses `pool_ping_timeout`, which pgx 5.10 sends to the server as a setting.
- `Open` refuses an address pgx cannot parse with a fixed message that holds none of pgx's text.
- `Handle.Close`, which closes the view, then the pool.
- `Classify`, which wraps a server error in its `dbkit` error class: 23505 unique, 23503 foreign key, 23502 not null and 23514 check.
- `Classify` reads 55P03, 40001 and 40P01 as `dbkit.ErrBusy` and leaves 57014 (`statement_timeout`) unclassed.
- `Migrate` and `Migrations`, one owner's goose migrations under goose's session advisory lock with its default lock id.
- `Migrate` takes Go migrations only from `Migrations.Go`, never from goose's global registry.
- `Migrate` refuses a nil handle, a nil entry in `Go`, and a `Table` that is not a lowercase plain name of at most 63 bytes, alone or after a schema and a dot.
- `Migrate` refuses a `Table` with a part that is a reserved PostgreSQL keyword, or with a schema that starts with `pg_`.
- `Migrate` creates the absent schema of a schema-qualified `Table` before the version table, and needs no CREATE right on the database when that schema exists.
- `Migrate` names the owner's `Table` in every error of goose.
- `pgtest.New`, the escaped address of a fresh database cut from a template that its migrator builds once per hash.
- `pgtest.New` refuses a keyword and value address, and an address whose host holds a colon, such as an IPv6 literal, marked `dbkit.ErrAddress`.
- `pgtest.New` parses the address with pgx first, and refuses one pgx cannot parse with a fixed message that names no part of it.
- `pgtest.New` refuses `password` and `sslpassword` in the address query, marked `dbkit.ErrAddress`.
- `pgtest.New` refuses `user`, `host`, `port`, `dbname` and `database` in the address query, which would move every test database.
- `pgtest.New` gives pgtestdb the password pgx finds in `PGPASSWORD` or the passfile when the address has none.
- `pgtest.New` keeps every query option of the address, such as `sslmode`, on each test database.
- `pgtest.Migrator`, a pgtestdb migrator built from a hash and a migrate function, whose `Hash` refuses an empty hash or a nil function.
- `pgtest.URL`, the address of a `pgtestdb.Config` with its user, password and database name escaped.
- `pgtest.Sweep`, which drops each pgtestdb instance older than `olderThan` with no session on it, and returns the names it dropped.
- `pgtest.Sweep` refuses an `olderThan` at or below zero, and keeps templates and every database that is not an instance.
- `pgtest.Sweep` runs a plain `DROP DATABASE` and leaves out a database that is gone before its drop.
- `pgtest.Sweep` names the rights it needs when its role may not run `pg_stat_file`.

### Security

- Requires `golang.org/x/text` v0.41.0, which fixes GO-2026-6629.
- Requires Go 1.27.2, which fixes GO-2026-6607 in `crypto/tls`.

[0.4.0]: https://github.com/gopherium/framework/releases/tag/dbkit%2Fpostgres%2Fv0.4.0
[0.3.0]: https://github.com/gopherium/framework/releases/tag/dbkit%2Fpostgres%2Fv0.3.0
[0.2.0]: https://github.com/gopherium/framework/releases/tag/dbkit%2Fpostgres%2Fv0.2.0
[0.1.0]: https://github.com/gopherium/framework/releases/tag/dbkit%2Fpostgres%2Fv0.1.0
