---
title: Modules
description: What each module owns, the layer order between them and the structure checks that enforce it.
level: Expert
sidebar: { order: 4 }
---

Pick the module your change belongs in, and know which modules it may call.

## Before you start

- Read [Architecture](architecture.md) for the folder map and the rules.
- Each module has the same name in `app/backend/internal/<module>/`, and in `app/frontend/src/lib/<module>/` and `app/tests/<module>/` when it has screens or browser tests.

## Find the right module

| Module | Does |
|---|---|
| `requests` | Asking, approvals, request rules, outside lists, reports |
| `movies` | Movie titles, editions, sets, search and organising |
| `shows` | Shows, seasons, episodes, search and organising |
| `music` | Artists, albums, tracks, search and organising |
| `sources` | Indexers, the Jackett and Prowlarr bridge, Release search |
| `downloads` | Downloaders, the queue, seen files, path maps, tags, copy choices |
| `subtitles` | Subtitle languages, sites, matching and saving |
| `discover` | Explore, Popular, Search, People, Calendar, title pages |
| `suggest` | Picking and ordering rows and shelves (backend only) |
| `mediafiles` | Catalog records, Quality Rules, naming, data packs, media details |
| `importer` | File import: unpacking, tags, matching (backend only) |
| `library` | Library folders, adopting and renaming (backend only) |
| `metadata` | The outside data client, music lookups, rating ladders, trailers |
| `mediaservers` | Plex, Jellyfin and Emby: telling them to look again, what people watched, labels and clean-up rules |
| `accounts` | Users, sign-in, single sign-on, AI app sign-in, kid limits, viewing choices |
| `alerts` | Alert channels and when they speak |
| `migrate` | Bringing data over from older apps |
| `arrapi` | The Sonarr and Radarr style API that request apps, subtitle apps and Prowlarr use |
| `ai` | AI app connections (held back) |
| `backups` | Making, keeping and restoring backups |
| `storage` | What the config folder holds, limits and clearing |
| `health` | Health checks, the doctor, the support bundle |
| `updates` | The update check, the signed update list and installing an update |
| `plugins` | The Plugin Engine: manifests, signed plugin lists, install checks and the sandbox. See [Plugins](plugins.md) |
| `setup` | The first-run wizard |

## Layer order

A module imports only a lower layer. Nothing imports `discover`. `tools/structurecheck/allow.go` is the source of truth.

| Layer | Modules |
|---|---|
| 0 | core |
| 1 | `metadata`, `suggest` |
| 2 | `accounts` |
| 3 | `mediafiles` |
| 4 | `importer` |
| 5 | `library` |
| 6 | `sources` |
| 7 | `downloads` |
| 8 | `subtitles`, `mediaservers`, `alerts` |
| 9 | `movies`, `shows` |
| 10 | `requests`, `health` |
| 11 | `music`, `arrapi`, `migrate`, `ai`, `backups`, `storage`, `updates`, `plugins`, `setup` |
| 13 | `discover` |

If your module needs something from a higher layer, do not import it. Have the higher module pass plain data down, or define a small interface in the lower one that `wiring.go` fills in.

## Add a route or a module

### New route

Register it in the module's `routes.go` with its permission. `openapi.json` comes from the routes, and a test fails on drift. Released paths and field names stay. Add fields, never rename them. Then write the 3 generated files again, in this order, and send them with your change:

```sh
go test ./app/backend/cmd/holyarrs -run TestOpenAPIGenerated -update
go test ./app/backend/tools/structurecheck -run TestRouteTableUnchanged -update
go run ./app/backend/tools/apidoc
```

They update `openapi.json`, the route list the checks compare with, and `docs/dev/api-routes.md`.

### New module

Fit your change into the existing modules first, and open an issue before you add one. A new module needs its backend folder (plus `lib/<module>/` and `app/tests/<module>/` if it has screens), a line in `wiring.go`, and its name in 3 places the checks read: `Modules` in `tools/structurecheck/structure_test.go`, `layers` in `allow.go`, and both tables in `docs/dev/modules.md`.

