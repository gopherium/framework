# Changelog

All notable changes to the `dbkit/sqlite` module are documented in
this file. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the
module follows [Semantic Versioning](https://semver.org/). While at
v0.x, minor releases may contain breaking changes.

Releases of this module are tagged `dbkit/sqlite/vX.Y.Z`.

## [Unreleased]

### Added

- `Migrations.StatementsByVersion`, a statement for each SQL migration version, which `Migrate` runs in the version's own transaction.

### Changed

- **Breaking.** `Open` rejects a path that is a folder or not a regular file, and a database file whose permissions or read-only file system deny this process a write. It also rejects a file whose folder this process cannot write, while the `-wal` or the `-shm` file is missing.
- The module needs Go 1.27.5.
- The error of `Open` for a missing database file without `Create` matches `fs.ErrNotExist`.
- The error of a connection that fails to open names the database file, unless the database is busy or the context ended.
- `Migrate` and `Snapshot` return an error that names the file without "read the database path" before it.

## [0.5.0] - 2026-12-01

### Added

- `ErrUnsupportedFileSystem` and `UnsupportedFileSystemError`, the error of a snapshot whose folder is on a network or FUSE file system, or on one that cannot move a file without replacing one.
- `Fingerprint`, a SHA-256 of the schema and the rows of the main database, read in one read-only transaction, without the rows a `Leave` names.
- `ErrNoSpace` and `SpaceError`, the error of a snapshot whose target folder has less free space than the copy and the margin.
- `ErrSnapshotExists`, which a snapshot error matches when a file already holds the target.
- `ErrSnapshotUnsynced`, which a snapshot error matches when the copy is in place but its folder failed to sync.
- `SnapshotOptions.Mode`, which narrows the permission bits of each copy below those of the live file and must keep the owner's read and write.
- `ErrRestrict`, the class `Classify` gives a delete or update that a RESTRICT foreign key stops. It also matches `dbkit.ErrForeignKey`.

### Changed

- **Breaking.** Requires `modernc.org/sqlite` v1.62.0 and `modernc.org/libc` v1.80.1, and `LibcVersion` is v1.80.1.
- The error of a delete or update that a RESTRICT foreign key stops reads "dbkit: a foreign key constraint failed: another row still refers to the row: ", then the driver's message.
- A trigger abort whose message holds more than "FOREIGN KEY constraint failed" no longer matches `dbkit.ErrForeignKey`.
- **Breaking.** `NewSnapshotter` takes `SnapshotOptions`. Pass `sqlite.SnapshotOptions{}` for no margin and the live file's mode.
- **Breaking.** A snapshot fails with `ErrNoSpace` before it writes the copy when the target folder has less free space than the used pages of the database plus `SnapshotOptions.Margin`.
- **Breaking.** `Snapshot` rejects a target folder on a network file system, or on Linux a FUSE one, before it takes the lock, so a missing folder now fails at that read unless the snapshot runs as root.
- **Breaking.** `Open` and `Snapshot` also reject IBRIX, StorNext, Oracle ACFS and the VMware shared folders of the old vmhgfs kernel module on Linux, and every file system macOS does not mark local.
- A snapshot whose folder cannot move a file without replacing one fails with an error that names the folder and says to write snapshots to a local folder.
- The error of a target that already exists reads "dbkit: the snapshot target already exists: " and the target.
- The error of a copy in place whose folder failed to sync reads "dbkit: the snapshot is in place but its folder failed to sync: ", then the target and the cause.
- The module needs Go 1.27.4.

## [0.4.0] - 2026-10-31

### Changed

- **Breaking.** A lock wait while reading a later row of a query, closing its rows or committing a transaction now ends when the context of the query or of `BeginTx` ends. It then answers that context's error alone, not `dbkit.ErrBusy`, and so does an `InTx` error from its commit.
- **Breaking.** A share's `Tx.Commit` that waits for a lock now ends with the context of `Begin` or at the transaction timeout. Its error matches that context error, not `dbkit.ErrBusy`.
- Requires `modernc.org/sqlite` v1.61.1.

## [0.3.0] - 2026-10-22

### Changed

- **Breaking.** Requires `modernc.org/sqlite` v1.61.0 and `modernc.org/libc` v1.79.0, and `LibcVersion` is v1.79.0.
- **Breaking.** A `BeginTx` error after its context ends matches only the context error, no longer `dbkit.ErrBusy`, unless opening its connection answered busy.
- **Breaking.** A lock wait that starts while reading a later row of a query, or closing its rows, ends at `BusyTimeout` and not with the query's context.
- **Breaking.** A connection waiting for a lock tries again on SQLite's own schedule, up to every 100ms, so `BusyPoll` only paces opening a connection.
- Each connection waits for a lock through the driver's own busy handler, so `PRAGMA busy_timeout` reads `BusyTimeout` again.
- `sql.Conn.Raw` hands out the driver's own connection again.
- The module needs Go 1.27.3.

### Removed

- dbkit's own busy handler and its read of a private field of the driver.

## [0.2.0] - 2026-10-20

### Added

- `Faults.FailNextRollback`, which makes the next rollback answer the chosen error once and still end its transaction.

### Changed

- **Breaking.** `Options.BusyPoll` is required, how often a waiting connection tries a lock again, from 1ms up to `BusyTimeout`. Set it from a setting of your own. Keep it small, because each opening try can block for about one `BusyPoll`.
- Each connection waits for a lock through dbkit's own busy handler, so `PRAGMA busy_timeout` reads 0, and setting that pragma brings back a wait that ignores the context.
- `sql.Conn.Raw` hands out a dbkit wrapper, so the driver's methods outside `database/sql`'s interfaces, such as `Serialize`, `NewBackup` and the hooks, are no longer reachable through it.
- The module needs Go 1.27.2.
- Requires `dbkit` 0.3.0.

### Fixed

- A statement, prepared statement, `BeginTx` or snapshot checkpoint waiting for a lock stops once its context ends, and so does reading or closing a query's rows. A `BeginTx` error after its context ends also matches the context error.
- A first connection to a file that another process is switching to WAL tries again every `BusyPoll` until `BusyTimeout` passes or its context ends, instead of failing busy at once.

## [0.1.0] - 2026-10-08

### Added

- `Open`, one SQLite handle from a `sqlite:` address, which connects to nothing until the first query.
- `Options`, with `BusyTimeout`, `CacheSize`, `MaxConns` and `Synchronous` required, each bad value refused by name.
- `Synchronous`, with `SynchronousNormal` and `SynchronousFull`.
- Every connection writes through `BEGIN IMMEDIATE`, in WAL mode, with foreign keys and defensive mode on.
- A plain `time.Time` argument, or one a function returns, is stored as `INTEGER` UTC microseconds.
- `Open` refuses a relative path without `BaseFolder`, a missing file without `Create`, and a link to a missing file.
- `Open` refuses a database file or folder on a network file system.
- `Options.Functions` live on one private driver value per list, never on the shared `sqlite` name.
- A panic in one of `Options.Functions` fails its statement with an error naming the function.
- Each new connection runs `PRAGMA optimize` and notes a busy answer to `Options.Logger`.
- `Open` switches SQLite to OFD locks where Linux allows it.
- A handle opens its connections one at a time, so its first connections to a new file never fail busy while SQLite switches it to WAL.
- `Open` runs on Linux and macOS, and refuses every database on other systems.
- `Classify`, which wraps a SQLite error in its `dbkit` error class.
- `LibcVersion`, the pinned `modernc.org/libc` version.
- `sqlitetest.Open`, a test handle on a fresh file with every rule on, closed when the test ends.
- `sqlitetest.OpenWithFaults`, a test handle whose connections answer with the failures of a `Faults`.
- `sqlitetest.Faults`, the failures a handle from `OpenWithFaults` answers with.
- `Faults.FailStatement`, which fails every statement with the exact chosen text, inside transactions too.
- `Faults.FailNextCommit`, which rolls the next commit back and answers the chosen error once.
- `sqlitetest.CheckLibc`, which fails a test when the build's `modernc.org/libc` differs from `LibcVersion`.
- `Migrate` and `Migrations`, one owner's goose migrations under a lock file beside the database, with `Table`, `LockWait` and `LockPoll` required.
- `Migrate` takes Go migrations only from `Migrations.Go`, never from goose's global registry.
- `Migrate` refuses a SQL migration marked `-- +goose NO TRANSACTION`, naming the file, before any migration runs.
- The migration lock waits up to `LockWait`, ends with the context, and is gone when its holder dies. Its file has mode 0600 and is never deleted.
- `Migrate` takes the migration lock before goose uses the handle, so a waiting run holds no connection and a first run waits for the lock.
- `Migrate` refuses a `Table` that is a SQLite keyword or starts with `sqlite_`, in any case.
- A run as root gives the owner and group of the database file only to a migration or snapshot lock file it creates.
- `Rebuild`, a table rebuild with foreign keys off from a goose `RunDB` migration, skipped when `done` finds the new shape in place.
- `Rebuild` fails on any row `PRAGMA foreign_key_check` reports, and never returns a connection with foreign keys off to the pool.
- After its context ends, `Rebuild` rolls back before foreign keys go back on, and its connection returns to the pool.
- `NewSnapshotter`, a copy through `VACUUM INTO`, checked and moved into place, then a `PRAGMA wal_checkpoint(TRUNCATE)` it reports.
- `Snapshot` refuses a target that exists, is relative, differs from its `filepath.Clean` form, starts with `file:`, holds `?` or ends with `.dbkit-snapshot.partial` or `.dbkit-snapshot.partial-journal`.
- A `Snapshot` as root refuses a target folder that a user other than root owns or may write in, and any such folder above it through every link unless it is sticky.
- `Snapshot` removes only the regular `.dbkit-snapshot.partial` and `.dbkit-snapshot.partial-journal` files left in its folder, never the live database file or its journal.
- `Snapshot` holds a `.dbkit-snapshot.lock` file in its folder and fails with `ErrSnapshotRunning` while another snapshot holds it.
- Both locks fail on a lock path that holds a hard link, a FIFO, a device or anything but a regular file with one link.
- A snapshot is never readable more widely than the live database file.
- The final move of a snapshot never replaces a file that appeared at the target during the copy.
- `sqlitetest.NewTemplate`, a file migrated once, with `Template.Open`, `Template.OpenWithFaults` and `Template.Close`.
- `NewTemplate` closes its handle and removes its folder when migrate fails, panics or stops its goroutine.
- `Faults.Pass`, which stops failing a statement chosen with `FailStatement`.

[0.5.0]: https://github.com/gopherium/framework/releases/tag/dbkit%2Fsqlite%2Fv0.5.0
[0.4.0]: https://github.com/gopherium/framework/releases/tag/dbkit%2Fsqlite%2Fv0.4.0
[0.3.0]: https://github.com/gopherium/framework/releases/tag/dbkit%2Fsqlite%2Fv0.3.0
[0.2.0]: https://github.com/gopherium/framework/releases/tag/dbkit%2Fsqlite%2Fv0.2.0
[0.1.0]: https://github.com/gopherium/framework/releases/tag/dbkit%2Fsqlite%2Fv0.1.0
