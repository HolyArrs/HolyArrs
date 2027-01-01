---
title: Contributing
description: Go from a fresh clone to a pull request. Pick an issue, make a small change in the right module and run the checks.
level: Setup
sidebar: { order: 1 }
---

Make one small change in the right place and send it as a pull request.

## Before you start

- Open an issue first, or comment on one that exists. Say what you want to change and why.
- A small fix can go straight to a pull request linked to the issue. For a new feature or a big change, wait for the maintainer's OK first, so you do not build something that will not be merged.
- Finish [Setup](setup.md) so you can build and run HolyArrs.

Questions and ideas go to the [HolyArrs Community](https://community.holyarrs.com). [Discord](https://discord.com/invite/mthsvesKpC) and [r/HolyArrs](https://www.reddit.com/r/HolyArrs/) work too. Issues are for bugs, roadmap items and anything you plan to build.

## Send your first pull request

1. Fork the repo on GitHub, clone your fork and make a branch from `main`.
2. Find the module your change belongs in. The names in [Modules](modules.md#find-the-right-module) match folder names, so a wrong Discord alert is a change in `alerts`.
3. Make the change in `app/backend/internal/<module>/` and `app/frontend/src/lib/<module>/`. Keep it to one fix or one feature.
4. Build the web app, then the program, and try the change in the browser. See [Setup](setup.md#build-and-run).
5. Run the checks in [Testing](testing.md#run-the-everyday-checks).

   You should see no failure.

6. If you changed a page, run its end-to-end project, for example `npm --prefix app/frontend run e2e -- --project=movies`.
7. Open the pull request against `main`. Write `Refs #123` with your issue's number, say what changed and how you tested it, and add or update tests for the change.
8. On your first pull request, HolyArrs Bot asks you to agree to the contributor licence agreement. Read it, then reply with this line. Everyone who wrote a commit in the pull request does this once:

   ```text
   I have read the CLA and I agree to it.
   ```

A person reviews every pull request. Nothing merges on its own.

:::note
You keep the copyright to your work. The agreement lets HolyArrs be offered under the AGPL-3.0 and under a commercial licence. Anything merged stays available under the AGPL-3.0 too. The text is in `.github/CLA.md`.
:::

## Choices

### Where a change goes

| Change | Go to |
|---|---|
| A new route | [Modules](modules.md#new-route) |
| A new module | [Modules](modules.md#new-module). Open an issue first |
| Text shown in the app | The English files in `app/frontend/src/lib/core/i18n/messages/en/` |
| A translation | [HolyArrs-Languages](https://github.com/HolyArrs/HolyArrs-Languages), not this repo |
| A plugin | [Plugins](plugins.md), not this repo |
| The database | A new numbered SQL file. See [Modules](modules.md#for-experts) |
| A held-back feature | [Setup](setup.md#turn-on-a-held-back-feature) |
| A release | [Releasing](releasing.md). Maintainers only |

### What a good pull request looks like

- Title it `Area: what changes`, for example `Downloads: show the reason a grab failed`.
- For a visual change, add before and after screenshots at desktop and phone width.
- Update the docs in `docs/` when people will see the change.
- Write comments that say why the code does what it does. No issue numbers, dates, names or em dashes in comments.
- Leave the app's wording alone unless the issue is about wording.
- Keep released API paths, field names, settings keys, table names and job names as they are. Add, never rename.

## If it does not work

**Symptom.** A structure check fails.
**Cause.** The message names the file and the rule.
**Fix.** Move the code, or pass plain data in from the higher module. See [Modules](modules.md#the-checks).

**Symptom.** The agreement check stays red.
**Cause.** Someone who wrote a commit has not replied yet, or the reply has other words.
**Fix.** Each person replies with the exact line from step 8.

**Symptom.** The web app looks old.
**Cause.** The program serves the build it embedded.
**Fix.** Build the web app again before the program.

**Symptom.** End-to-end tests cannot start.
**Cause.** The test browser is not installed.
**Fix.** Run `npx --prefix app/frontend playwright install chromium`.

## For experts

<details class="ha-more"><summary>Rules a pull request must keep</summary>

- A module talks to another module only through its service (Go) or its `index.ts` (web). Never through its store or its files.
- SQL lives only in a module's `store*.go` files, over that module's own tables.
- A web part goes in `lib/ui` only when 2 or more modules use it.
- No catch-all packages such as `util`, `common`, `shared`, `helpers` or `misc`.
- Every outside call goes through `core/outbound`.

Tests check these rules, so a wrong import fails the build. The full list and the check names are in [Modules](modules.md#for-experts).

</details>

<details class="ha-more"><summary>What CI runs</summary>

GitHub does not run the test suites. Run them on your machine; see [Testing](testing.md). On a pull request to `main`, CI runs:

| Workflow | Runs |
|---|---|
| `build.yml` | Builds the `linux/amd64` image, checks the `/tmp` and `/config` folder modes and scans it with Trivy. A fixable CRITICAL or HIGH finding fails it. It also runs `go build` and `go vet ./...` for `linux/arm64` and `linux/arm/v7`, and one test of dates on 32-bit devices |
| `codeql.yml` | CodeQL reads the Go code for security problems |
| `cla.yml` | Asks for the contributor licence agreement |
| `desk.yml` | Keeps the labels and the project board up to date |

`build.yml` and `codeql.yml` also run on each push to `main`. `build.yml` runs once a day too, and `codeql.yml` once a week.

</details>

## Related

- [Setup](setup.md)
- [Testing](testing.md)
- [Architecture](architecture.md)
