# Xosting Mobile Panel

[![ci](https://github.com/shamshodbekdev/mobil-panel/actions/workflows/ci.yml/badge.svg)](https://github.com/shamshodbekdev/mobil-panel/actions/workflows/ci.yml)

The phone-first control panel of [xosting.net](https://xosting.net) shared hosting,
live at **[m.xosting.net](https://m.xosting.net)**. Customers manage files, sites,
PHP, SSL, databases, FTP, cron and mail from their phone, with the same account
they use on the rest of xosting.net.

<p align="center">
  <img src="docs/img/home-light.png" width="240" alt="Home screen, light theme">
  <img src="docs/img/files-dark.png" width="240" alt="File manager, dark theme">
  <img src="docs/img/site-light.png" width="240" alt="Site settings">
</p>

## What it does

| Section | |
|---|---|
| **Home** | disk usage with 30-day history, plan limits, quick actions, recent activity |
| **Files** | browse, search, upload with progress, edit text files, permissions, copy and move, zip and extract, download |
| **Sites** | add and remove sites, PHP version, free Let's Encrypt certificate, HTTPS redirect, HSTS, www redirect, gzip, static caching, suspend |
| **Databases** | MySQL databases with generated strong passwords, password change, phpMyAdmin in one tap (no password typed or sent to the phone) |
| **FTP** | FTP accounts limited to a folder |
| **Cron** | presets or crontab syntax, enable/disable |
| **Mail** | mail domains, mailboxes with quotas, DKIM and DMARC records to copy |
| **SSL** | every site's HTTPS state, free Let's Encrypt certificates (DNS checked first, never re-ordered while one is pending), own certificates validated before upload, switching and deleting certificates |
| **Webhook** | connect a Telegram bot to a script on one of the sites; the bot token goes from the phone to Telegram only |
| **Activity** | every change made through the panel, who made it and whether it succeeded |

Installable as an app (PWA), Uzbek, Russian and English, light and dark themes
shared with the other xosting.net sites. A suspended hosting stays browsable,
with every change disabled until it is paid.

## Architecture

```
                         ┌──────────────────────── m.xosting.net (nginx, TLS) ───────────────────────┐
  phone ── HTTPS ──►     │   /        ─►  web       Next.js PWA                                       │
                         │   /api/    ─►  gateway   Go: JWT, per-user and per-IP limits, routing      │
                         └─────────────────────────────┬──────────────────────┬──────────────────────┘
                                                       │                      │
                                          /api/panel/  ▼        /api/insights/▼
                                          panel (Go)  ───────── audit stream ──► insights (Python)
                                          │    │    │           Redis Streams     │  activity feed
                         ownership check  │    │    │                             │  usage history
              hosting-service ◄───────────┘    │    └── unix socket ──┐           ▼
              (xosting.net platform)           ▼                      ▼         PostgreSQL
                                     ISPmanager API          fsagent (host, root)
                                     sites, PHP, SSL,        one child per request, running
                                     databases, FTP,         as the hosting user, confined
                                     cron, mail, quotas      to its home with openat2
```

| Component | Language | Responsibility |
|---|---|---|
| [`cmd/gateway`](cmd/gateway) | Go | the only public API entry: verifies the platform's access token, rate limits per user and per IP (stricter for uploads, archives and certificates), routes to services |
| [`cmd/panel`](cmd/panel) | Go | the panel API: checks that the hosting account belongs to the caller, validates input, drives ISPmanager, talks to fsagent, publishes audit events |
| [`cmd/fsagent`](cmd/fsagent) | Go | host daemon for file work ISPmanager's API cannot do reliably (copy, extract, streaming upload and download) |
| [`services/insights`](services/insights) | Python, FastAPI | consumes audit events into an activity feed, samples disk and plan usage every hour |
| [`web`](web) | TypeScript, Next.js | the PWA |

More in [docs/architecture.md](docs/architecture.md); decisions are recorded as
[ADRs](docs/adr).

## Security

The panel touches customers' files and credentials, so it is built to fail closed:

- **No new accounts or passwords.** Sign-in is xosting.net's own; the access token stays in memory and is refreshed from an HttpOnly cookie.
- **Ownership on every request.** The hosting account is resolved from hosting-service with the caller's own token; IDs from the URL are never trusted on their own.
- **Files are handled as the customer.** fsagent drops to the hosting user's uid and gid before touching anything, sets `no_new_privs`, and resolves every path with `openat2(RESOLVE_BENEATH | RESOLVE_NO_MAGICLINKS)`: `..`, absolute symlinks and links to `/etc/shadow` cannot leave the home directory. Folders the control panel manages are protected.
- **Archives are untrusted.** Zip-slip, symlink entries, size and ratio limits (zip bombs).
- **Signed, single-use requests to fsagent.** HMAC over user, timestamp and nonce, a 30 s window and a replay cache.
- **Least privilege at runtime.** Distroless non-root images, read-only root filesystems, no capabilities, ports on 127.0.0.1 only; fsagent runs under a hardened systemd unit.

Details and the threat model: [docs/security.md](docs/security.md).

## Development

Requirements: Go 1.25, Python 3.12, Node 22 (or just Docker: `make` falls back to containers).

```sh
make test          # Go (race detector), insights (ruff + pytest), web (tests, typecheck, lint)
make test-go       # fsagent's uid-switching tests run when executed as root
```

The API is described in [api/openapi.yaml](api/openapi.yaml).

## Deployment

m.xosting.net runs beside the xosting.net platform and joins its Docker network:

```sh
deploy/mobilectl env       # root-only env files built from the platform's configuration
deploy/mobilectl fsagent   # build and install the host file agent (systemd)
deploy/mobilectl db        # insights database and role
deploy/mobilectl up        # build and start gateway, panel, insights and web
deploy/mobilectl nginx     # install the vhost (after the certificate is issued)
deploy/mobilectl status
```

See [deploy/](deploy) for the compose file, nginx vhost and systemd unit.

## License

Proprietary. © xosting.net
