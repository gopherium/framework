# Changelog

Releases of this module are tagged `pluginkit/vX.Y.Z`. Releases up to
0.5.1 were tagged `vX.Y.Z` in `github.com/gopherium/pluginkit`.

## Unreleased

- The module needs Go 1.27.5.
- `InstalledPlugin` gains `HasSettings`, `has_settings` in JSON, true when the manifest declares a setting.
- `wire.Manifest` reads `graphql` as `GraphQL`, which no longer sits in `Extra`, a breaking change.
- `Schema.Resolve` takes `Sources`, the environment values by variable name and the saved values by key, and works out each value from the environment, then the saved value, then the default, setting its `Source`. It answers each saved value its type no longer takes as a `RejectedSavedValue`, so the default applies, and never takes a saved secret, a breaking change.
- A blank environment value counts as unset for a secret too.
- `settings.Field` keeps the `label` and `help` a manifest declares as `Label` and `Help`.
- `Schema.CheckChange` checks a change against the schema and the environment before it is saved, and answers its first problem as a `ChangeError` of the kind `unknown`, `locked` or `invalid`.
- A value its type rejects is a `settings.ValueError`, whose `Reason` is `not_whole`, `below_min`, `above_max`, `not_flag`, `not_duration`, `not_positive` or `not_option`, and whose text reads as before. A saved secret is reported with the reason `environment_only`.
- `Schema.FormFields` describes each field for a settings form as a `FormField`, in manifest order, and a secret only as set or not set.
- A duration `Value` keeps the text it was read from in `Text`, so `2h` stays `2h`.
- `ScreenGate` is an optional interface whose `ShowsScreens` tells an application whether a plugin's admin menu entries and screens show for the caller in the context.
- `plugintest.LifecycleFindings` checks the promises of the plugin contract from a plugin's own tests, each check on a new plugin within a time limit the application passes, and answers one `Finding` per broken promise with its rule, problem and fix.
- `wire.CheckID` checks one manifest's id against the reserved ids and the generated wiring, as `Load` does.
- `migrationstoretest.Run` checks any `MigrationStore` against the contract a host relies on, and `migrationstoretest.NewMemory` is a store in memory that keeps it.
- `PluginStore` gains `Deactivate`, which marks a plugin inactive and clears its step and its error, a breaking change for every store. `pluginstoretest.Run` checks it.
- `EntriesToRegister` returns the entries a boot registers, each one active, paused or with no record, so a command that calls `RegisterEach` can leave out the same plugins as a boot.
- `pluginstoretest.Run` also fails a store whose write changes the records of other plugins, and one that loses a plugin paused again with the same failure.

## 0.13.0 - 2026-12-01

