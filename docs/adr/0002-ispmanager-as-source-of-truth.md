# 0002. ISPmanager stays the source of truth

Status: accepted

## Context

Sites, databases, mail and cron could be modelled in the panel's own database and
synchronised to the server, as the platform does for orders and invoices.

## Decision

The panel keeps no copy of server state. Every read goes to ISPmanager, every
write is a partial ISPmanager edit (`sok=ok` with only the changed fields), as
the hosting user (`su=`).

## Consequences

- Changes made in ISPmanager, by support or by the customer elsewhere, show up
  immediately; there is nothing to reconcile.
- Validation happens before the call, and ISPmanager's own errors are mapped to
  field errors (`value` → the field, `exists` → 409).
- The panel depends on ISPmanager being up for everything except files. Calls
  are bounded by a concurrency limit and a timeout.
- History is the one thing ISPmanager does not keep; `insights` records it from
  the audit stream.
