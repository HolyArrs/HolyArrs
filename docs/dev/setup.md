---
title: Setup
description: Install the tools, build HolyArrs from source and run it on your own machine.
level: Setup
sidebar: { order: 2 }
---

Build HolyArrs from source and open it in your browser on port `6262`.

## Before you start

- Git.
- Go, at the version `go.mod` names.
- Node 24 and npm. Older versions cannot build the web app.

You need no C compiler. Builds use `CGO_ENABLED=0`.

## Build and run

1. Get the code. Every command on this page runs from the repo root:

   ```sh
   git clone https://github.com/HolyArrs/HolyArrs.git
   cd HolyArrs
   ```

2. Install the web app packages:

   ```sh
   npm --prefix app/frontend ci
   ```

3. Build the web app:

   ```sh
   npm --prefix app/frontend run build
   ```

   You should see the build finish and `app/frontend/dist` fill with files.

4. Build the program. On Windows, name it `bin/holyarrs.exe`:

   ```sh
   go build -o bin/holyarrs ./app/backend/cmd/holyarrs
   ```

5. Run it with a config folder of your own:

   ```sh
   ./bin/holyarrs -config ./config
   ```

6. Open `http://localhost:6262`.

   You should see the first-run wizard. Make the owner account.

:::caution
The program embeds `app/frontend/dist`. After a web app change, rebuild the web app before the program, or you get the old pages.
:::

`-config` takes a folder on local disk and defaults to `/config`. `-addr` changes the listen address and defaults to `:6262`.

## Work on the web app

Keep the program running. In a second terminal, start the dev server and tell it where the program is:

```sh
HOLYARRS_DEV_BACKEND=http://127.0.0.1:6262 npm --prefix app/frontend run dev
```

In PowerShell:

```powershell
$env:HOLYARRS_DEV_BACKEND = 'http://127.0.0.1:6262'; npm --prefix app/frontend run dev
```

Open the address it prints, usually `http://localhost:5173`. The page reloads when you save, and API calls go to the running program. Without `HOLYARRS_DEV_BACKEND` the dev server looks for the program on port `18730`.

## Choices

### Use the Makefile

| Command | Does |
|---|---|
| `make ui` | Install the web packages and build the web app |
| `make build` | `make ui`, then build `bin/holyarrs` |
| `make test` | `go test` with a 25 min timeout |
| `make vet` | `go vet ./...` |
| `make docker` | Build the image as `holyarrs:dev` |
| `make e2e` | Run the end-to-end tests. Run `make build` first |

### Turn on a held-back feature

Some features are held back and stay off. Name them in `HOLYARRS_FLAGS`, comma separated:

```sh
HOLYARRS_FLAGS=go_back,unpack_space ./bin/holyarrs -config ./config
```

The pages hide a feature that is off, and its routes do not exist. Users read about them in [Held-back features](../run/updates.md#held-back-features).

### Fill the Library with demo data

The demo tool fills a config folder with a demo collection. Use a test folder, never your own HolyArrs. You need:

- A config folder HolyArrs has started with once. Stop HolyArrs first.
- An empty media folder. The tool makes the movie, show and music folders in it.
- A file with your TMDB token. Name it in `HOLYARRS_TMDB_TOKEN_FILE`.

Mark the config folder as a test folder once, then fill it:

```sh
go run ./app/backend/tools/demo seed -config ./config -app-url http://127.0.0.1:6262 -init-lab
go run ./app/backend/tools/demo seed -config ./config -app-url http://127.0.0.1:6262 -media /path/to/media -force
```

`-app-url` is where your HolyArrs answers when it runs, so the tool can tell it is stopped. `-force` allows a media folder other than `/data/media`. Run the second command with `-reset-demo` to remove only what it added.

## If it does not work

**Symptom.** The pages look old after you changed the web app.
**Cause.** The program serves the build it embedded.
**Fix.** Run the web build, then the Go build, then start the program.

**Symptom.** The browser says `the web app is missing from this build`.
**Cause.** The program was built before the web app. `go build` gives no error for this.
**Fix.** Build the web app, then the program.

**Symptom.** The web build stops with `ERR_UNKNOWN_FILE_EXTENSION`.
**Cause.** Node is older than 24.
**Fix.** Install Node 24 and run the web build again.

**Symptom.** The dev server shows `http proxy error` and `ECONNREFUSED 127.0.0.1:18730`.
**Cause.** `HOLYARRS_DEV_BACKEND` is not set.
**Fix.** Start it as in [Work on the web app](#work-on-the-web-app).

**Symptom.** The program says the port is in use.
**Cause.** Another HolyArrs or app holds `6262`.
**Fix.** Pass another address: `./bin/holyarrs -config ./config -addr :6263`.

## For experts

<details class="ha-more"><summary>Held-back switches</summary>

| Switch | Feature |
|---|---|
| `ai_apps` | AI app connections and keys |
| `row_title_stats` | Explore row statistics for the owner |
| `go_back` | Steps to go back to the previous version |
| `unpack_space` | Reserve space for unpacking |
| `process_files` | A plugin changes new files after import (`process` hook) |
| `plugin_lists` | Outside lists read by a plugin ([Outside list hook](plugins.md#outside-list-hook)) |
| `downloader_plugins` | A plugin serves a built-in Downloader kind (Transmission for now) |

To add one, register its name with `startup.RegisterFeature` and check `startup.FeatureOn` before you register its routes. The names live in `app/backend/internal/core/startup` (`feature.go`).

</details>

<details class="ha-more"><summary>Dev tools</summary>

| Tool | Command | Does |
|---|---|---|
| Demo | `go run ./app/backend/tools/demo <command> -config DIR` | Works on a stopped config folder. Commands: `inspect` (counts), `fingerprint`, `query "SELECT ..."` (read only), `doctor`, `seed`, `showcase` |
| Fake subtitle site | `go run ./app/backend/tools/fakesubs` | Serves fake subtitle sites for tests on `127.0.0.1:18727`. `-addr` moves it; `-accounts-addr` adds the account-site fakes |
| Route list | `go run ./app/backend/tools/apidoc` | Rewrites the repo's own list, `docs/dev/api-routes.md` |
| Explore load test | `go run ./app/backend/tools/exploreload <fake\|seed\|run>` | A stand-in TMDB, a fake Library and a load run against Explore. Fake data only |
| Plugin key | `go run ./app/backend/tools/pluginkey <keygen\|sign\|verify\|check>` | Makes and uses the plugin signing key, offline. See [Plugins](plugins.md) |
| Update key | `go run ./app/backend/tools/updatekey <keygen\|check\|sign\|verify\|list>` | Makes and uses the update list signing key, offline |
| Structure checks | `go test ./app/backend/tools/structurecheck` | The layer and layout rules. See [Modules](modules.md#the-checks) |

</details>

<details class="ha-more"><summary>Build the image</summary>

```sh
docker build --file deploy/Dockerfile --tag holyarrs:dev .
docker run -p 6262:6262 -v ./config:/config holyarrs:dev
```

The image starts `FROM scratch` and holds the program, CA certificates and licences. It runs `-config /config` and listens on `:6262`, or on `HOLYARRS_ADDR` or `HOLYARRS_PORT` when set.

</details>

## Related

- [Contributing](contributing.md)
- [Testing](testing.md)
- [Modules](modules.md)
