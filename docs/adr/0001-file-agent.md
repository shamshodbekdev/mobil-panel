# 0001. A host agent for file operations

Status: accepted

## Context

ISPmanager's API covers file management, but on our version copy, extract and
upload answer `ok` through the API and do nothing. A file manager that sometimes
silently does nothing is worse than none.

The panel runs in a container. Mounting `/var/www` into it would give one process
read and write access to every customer, as root or as a uid that would need
broad permissions.

## Decision

A small daemon on the host, `fsagent`, does file work **as the hosting user**:
root only to start one short-lived child per request with the user's
credentials. The child is confined to the home with `openat2(RESOLVE_BENEATH)`,
serves one HTTP request over the inherited socket and exits.

The panel talks to it over a unix socket, authenticated with an HMAC handshake.

## Consequences

- File operations obey the kernel's permissions, quotas and ownership exactly
  as if the customer ran them; new files belong to the customer.
- A bug in the file code cannot reach another customer or the system.
- One process start per request (a few milliseconds) is the cost; listing and
  editing remain fast enough on a phone.
- One more component to deploy: a systemd unit, installed by `deploy/mobilectl fsagent`.
