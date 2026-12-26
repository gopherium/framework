# Changelog

All notable changes to the `dbkit` module are documented in this
file. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the
module follows [Semantic Versioning](https://semver.org/). While at
v0.x, minor releases may contain breaking changes.

Releases of this module are tagged `dbkit/vX.Y.Z`.

## [Unreleased]

### Added

- `ErrTransactionControl`, when a share rejects a statement that starts or ends a transaction, or a savepoint outside one.
- `ErrTransactionRolledBack`, when a failed statement made SQLite roll the transaction of a share back.

### Changed

- The module needs Go 1.27.5.

### Fixed

- A share rejects `BEGIN`, `COMMIT` and the other transaction statements, and a savepoint outside its own transactions, so no pooled connection stays inside a transaction.
- On SQLite, a share's transaction rejects every statement once SQLite rolled it back by itself, so no write lands outside it. Its `Commit` then returns an error and its `Rollback` nil.

## [0.3.0] - 2026-10-15

### Added

- `InTx`, which runs a function in one write transaction on a plain `*sql.DB`, rolls back when it does not return nil, commits otherwise and joins a failed rollback to its error.

## [0.2.0] - 2026-10-10

### Added

- `EscapeLike`, a search term with `%`, `_` and `\` escaped by a backslash, matched as `LIKE $1 ESCAPE $2` with the backslash bound to `$2`.

### Changed

- The module needs Go 1.27.2.

## [0.1.0] - 2026-10-07

### Added

- `Engine`, with `Postgres` and `SQLite`.
- `EngineOf` and `SQLitePath`, reading the engine and the SQLite file from an address, every refused address marked `ErrAddress`.
- `ErrBusy`, `ErrUnique`, `ErrForeignKey`, `ErrNotNull` and `ErrCheck`, the error classes each engine's `Classify` returns.
- `Function`, `FunctionList` and `NewFunctionList`, the Go functions SQL may call, and `CaseFold`.
- `Time`, a time stored as UTC microseconds in an `INTEGER` column.
- `Snapshotter`, `Snapshot` and `Checkpoint`, the copy of a live database.
- `Share` and `NewShare`, a capped, timed and counted share of one handle, with `Rows`, `Row` and `Tx`.
- The share rewrites `$N` to `?N` on SQLite and refuses there, with `ErrPlaceholder`, a bare `?`, a `?N` and a `$N` after a named parameter.
- `Rows.Scan` and `Row.Scan` refuse a `*sql.RawBytes` destination.
- `Observer`, `Statement` and `Kind`, seeing every statement before it runs, and `ErrRefused`.
- `QueryBudget`, `QueryCount` and `QueriesIn`, counting statements per request.
- `ErrShareFull`, when no slot frees before the statement deadline.

[0.3.0]: https://github.com/gopherium/framework/releases/tag/dbkit%2Fv0.3.0
[0.2.0]: https://github.com/gopherium/framework/releases/tag/dbkit%2Fv0.2.0
[0.1.0]: https://github.com/gopherium/framework/releases/tag/dbkit%2Fv0.1.0
