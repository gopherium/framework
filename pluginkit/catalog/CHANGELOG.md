# Changelog

All notable changes to the `catalog` module are documented in this file.
The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the module
follows [Semantic Versioning](https://semver.org/). While at v0.x, minor
releases may contain breaking changes.

Releases of this module are tagged `pluginkit/catalog/vX.Y.Z`.

## [Unreleased]

### Added

- `Repository.FetchList` reads the newest list of a repository, and rejects one that is unsigned, changed, expired, too large or older than the last one.
- `List.Store` and `List.NewestBuild` find the store of a program and the newest version of a plugin that fits it, or say why there is none.
- `List.Plugin` finds a plugin, which has a description, authors, security contacts, a license and the address of its source, and a date for each version.
- A plugin can have a decentralized identifier (DID), and each of its versions the archive of its source.
- `List.Search` finds the open plugins of a list by their words or one of their authors, the nearest first.
- `ReadList` reads a list file that a trusted key signed, and skips each field it does not know.
- `Rules.CheckPlugin` checks the id, the DID, the texts, the authors, the security contacts, the license and the versions of a plugin before a repository lists it.
- `Signer` checks a list against the last one before it signs it, and signs the timestamp file. `catalogtest.SignList` signs any list for a test.
- The package `signature` signs and checks files in FAIR's wire format, with Ed25519 and P-256 keys written as Multikeys.
