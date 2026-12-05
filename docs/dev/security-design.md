---
title: Security design
description: What HolyArrs protects, who it protects it from, and how the code and the build keep it safe.
level: Expert
sidebar: { order: 10 }
---

This page explains why we think HolyArrs is safe to run, and where its limits are. To report a problem, see [SECURITY.md](https://github.com/HolyArrs/HolyArrs/blob/main/.github/SECURITY.md).

## What we protect

- Your library, settings and history in `/config`.
- The keys and passwords you give HolyArrs for download apps, sites and media servers.
- Your user accounts and their sign-in sessions.
- The machine HolyArrs runs on.

## Who we protect it from

- Someone on your network, or the internet when HolyArrs is exposed, who has no account.
- A signed-in user who tries to do more than their role allows.
- A site, download app or metadata server that sends back bad or hostile data.
- Someone who tries to swap our image or download for a fake one.

## Trust boundaries

Everything that reaches HolyArrs from outside is untrusted: web requests, API calls, files a download app hands over, search results and metadata. The server checks it before it acts on it. Only the owner's settings and the data in `/config` are trusted.

## How the code keeps it safe

- **Sign-in.** Passwords are stored as argon2id hashes using the OWASP settings. Repeated failed sign-ins are slowed down. API keys can be replaced at any time without a restart.
- **Checking input.** Each API handler caps the size of the body it reads, and bodies are decoded into fixed typed structs. File access from requests goes through helpers that refuse paths, `..` and links that lead outside the chosen folder.
- **Browser safety.** Every page is sent with a Content-Security-Policy, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff` and `Referrer-Policy: no-referrer`. Browser requests that change data need a same-origin check and a CSRF token.
- **Network.** Outgoing TLS uses TLS 1.2 or newer and checks certificates. The only place that skips the check is the health probe that asks whether a host speaks TLS at all, and it sends nothing after the handshake.
- **Crypto.** We only use Go's standard library and `golang.org/x/crypto`. We don't write our own.
- **Plugins.** Plugins run on Linux only, in their own sandboxed process, and can use only the permissions the owner approved at install. See [Plugins](plugins.md).

## How the build keeps it safe

- The image is built `FROM scratch`: no shell, no package manager, nothing to log in with.
- Every pull request runs CodeQL, `go vet` and a Trivy scan of the image. A pull request can't merge into `main` until they pass.
- Every image and Linux download is signed with a GitHub build attestation and comes with a list of what is inside it. See [Verify the image](../run/updates.md#verify-the-image).
- All GitHub Actions and base images are pinned to a digest. Dependabot opens a pull request when a pinned action, base image or dependency has a security advisory.

## Common weaknesses we guard against

| Weakness | How |
| --- | --- |
| Injection (SQL, command) | SQL is always parameterised. HolyArrs never runs a shell command built from input, and the image has no shell. |
| Broken access control | Every API route has a required permission in one table. A route missing from it is owner-only, and the check runs before the handler. |
| Cross-site scripting | The web app escapes all output, backed by the Content-Security-Policy. |
| Cross-site request forgery | Browser changes need a same-origin check and a CSRF token; API calls need a key. |
| Path traversal | File access from requests goes through helpers that refuse paths outside the chosen folder. |
| Server-side request forgery | Outgoing calls go through a shared dialer that uses the app proxy and refuses cloud metadata addresses. |
| Vulnerable parts | Dependabot security updates and a Trivy scan of the image on every build. |

## Limits

- HolyArrs starts as root only to hand `/config` to the user you set with `PUID` and `PGID`, then runs as that user. It can read and write anything that user can, so give it only your media and download folders.
- If you expose HolyArrs to the internet, put it behind HTTPS. See [Remote access](../run/remote-access.md).