- `PluginStore`, with `Records`, `Activate` and `Pause`, is an application's record of each plugin's state: not installed, inactive, active or paused, with the step a paused plugin failed at and its own error kept apart. A store keeps any step word as written.
- `NewBoot`, `Register`, `Boot.Pause` and `Boot.Started` carry one boot from the records to the start: a plugin seen for the first time is recorded active, inactive and not installed plugins are never registered, a plugin that fails to register, migrate or start is paused at that step with its own error, and a paused plugin that starts again is active with no step and no error. `Boot.Pause` takes a `Failure`, so an application pauses a plugin at a step of its own.
- `StepRoles` names the step where an application declares a plugin's roles, so every application pauses a plugin's roles at one word.
- `Failure.Reason` is the plugin's own error with nothing in front, and a recovered panic reads `panicked: <value>`. `Failure.Err` keeps the whole text, so log lines read as before.
- A boot whose context ends pauses nothing, and a store read or write that fails is returned to the application.
- `pluginstoretest.Run` checks any `PluginStore` against the contract, and `pluginstoretest.NewMemory` is a store in memory that keeps it.
- `Installed` lists one `InstalledPlugin` per installed plugin, with the JSON names `id`, `name`, `description`, `version`, `status`, `paused_step` and `paused_reason`, sorted by name without regard to case, then by id. It leaves out a plugin the records hold as not installed and a record with no manifest, and lists a manifest with no record as active. The step and the reason are empty unless the plugin is paused.
- `wire.Manifest` reads `description`, which no longer sits in `Extra`, a breaking change.
- `wire` rejects a manifest that spells a key it reads in another case, such as `Name`, repeats a name in one object, or holds text that is not valid UTF-8, as bytes or as an escaped surrogate with no pair, a breaking change.
- `RegisterEach` and `Register` take only plugins with an `ID() string` method, and fail at `StepRegister` a plugin whose `ID` is not its entry's id, or a `Register` that answers no plugin, a breaking change.
- `Protect` takes the plugin's id and a `RouteSettings`, which holds the middleware as `Wrap`, a breaking change.
- `Protect` recovers each panic of a plugin's handler, on its public paths too. While nothing went out, `RouteSettings.Answer` answers it, else the connection is cut, and `RouteSettings.Report` receives a `RouteFailure` with the stack.
- `RoutesEach` reads each plugin's routes and public paths inside a recover, and fails at the new `StepRoutes` a plugin whose `Routes` or `PublicPaths` panics, or whose `Routes` answers no handler.
- `settings.Check` checks the settings a plugin declares: seven types (`text`, `count`, `flag`, `duration`, `choice`, `secret`, `lines`), each key lowercase words joined by one underscore and outside the starts the application reserves, whole-number bounds on a count only, the options of a choice, a default for a count, a duration and a choice that its type accepts, a flag default of true or false, no default for a secret, and no `of`. A plugin with settings may not hold two hyphens in a row in its id or end it with one.
- `settings.Name` names the variable of each setting from the application's prefix, the plugin's id and the key.
- `Schema.Resolve` works out each value from the environment values the application found, then from the default. An empty value counts as unset, and a value its type rejects is named by its variable.
- A secret's value is a `settings.Hidden`, which prints, logs and encodes as `set` or `not set`.
- The module needs Go 1.27.4.

## 0.12.0 - 2026-11-07

- `RegisterEach` calls each `Registration` with the dependencies `depsFor` builds for its id, each inside its own recover, goes on past an error or a panic, and answers a `RegisterOutcome` naming each failure at the new `StepRegister`.
- `wire.Config` gains an optional `RegistrationList`, which makes each generated Go file hold a list of every backend plugin's id and `Register`, `pluginRegistrations` in the main file and `Registrations` in the registry, in place of `registerPlugins` and `All`.
- The host's own recovers name a panic whose value panics again while it is printed by its type, where the process used to crash.

## 0.11.0 - 2026-11-07

- `wire.Manifest` reads `menu` as `[]MenuEntry`, and `screens` and `screen_capabilities`, which no longer sit in `Extra`, a breaking change.
- `wire.Run` refuses a menu entry with no `label`, `screen` or `capability`, a screen name that is not one path segment, two menu entries asking different capabilities for one screen, and a screen capability that is empty or names a screen of the menu, a breaking change for a `menu` that ran before.
- `wire.Config` gains an optional `TSScreensPath`, a generated TypeScript map from each plugin id to a lazy import of its `screens` module, in wiring order.
- With `PackageJSONPath` set, the package a `screens` module names joins the workspace dependencies, and a `screens` module that names no package is refused.

## 0.10.0 - 2026-11-07

- `NewHook` collects the plugins that implement an interface into a `Hook`. `Hook.Fire` calls an action on each in registration order and `Filter` passes a value through each, every call inside its own recover.
- One firing shares `HookSettings.Budget` as a context deadline. The plugins after a slow one are still called, and an error that matches the ended context counts as `ContextEnded`, not as that plugin's fault.
- After a firing runs over its budget, the next `TimedFirings` firings time each plugin, without the time of `Report`, and a timed firing whose plugins together run over is charged to the slowest. `Stats` returns every counter, and `HookSettings.Report` receives each error and panic as a `HookFailure` and must not panic.
- `HookStats.UnchargedOverruns` counts the timed firings that ran over while their plugins together kept the budget, and `HookStats.TimedReportTime` the time `Report` took in timed firings.

