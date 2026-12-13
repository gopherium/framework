# Changelog

All notable changes to GoSPA, the `gospa` module, are documented in
this file. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the
module follows [Semantic Versioning](https://semver.org/). While at
v0.x, minor releases may contain breaking changes.

Releases of this module are tagged `gospa/vX.Y.Z`.

## [Unreleased]

### Added

- `App`, a handler that serves a built single-page app from an `fs.FS`, sending `index.html` for every path that names no file outside `assets`.
- The path `assets`, or a path under it, answers not found when it names no file.
- A file under `assets/` whose name ends in a dash, 8 letters, digits, dashes or underscores and one or more extensions is kept for `HashedMaxAge`, one year by default, and every other file and the page get `no-cache`.
- `App` fails when the build holds no `index.html`, when `HashedMaxAge` is below one second and not zero, and on a value with no name or a name given twice.
- `Meta`, server values the page carries as meta elements where its head opens.
- The page is read again each time it is sent and checked by a tag of the bytes sent.
- `Files`, a handler that sends the regular files of an `fs.FS` and nothing else.
- Both answer only GET and HEAD, never list a folder and answer not found for a path segment starting with a dot, `.well-known` excepted.
- A path with two slashes in a row, or a segment that holds a tilde or ends in a dot or a space, answers not found.
- A path answers 403 when GoSPA is denied the file or a folder on the way to it, and a file that is there but fails to open for another reason answers 500, never the page.
- A file with no date, or dated at the Unix epoch, that can seek is checked by a tag of the bytes sent, worked out on every request.
- A file that cannot seek is read only as far as the answer needs, and gets the whole file when asked for several ranges.
- Types come from GoSPA's own table, `application/octet-stream` for an extension it does not know, and every file and page carries `X-Content-Type-Options: nosniff`.
- `AppOptions.NotFound` and `FilesOptions.NotFound` replace the plain not found answer.
- Requires `golang.org/x/net` v0.64.0, which fixes GO-2026-7052.
