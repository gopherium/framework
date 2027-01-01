# Changelog

All notable changes to the `link` module are documented in this file.
The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the module
follows [Semantic Versioning](https://semver.org/). While at v0.x, minor
releases may contain breaking changes.

Releases of this module are tagged `pluginkit/link/vX.Y.Z`.

## [Unreleased]

### Added

- `compile.WriteStore` makes the store of a released Linux program on a machine with Go: its compiled packages, those a plugin may import beside them, and Go's compiler and linker. A store that does not give back the program byte for byte is not kept.
- `compile.WritePlugin` compiles one version of a plugin against a store, and rejects a plugin that does not fit the program or does not link into it.
- `compile.WritePlugin` rejects a `//go:linkname` line, in a plugin or in a library it brings, that names anything but the standard library and the module it is in.
- `PluginSource.LibraryVersions` tells `compile.WritePlugin` which versions of their libraries other plugins bring, so that all fit into one program. A plugin that needs another version of one is rejected with `ErrLibraryConflict`.
- `Plugin.ModuleVersions` returns the version of each module a compiled plugin brings.
- `ReadStore` and `ReadPlugin` read the list of a store and of a compiled plugin and check every file it names.
- `WriteProgram` links a store and plugins into a new program on a machine without Go, and writes beside it a record of what it was linked from, which `ReadRecord` reads.
- `Inputs.Checksum` is one checksum of the store and the plugins a program is linked from, whatever the order of the plugins.
- `InputsChecksum` works out the same checksum from the names and checksums of a list, before the store and the plugins are downloaded.
