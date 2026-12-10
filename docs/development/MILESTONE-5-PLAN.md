# Milestone 5 Plan — Robustness and Operations

- **Status:** Active. Scope is set by [ADR-008](../decisions/ADR-008-milestone-5-synchronous-hardening.md): harden synchronous federation and recovery; do not add durable federation queues or replicate community message content. The operator backup CLI and restore runbook are implemented; end-to-end restore validation remains ahead.
- **Goal:** Make the working networked prototype recoverable, observable and bounded under routine failures before expanding its feature surface.
- **Roadmap contract:** [Milestone 5 in ROADMAP.md](../../ROADMAP.md#milestone-5--robustness-and-production-foundations), sequenced by [ADR-003](../decisions/ADR-003-prototype-first-roadmap.md).
- **Current boundary contracts:** [server process/CLI v1](../architecture/server-process-v1.md), [SQLite storage v1](../architecture/user-storage-sqlite-v1.md), [federation v1](../protocols/federation-v1.md), and [community/messaging v1](../protocols/community-messaging-v1.md).
- **Full M5 contract:** [Milestone 5 Robustness Specification](MILESTONE-5-ROBUSTNESS-SPEC.md).

## Delivery order

### 1. Backup and restore operations

- [x] Add an operator CLI to produce a private, consistent SQLite backup without overwriting an existing file.
- [x] Document the restore procedure that preserves a pre-restore copy, handles SQLite WAL sidecars safely, and verifies the restored database through normal startup.
- [ ] Validate restore end to end using a disposable server process and a populated database.
- [ ] Add end-to-end command tests for backup from populated storage, destination collisions, active-server locking, and restart from a restored database.

### 2. Synchronous federation and message recovery

- [ ] Preserve synchronous federation v1 read-only behavior while testing bounded timeout/retry, disconnect, invalid response, restart and route-policy failures.
- [ ] Exercise message idempotency after uncertain HTTP outcomes and deduplication/history catch-up after lost or repeated WebSocket events.
- [ ] Confirm two-host locality: no message body is present in the home server's database after a community write.
- [x] Defer durable federation queues and cross-server message content from M5 under ADR-008. Revisit only with a specific approved event class and delivery requirement.

### 3. Failure recovery and operations

- [ ] Add focused disconnect, restart, duplicate, malformed-input and resource-exhaustion tests around the existing protocols.
- [ ] Verify loopback health probes and privacy-safe operational logs without adding a remotely exposed metrics/admin listener.
- [ ] Document upgrade and recovery boundaries, supported Linux runtime assumptions, and limits of current backup/restore guarantees.

### 4. Robustness review

- [ ] Run bounded load and fault-injection exercises against disposable local nodes and report workload, environment, latency and resource growth.
- [ ] Review quotas, retry budgets, stale-data retention, logs and operator exposure; document deferred platform work explicitly.
- [ ] Resolve the API limiter's exact active-key ceiling at the limit boundary and add limit−1/limit/limit+1 coverage as required by the robustness specification.

## Exit criteria

- Temporary failures do not silently lose or duplicate the selected prototype events; recovery behavior is tested across restart.
- Operators can back up, restore, upgrade and monitor a server using documented procedures.
- Resource limits and supported-platform boundaries are explicit and verified.

## Current implementation slice

`acord-server database backup --config PATH --destination PATH` exposes the SQLite `VACUUM INTO` snapshot operation. It refuses to overwrite a destination and uses the storage adapter's exclusive database lock, so the server must be stopped. CLI and backup behavior have tests; restore is documented but still needs an end-to-end process validation. The complete scope and acceptance contract is `MILESTONE-5-ROBUSTNESS-SPEC.md`; command behavior is in `docs/architecture/server-process-v1.md`, and operational steps are in `SERVER-OPERATIONS.md`.
