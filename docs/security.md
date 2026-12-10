# Security

## Assets

- customers' files, including application secrets such as `.env` and `wp-config.php`
- credentials the panel sets: database, FTP and mailbox passwords
- the ISPmanager admin API credentials held by `panel` and `insights`
- the integrity of other customers on the same server

## Trust boundaries

| Boundary | Control |
|---|---|
| internet → nginx | TLS, HSTS, request and connection limits, body limits |
| nginx → gateway | only `127.0.0.1`; `X-Real-IP` honoured only from trusted proxies |
| gateway → panel / insights | private Docker network; tokens are verified again downstream |
| panel → hosting-service | the caller's own token: the platform decides ownership |
| panel → ISPmanager | admin credentials, always with `su=<hosting user>` of an owned account |
| panel → fsagent | unix socket reachable only by group `xosting-fsagent`, HMAC handshake |
| fsagent → files | the hosting user's uid, `no_new_privs`, `openat2` beneath the home |

## Threats and mitigations

**Acting on someone else's hosting.** `{account}` is looked up through
hosting-service with the caller's token, and the ISPmanager user name comes from
that answer, never from the request.

**Path traversal and symlink escapes.** Paths are cleaned and must be relative to
the home; every open goes through `openat2(RESOLVE_BENEATH | RESOLVE_NO_MAGICLINKS)`
on a directory descriptor of the home, so `..`, absolute symlinks, `/proc/self/…`
and links planted by the customer cannot reach outside, even under a race. Even
if they could, the process runs as the customer and the kernel's permissions
apply. Covered by `fsroot` unit tests and by the end-to-end test (a symlink to
`/etc/shadow` is refused).

**Damaging the hosting layout.** `www`, `logs`, `email`, `php-bin`, `tmp`,
`mod-tmp`, `.cagefs` and `.cl.selector` at the top of the home cannot be deleted,
renamed or replaced.

**Malicious archives.** Entries are validated like any path; symlinks and
devices are skipped; total size, entry count and compression ratio are limited.

**Command injection through ISPmanager.** Every value is validated with a strict
pattern before it is sent (domains, database and user names, crontab fields,
PHP versions); cron commands are one line. Requests are form-encoded, never
built by string concatenation.

**Weak credentials.** Passwords the panel sets need 10+ characters with upper
and lower case and digits; the app generates 20-character ones.

**Replay or forgery on the fsagent socket.** HMAC-SHA256 over a versioned
message with user, timestamp and nonce; ±30 s window; nonces cached for the
window; constant-time comparison.

**Resource exhaustion.** Rate limits at nginx, gateway (per user, per IP, heavy
operations) and fsagent (global and per-user concurrency with a bounded queue);
upload, edit, copy and listing limits; one child per request with a timeout and
`Pdeathsig`.

**Secrets in logs.** ISPmanager credentials go in the POST body, not the URL;
passwords are never logged or recorded in the activity feed; configuration
errors name the variable, not its value.

**Browser.** The access token lives in memory only; the refresh token is an
HttpOnly cookie on `api.xosting.net`, which allows `m.xosting.net` by CORS.
`X-Frame-Options: DENY`, `nosniff`, a strict referrer policy and a permissions
policy; the service worker never caches API responses.

## Runtime hardening

- containers: distroless `nonroot`, read-only root filesystem, `cap_drop: ALL`,
  `no-new-privileges`, published on `127.0.0.1` only
- fsagent unit: capability bounding set limited to switching users, `ProtectSystem`,
  `ProtectKernel*`, `RestrictAddressFamilies=AF_UNIX`, `PrivateDevices`, `LimitCORE=0`

## Reporting

Please report vulnerabilities privately, through a support ticket at
https://my.xosting.net, rather than in a public issue.
