# Milestone 5 Plan — Robustness and Operations

- **Status:** Active. The operator backup CLI and restore runbook are implemented; end-to-end restore validation and durable federation delivery remain ahead.
- **Goal:** Make the working networked prototype recoverable, observable and bounded under routine failures before expanding its feature surface.
- **Roadmap contract:** [Milestone 5 in ROADMAP.md](../../ROADMAP.md#milestone-5--robustness-and-production-foundations), sequenced by [ADR-003](../decisions/ADR-003-prototype-first-roadmap.md).
- **Current boundary contracts:** [server process/CLI v1](../architecture/server-process-v1.md), [SQLite storage v1](../architecture/user-storage-sqlite-v1.md), [federation v1](../protocols/federation-v1.md), and [community/messaging v1](../protocols/community-messaging-v1.md).

## Delivery order

### 1. Backup and restore operations

- [x] Add an operator CLI to produce a private, consistent SQLite backup without overwriting an existing file.
- [x] Document the restore procedure that preserves a pre-restore copy, handles SQLite WAL sidecars safely, and verifies the restored database through normal startup.
- [ ] Validate restore end to end using a disposable server process and a populated database.
- [ ] Add end-to-end command tests for backup from populated storage, destination collisions, active-server locking, and restart from a restored database.

### 2. Bounded durable federation delivery

- [ ] Inventory events that need delivery across servers and identify the authoritative owner, idempotency key and expiry behavior for each.
- [ ] Specify a versioned federation event protocol before implementation: event IDs, acknowledgements, retry windows, deduplication, ordering, resource limits, mixed-version handling and conformance fixtures.
- [ ] Implement a durable bounded outbox/inbox only for the selected event classes; do not imply message-history replication or end-to-end delivery without an explicit contract.

### 3. Failure recovery and operations

- [ ] Add focused disconnect, restart, duplicate, malformed-input and resource-exhaustion tests around the selected protocol operations.
- [ ] Define observable health/metrics without logging message content, secrets or unnecessary user identifiers.
- [ ] Document upgrade and recovery boundaries, supported Linux runtime assumptions, and limits of current backup/restore guarantees.

### 4. Robustness review

- [ ] Run bounded load and fault-injection exercises against disposable local nodes after the durable delivery contract exists.
- [ ] Review quotas, retry budgets, stale-data retention, logs and operator exposure; document deferred platform work explicitly.

## Exit criteria

- Temporary failures do not silently lose or duplicate the selected prototype events; recovery behavior is tested across restart.
- Operators can back up, restore, upgrade and monitor a server using documented procedures.
- Resource limits and supported-platform boundaries are explicit and verified.

## Current implementation slice

`acord-server database backup --config PATH --destination PATH` exposes the SQLite `VACUUM INTO` snapshot operation. It refuses to overwrite a destination and uses the storage adapter's exclusive database lock, so the server must be stopped. CLI and backup behavior have tests; restore is documented but still needs an end-to-end process validation. The CLI contract is in `docs/architecture/server-process-v1.md`; operational steps are in `docs/development/SERVER-OPERATIONS.md`.