## If it does not work

**Symptom.** `TestModuleEdges` fails.
**Cause.** A module imports one on the same or a higher layer.
**Fix.** Pass plain data down from the higher module, or add a small interface wired in `wiring.go`.

**Symptom.** `TestSQLOnlyInStore` or `TestTableOwnership` fails.
**Cause.** SQL sits outside a `store*.go` file, or touches another module's table.
**Fix.** Move the query into the owner's store and call the owner's service by ID.

## For experts

<details class="ha-more"><summary>More rules</summary>

- A module imports only the root package of another module.
- Store functions take a `database.Querier`. Read another module's rows through its service by ID, and pass long ID lists as one JSON array with `json_each(?)`.
- A database change is a new numbered SQL file in `app/backend/internal/core/database/migrations/main/`, or in `events/` for History. Take the next free number and never edit a released file. Name the owner of a new table in `tableOwner` in `allow.go`.
- `settings`, `schedules`, `secrets`, `jobs` and `events` belong to core. Each settings group has one owner module. To change another module's group, call its owner.
- Every outside call goes through `core/outbound`.
- Core packages sit in rows, top to bottom: `parts`, then `webserver` and `startup`, then `logs`, `jobs`, `model` and `doctor`, then `outbound` and `secrets`, then `database`, `files`, `releasename` and `releasepolicy`. A core package imports only its own row or lower.
- Names: Go files are lowercase with underscores, Svelte parts are PascalCase, and TypeScript, docs, tests and deploy files are kebab-case. Python files use underscores so they can be imported. Folders in `app/` are lowercase, one word.
- Rename code freely, but anything stored or sent keeps its name: tables and columns, settings keys, JSON fields, job names and switch names.
- Comments carry no roadmap numbers, dates, names or em dashes.

</details>

<details class="ha-more"><summary>Record owners</summary>

| Owner | Records |
|---|---|
| `mediafiles` | Title, Item, Version, Slot, Part, File, LibraryFolder, Quality, PickRules |
| `downloads` | Download, Downloader, SeenFile, PathMap |
| `sources` | Source, Release |
| `requests` | Ask, Report |
| `accounts` | User |
| `core/jobs` | Job, Schedule, JobError |
| `core/database` | Event and the shared row fields |

</details>

<details class="ha-more"><summary id="the-checks">The checks</summary>

The checks live in `app/backend/tools/structurecheck` and are part of `go test ./...`. To run only them, which takes about a minute:

```sh
go test ./app/backend/tools/structurecheck
```

| Check | Holds |
|---|---|
| `TestTopLayout` | Top repo folders |
| `TestModuleSet`, `TestCoreSet`, `TestPackageMap` | Folders allowed in `internal/` and `internal/core/` |
| `TestModuleEdges` | Layer order |
| `TestModuleImportsRootOnly` | Root-package imports only |
| `TestCoreImportsNoModule`, `TestCoreRowOrder`, `TestCoreNamesNoModuleTable` | Core imports, row order and names |
| `TestSQLOnlyInStore`, `TestTableOwnership`, `TestSQLAllowlistShrinks`, `TestSeedSQLAllowlist` | SQL placement and table owners |
| `TestGoFileNames`, `TestNoBannedPackageNames` | File and package names |
| `TestFileSizeCap`, `TestCorePackageSize` | At most 800 lines in a file and 25 files in a core package, tests not counted |
| `TestCommentHygiene` | Comment rules above |
| `TestModulesDocListsEveryModule` | `docs/dev/modules.md` lists every module on its right layer |
| `TestNoDoubleEncodedText` | No garbled letters in text |
| `TestRouteTableUnchanged`, `TestMigrationsUnchanged`, `TestHeaderAndJSONLiteralsUnchanged` | A move changes no route, migration, HTTP header name or JSON key |
| `TestNoOldPageAddresses`, `TestNoOldPagesInTestsOrDocs` | Old page addresses stay gone from code, tests and docs |

</details>

## Related

- [Architecture](architecture.md)
- [Testing](testing.md)
- [Full API route list](api-routes.md)