## 0.9.0 - 2026-11-05

- `wire.Manifest` holds one `plugin.json` as data, reading `version`, `license`, `did`, `requires`, `tested`, `engines`, `uninstall`, `hooks`, `defines`, `jobs` and `settings`, with every other key kept raw in `Extra`.
- `wire.Read` reads one plugin from its own file system, and `wire.Load` reads every plugin under the roots with the checks `wire.Run` applies.
- `wire.Config` gains an optional `ManifestIndexPath`, a JSON list of every manifest in wiring order that reads back into `[]wire.Manifest`.
- `wire.Run` refuses a manifest whose new keys have the wrong shape. A manifest with only today's keys runs as before, with the same bytes and error texts.

## 0.8.0 - 2026-11-04

- The module needs Go 1.27.3.
- `NewHostWithMigrationStore` returns a host whose `Migrate`, `Start` and `StartEach` skip each plugin a `MigrationStore` records as current, by the version its `MigrationVersioner` reports.
- An optional `MigratorOf` lookup gives that host the `Migrator` of a plugin that ships its schema as data.
- `Host.StartEach` migrates and then starts every plugin on its own, goes on past a failure or a panic, and answers a `StartOutcome` naming each plugin that started and each `Failure`.
- The `Plugin` doc promises that `Stop` may run more than once and that `Start` may run again after it, and asks `Start` to return by the time its context ends.
- The `Migrator` doc asks `Migrate` to return by the time its context ends, and the `RouteProvider` and `PublicPathProvider` docs ask `Routes` and `PublicPaths` to work whether or not `Start` ran or worked.

## 0.7.0 - 2026-10-15

- The module needs Go 1.27.2.
- `wire.Config` gains an optional `PackageJSONPath`, a package.json where `wire.Run` lists every plugin frontend as `workspace:*`, records those names under `pluginwire` and drops a recorded name no manifest names.

## 0.6.0 - 2026-09-26

- The module moved to `github.com/gopherium/framework/pluginkit`.
- The module needs Go 1.27.1.
- `Host.Migrate` applies every `Migrator` in order without starting any plugin.
- `Host.Start` takes a stop grace and refuses one that is not above zero, a breaking change.
- A failed `Host.Start` stops the started plugins within the stop grace, even after its context ends.
- The generated wiring registers every plugin it can and returns one error naming each failure.
- The generated wiring imports the SDK as `sdk`, so an SDK package with another name compiles.
- `wire.Config` gains an optional `Reserved` list of ids no plugin may take.
- `wire.Run` refuses a plugin id the generated Go or TypeScript wiring cannot use as an import name.

## 0.5.0 - 2026-08-14

- `wire.Config` gains optional `GoRegistryPath` and `GoRegistryPackage`
  fields writing an importable registry whose `All` registers every
  plugin, for test code that must compose the full set.

## 0.4.0 - 2026-08-14

- `wire.Config` gains an optional `Roots` list naming the plugin root
  directories scanned in order, defaulting to `plugins`. An id present
  in more than one root is rejected.

## 0.3.0 - 2026-08-05

- New optional `Seeder` capability, `Seed(ctx) error`, for plugins that can
  fill their own schema with development data.
- `Host.Seed` asks every `Seeder` in registration order and stops at the
  first failure, with the same panic isolation as the other host calls.
  Seeding stays outside `Start`, so booting never writes sample data.

## 0.2.0 - 2026-07-26

- `wire.Config` gains an optional `TSLicense` field for applications whose
  generated TypeScript wiring carries a different license than the Go one.
  It defaults to `License` when empty.

## 0.1.0 - 2026-07-26

Initial release:

- Lifecycle contract: `Plugin`, `Migrator`, `RouteProvider`,
  `PublicPathProvider`.
- `Host`: migrate-before-start, in-order start with reverse-order stop,
  rollback on failed start, panic isolation per plugin call.
- `Protect`: exact-match public-path passthrough around caller-supplied
  middleware.
- `wire`: plugin manifest loading/validation and Go + TypeScript wiring
  generation, parameterized by the consuming application.
