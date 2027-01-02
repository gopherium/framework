# Changelog

Format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
versioning follows [Semantic Versioning](https://semver.org/). While at 0.x,
minor releases may break. Releases are tagged `gottext/vX.Y.Z` and publish
from CI.

## [0.8.3] - 2027-01-02

### Added

- `formatBytes` writes a number of bytes in the largest unit that leaves it at one or more, such as 694 B or 4 GB, with the unit symbols it is handed.

## [0.8.2] - 2026-11-22

### Added

- `pot` takes a `manifests` option, globs read from the root, and reads each plugin manifest's `name` and `description` and each setting's `label` and `help`, each key in lower case as pluginkit requires, with the manifest's path as the reference. A glob that matches no file and a manifest it cannot read are rejected. Before Node 22.17 its glob prints Node's experimental warning.

### Fixed

- `pot` keeps a message a Go marker or template names `__proto__`, which it used to leave out.

## [0.8.1] - 2026-11-09

### Fixed

- `mismatched` reads the tags a message carries, so a translation that adds, drops, renames or repeats one is named.
- `formatTime` writes a bare wall clock time, such as `09:30`, as the time it names for every reader, instead of Invalid Date.
- `formatDate` writes a bare calendar day with only the parts it is handed, and keeps its year in a calendar of its own.

## [0.8.0] - 2026-11-02

### Changed

- Breaking: `@wordpress/i18n` moves to `>=7.0.0 <8.0.0` and Node to 22.13.0 or newer, the floor i18n 7 sets.

## [0.7.0] - 2026-10-18

### Changed

- Breaking: `messages` keeps only the calls naming the given `domain`, and so does `pot` for the calls it reads from `sources`. A call naming no domain belongs to `default`, and a call whose domain is not a string literal is kept. Go markers and templates are read as before. An app whose catalogue loads under the default domain builds its template with `domain: 'default'`.

### Fixed

- `untranslated` reports plural messages missing forms required by the catalogue's
  `Plural-Forms` header, including answers flattened to one form in the catalogue.
  It rejects a declared rule with no usable count, matching catalogue sync, and
  defaults to two forms only when the header is absent.

## [0.6.0] - 2026-10-04

### Added

- `rememberFormatLocale`, storing the locale dates, times, numbers and money are written in, apart from the interface language.
- `formatTime`, `formatNumber` and `formatMoney`, writing in the format locale, numbers always grouped by thousands.
- `formatWeekday` and `formatList`, writing in the interface language.
- `unformatted`, the gate naming every message that writes a number through a `%d`, `%i`, `%u`, `%e`, `%f` or `%g` placeholder, upper case `%E` and `%G` and a length such as `%ld` included.
- A `./react` entry with `FormatLocaleGate`, opening the screens once the settings name the format locale, with `react` as an optional peer.

### Changed

- Breaking: `formatDate` writes in the format locale once one is remembered, and with no options writes a two digit day and month and a four digit year, so en-US shows 09/01/2026 where 0.5.1 showed 9/1/2026.
- `resetLocale` forgets the format locale too.

### Fixed

- `mismatched` reads a placeholder carrying a length, such as `%ld`, so a translation dropping one is named.

## [0.5.1] - 2026-09-27

### Fixed

- `formatDate` shows a bare calendar day such as 2026-09-01 on the day it names in every time zone.

## [0.5.0] - 2026-09-01

### Fixed

- The lockfile gate reads the project's packages when the lockfile
  holds more than one document.

## [0.4.0] - 2026-09-01

### Fixed

- A catalogue entry under a "constructor"-named or "__proto__"-named
  context survives every merge instead of vanishing onto the global
  Object, pushing one no longer crashes when the platform lacks the
  context, and the placeholder gate no longer crashes reading a
  template context the catalogue does not answer.
- A flattened export keeps every local plural form in the push, an
  entry only settles when the export answers every form the committed
  catalogue fills, so a locally empty form no longer holds a settled
  locale pending forever.
- The placeholder gate reads printf modifiers, so a translation
  dropping or changing forms such as %02d, %.2f or a named placeholder
  carrying width and precision is caught as mismatched, while an
  escaped percent and ordinary prose carrying a literal percent are
  left alone.
- The locale start is transactional, the display locale commits only
  after every catalogue loads, a superseded start drops its results,
  and every switch replaces each domain's catalogue instead of
  merging stale entries.
- Peer-qualified lockfile keys answer their bare versions, so the
  duplicate resolution gate sees packages resolved with peer suffixes.
- Concurrent platform uploads queue behind each other, delay and
  retry included, so they cannot share one pacing window.

## [0.3.0] - 2026-08-25

### Added

- `pushTranslations`, which carries every held catalogue of a supported language
  to the platform with its fuzzy flags, trimmed to the template so a stale file
  revives nothing, and holding back every answer the platform has settled so a
  push never overwrites a reviewer.
- `addLanguage` on the platform seam, and the push adds and fills a supported
  language the platform does not list yet.
- Upload pacing, one paced retry when the platform answers its rate refusal.
- A fuzzy aware merge, where a reviewed answer settles a fuzzy one and a fuzzy
  export never replaces a settled answer, restored answers keeping their flag.
- `unreviewed`, which names the answers still carrying the fuzzy flag.

### Changed

- Clearing a fuzzy flag alone now counts as a meaningful change, so a pull
  writes an approval home even when the text did not move.

## [0.2.0] - 2026-08-24

### Added

- `errorText`, which shows a refused answer in the reader's own language,
  filling the template its code names from the values the answer carries and
  speaking the server's own words when no template fits. The caller supplies
  the templates and the words to fall back on, so both stay translatable.
- A `./testing` entry with `resetLocale`, which takes every text domain and the
  display locale back to their sources between tests.
- `globCatalogs`, which turns the lazy chunks a bundler globbed into the loader
  a catalogue entry wants, reading the locale from each file's own name.

### Changed

- `startLocale` shows the default locale from the moment it is asked, so
  `displayLocale` and `formatDate` never answer en-US to a consumer whose
  sources are written in another locale.

## [0.1.1] - 2026-08-21

### Added

- `resolvedVersions` and `pinnedVersions`, which read a pnpm lockfile and the
  manifests that pin a package, so a repository can gate itself against
  resolving two copies of anything that holds module state.

### Fixed

- A message sharing its name with an object prototype member, `constructor` and
  `toString` among them, no longer crashes the gates or slips past the orphan
  check.
- `serializeCatalog` answers readable JSON for a catalogue carrying no metadata
  entry, where it used to write the bare word undefined.

## [0.1.0] - 2026-08-20

### Added

- `startLocale`, which resolves a locale, loads every catalogue in parallel and
  sets each under its own text domain before it returns. A catalogue naming no
  domain lands under the default domain the WordPress packages read.
- `displayLocale`, `rememberLocale` and `formatDate`, the seam dates and numbers
  follow. `formatDate` takes a date or the text a server stored, and the options
  bag any real format needs.
- `pot`, which extracts messages through the four gettext call shapes and
  optionally through Go markers and templates. The Go walk reads nothing unless
  it is given roots.
- `compileCatalog` and `serializeCatalog`, turning PO sources into the JSON a
  locale chunk ships, metadata entry first and deterministic.
- `untranslated`, `orphaned` and `mismatched`, the three gates over a
  catalogue's health. `mismatched` refuses a translation whose placeholders
  its message does not name, bare placeholders included.
- `syncTranslations` and `poeditorAt`, which carry translations home from a
  platform. A translation once set is never removed by a sync, and the summary
  says how many answers were kept where the platform holds nothing.
