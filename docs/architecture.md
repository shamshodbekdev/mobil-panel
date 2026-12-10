# Architecture

## Context

xosting.net is a set of services (auth, billing, hosting, domains, support) behind
one API gateway. Hosting itself is ISPmanager on a CloudLinux server: every hosting
account is an ISPmanager user (`uxs…`) with a home directory under `/var/www`.

The mobile panel is a separate product with its own repository and release cycle.
It **does not own customers or hosting accounts**: it reads them from the
platform with the customer's own token, and only adds what a phone needs.

## Request path

1. nginx terminates TLS for `m.xosting.net`, serves the PWA from `web` and sends
   `/api/` to `gateway`, setting `X-Real-IP`.
2. `gateway` verifies the access token (HS256, issuer `xosting-auth`, audience
   `xosting-api`, type `access`), applies a token bucket per user and per IP, a
   tighter one for heavy operations, strips the prefix and proxies to `panel`
   (`/api/panel/`) or `insights` (`/api/insights/`). Unknown prefixes are 404.
3. `panel` verifies the token again (no service trusts the network), then
   resolves `{account}` through hosting-service **with the caller's token**. Only
   `active` and `suspended` accounts are served; suspended ones are read-only.
4. The operation goes to ISPmanager (`su=<hosting user>`) or to fsagent.
5. The outcome, success or failure, is published to the `panel.audit` Redis
   stream. Publishing is bounded to 2 s and a failure is only logged: it
   never fails the request.
6. `insights` consumes the stream in a consumer group into PostgreSQL; crashed
   or renamed consumers' pending entries are reclaimed with `XAUTOCLAIM`.

## Services

### gateway (Go)

Stateless. Limits live in memory with idle eviction; a restart forgets them, which
is acceptable for abuse protection (the platform gateway and nginx limit too).

### panel (Go)

| Package | |
|---|---|
| `internal/ispmgr` | ISPmanager client: form-encoded POST with `authinfo` in the body (never the URL, so it is not logged), concurrency limit, typed errors (`exists`, `missed`, `access`, `value` with the field) |
| `internal/hosting` | ownership lookup with a short per-token cache |
| `internal/fsclient` | fsagent client: one signed connection per request |
| `internal/panel` | HTTP handlers, validation, mapping to user-facing errors |
| `internal/audit` | `Publisher` interface, Redis Streams implementation |
| `internal/platform` | config, logging, HTTP helpers and JWT verification shared by the Go services |

ISPmanager edits are partial (`sok=ok` with only the changed fields) so a PHP
change cannot reset a site's aliases or redirects.

### fsagent (Go, host)

See [ADR 0001](adr/0001-file-agent.md). A root daemon listening on
`/run/xosting-fsagent/agent.sock` (mode 0660, group `xosting-fsagent`, which only
the panel container has). For each connection it:

1. reads one length-prefixed handshake frame and checks the HMAC, the time window
   and the nonce;
2. looks the user up: name prefix, uid ≥ 1000, home under `/var/www/<user>/data`;
3. waits for a global and a per-user slot (bounded queue, then `rate_limited`);
4. re-executes itself as `child` with the user's uid, gid and groups, a new
   session, `Pdeathsig` and the connection as fd 3;
5. the child sets `no_new_privs`, disables core dumps, opens the home with
   `openat2` and serves exactly one HTTP request, then exits.

A crash, a leak or a hang affects one request of one customer.

### insights (Python)

FastAPI with SQLAlchemy (async) and Alembic. Two background workers: the audit
consumer and an hourly sampler that reads disk and plan usage for every account
from ISPmanager. Retention: 180 days of activity, 400 days of usage.

### web (Next.js)

A client-rendered PWA; the server only renders the shell and reads the theme and
language cookies so the first paint is right. The service worker caches the app
shell and hashed assets, never `/api/`.

## Data

| Store | Owner | Content |
|---|---|---|
| PostgreSQL `insights_db` | insights | `activity`, `usage_samples` |
| Redis db 6 | panel → insights | `panel.audit` stream (capped) |
| ISPmanager | — | the source of truth for everything on the server |

The panel itself is stateless.

## Failure modes

| Failure | Effect |
|---|---|
| ISPmanager down | 503 `panel_unavailable` for sites, databases, FTP, cron, mail; files keep working |
| fsagent down | 503 for files; everything else works |
| Redis down | activity is not recorded; the panel works |
| insights down | home shows no history or activity; the panel works |
| hosting-service down | 503: without ownership nothing is served |
