# Changelog

All notable changes to the `gonsole` module are documented in this
file. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the
module follows [Semantic Versioning](https://semver.org/). While at
v0.x, minor releases may contain breaking changes.

Releases of this module are tagged `gonsole/vX.Y.Z`.

## [Unreleased]

### Added

- `AtLeast`, a lower bound for `Env.Count`, each number in `Env.Counts` and `Env.Duration`. `AllowZero` still accepts zero beside it.
- `Command.OptionalArgs`, the arguments after `Args` that a line may leave out. The help page shows them in brackets.
- `Program.MailRelaySetting`, which makes `seed` reject while that setting is set unless the line passes `-allow-mail-relay`.

### Changed

- `testkit.WaitForListening` returns the address `Serve` logs, so a test can serve on port 0. It skips a line with any other message.
- The module needs Go 1.27.5.

### Fixed

- On Linux, `testkit.FreeAddr` keeps its address until the test ends. Only a server that sets `SO_REUSEADDR`, as every Go listener does, can listen on it.

## [0.9.0] - 2026-10-31

### Added

- `Env.RuntimeLimits` and `RuntimeLimits`, the processor and memory limits from the `MAX_PROCS` and `MEMORY_LIMIT_MB` settings, each unset unless named.
- `Main` hands `MAX_PROCS` to `runtime.GOMAXPROCS` and `MEMORY_LIMIT_MB`, in megabytes of 1048576 bytes, to `debug.SetMemoryLimit` before the command runs. Each lowers what Go holds and never raises it, and neither applies when one cannot be read.
- `check` and `serve` refuse a `MAX_PROCS` that is not from 1 to the number of CPUs, or a `MEMORY_LIMIT_MB` that is not from 1 to 1073741824.

### Changed

- The module needs Go 1.27.3.

## [0.8.0] - 2026-10-15

### Added

- `Env.Listening` and `Listening`, where a server listens from the `SOCKET`, `ADDR` and `PORT` settings, the first set winning, with `CLIENT_ADDR_HEADER` and `IDLE_EXIT`.
- `ServeListening`, which serves like `Serve` on a TCP address or on a new Unix socket of mode 0600, sockets on Linux only.
- On a socket, `ServeListening` puts the visitor's address from the `CLIENT_ADDR_HEADER` header in `RemoteAddr`, and answers 400 when that header holds no single address.
- `ServeListening` drops the `CLIENT_ADDR_HEADER` header from every request, TCP included.
- `ServeListening` ends the run with no error once nothing has been open for `IDLE_EXIT`, so `serve` exits 0.
- `ServeListening` takes an idle exit only when the server's `ReadTimeout` stands above zero and its `IdleTimeout` and `ReadHeaderTimeout` are not negative.
- `ServeListening` counts a connection a handler takes over, such as a WebSocket, until it closes, so the idle exit waits for it.
- On a socket, `ServeListening` holds a lock on `<socket>.lock` while the socket exists, so two starts at once never remove each other's socket.
- A start that finds that lock taken stops with `a server already listens on <path>` when a server answers there, else with `another server is starting on <path>`.
- `OverSocket`, whether a request came over a Unix socket.

## [0.7.0] - 2026-10-09

### Added

- `Program.Open`, the application's opener of the one database handle a run shares, which must not connect.
- `Call.DB`, the run's one handle, opened on first use, kept after a failed open and closed after the plugins release.
- `ErrDescribing`, the error `Call.DB` answers in a describing call such as `help` and `list`.
- `Call.WithDB`, a copy of a call that carries a ready handle, for tests.
- `Step.RunOn`, a schema step on the run's handle, and `Step.Apply`, which runs whichever form a step sets.

### Changed

- The audit refuses a schema step that sets both `Run` and `RunOn` or neither, and a `RunOn` step without `Open`.
- A schema step with neither form used to panic at `migrate`, and now every command refuses it.

## [0.6.1] - 2026-10-07

### Fixed

- `Command.Needs` reads the text the line gives a needed flag, so a needed `fs.Func` flag the line sets no longer exits 2.
- A blank `-as` exits 2 before `Authorize`, like a missing one.

## [0.6.0] - 2026-10-05

### Added

- `Command.Needs`, the flags a run must set, a blank one exiting 2 before any schema step.

## [0.5.0] - 2026-10-04

### Added

- `Env.Counts`, reading a setting as whole numbers split by commas, each above the one before.
- `Entries`, a bound on how many numbers a `Counts` setting lists.
- `WholeMilliseconds`, a bound refusing a `Duration` setting that is not a whole number of milliseconds.
- The `locale` package, whose `Tag` reads a setting as a canonical BCP 47 language tag through `golang.org/x/text`.

## [0.4.0] - 2026-10-03

### Added

- `StopHost`, stopping a plugin host within a grace, whether or not the run has ended.
- `BaseCommands`, the names of the commands the engine owns.

### Changed

- `Call.DatabaseURL` no longer fails a call that only describes commands, and answers an empty address when the setting is unset.
- The `Release` of `Hosted` stops the host under a context the end of the run cannot cancel.

## [0.3.0] - 2026-09-30

### Added

- `PluginHost` and `Hosted`, building what registering answers from a plugin host, its release bounded by a stop grace.

## [0.2.0] - 2026-09-26

### Added

- `Timeouts.CancelGrace` and `Timeouts.StopGrace`, read from the `SHUTDOWN_CANCEL_GRACE` and `SHUTDOWN_STOP_GRACE` settings.
- `ErrGraceRanOut`, the cause a request cancelled after the shutdown grace sees, and `ErrStillServing`.

### Changed

- `Serve` cancels the requests still running when the shutdown grace ends and logs a warning with their count.
- `Serve` closes the connections left when the cancel grace ends, with a warning, and returns `ErrStillServing` if a request still runs. A hijacked connection stays open.
- `Serve` wraps the `Handler` and the `BaseContext` of the server it runs, keeping the base's values but owning its cancellation.
- `Serve` refuses a grace, cancel grace or stop grace that is not above zero, before it listens.
- `Serve` no longer returns the deadline error of the server's own shutdown.

### Fixed

- `Serve` calls stop under the stop grace once the requests ended, never with what the shutdown grace left.

## [0.1.0] - 2026-09-25

### Added

- `Program`, `Main` and `Run`, running a command line and answering exit code 0, 1 or 2.
- `Command`, `Call` and `Step`, a command, what one run of it receives, and a named schema step.
- `Misuse` and `ErrMisused`, marking an error the program answers with exit 2.
- Command names alone or as `namespace:command`, a help page for each, and a listing of them all.
- `-yes` dry runs for commands that write and `-json` for commands that answer one document.
- `-as` with `Authorize` and `Record`, checking and recording the account that acts.
- `Call.Flags`, the command's own flags the line set, for the audit record.
- The base commands `help`, `list`, `version`, `check`, `serve`, `migrate` and `seed`.
- `Program.Check`, refusing every naming offence in the program and its plugins.
- `Renamed`, keeping an old two word spelling working with a warning.
- `Env` with `Required`, `Duration`, `Count`, `Flag`, `Within`, `Parse` and `Timeouts`.
- `NewServer` and `Serve`, serving HTTP until a signal ends the run.
- `Program.Plugins`, `Call.Plugins`, `Loaded`, `Provider` and `Walk`, for compiled plugins' commands.
- `testkit`, running programs from tests in process and as built binaries.

[0.9.0]: https://github.com/gopherium/framework/releases/tag/gonsole%2Fv0.9.0
[0.8.0]: https://github.com/gopherium/framework/releases/tag/gonsole%2Fv0.8.0
[0.7.0]: https://github.com/gopherium/framework/releases/tag/gonsole%2Fv0.7.0
[0.6.1]: https://github.com/gopherium/framework/releases/tag/gonsole%2Fv0.6.1
[0.6.0]: https://github.com/gopherium/framework/releases/tag/gonsole%2Fv0.6.0
[0.5.0]: https://github.com/gopherium/framework/releases/tag/gonsole%2Fv0.5.0
[0.4.0]: https://github.com/gopherium/framework/releases/tag/gonsole%2Fv0.4.0
[0.3.0]: https://github.com/gopherium/framework/releases/tag/gonsole%2Fv0.3.0
[0.2.0]: https://github.com/gopherium/framework/releases/tag/gonsole%2Fv0.2.0
[0.1.0]: https://github.com/gopherium/framework/releases/tag/gonsole%2Fv0.1.0
