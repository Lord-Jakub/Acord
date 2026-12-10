# Milestone 5 Robustness and Operations Specification

- **Status:** Normative M5 scope; accepted locality and delivery decision in [ADR-008](../decisions/ADR-008-milestone-5-synchronous-hardening.md)
- **Goal:** Harden the existing networked prototype's synchronous requests, persisted writes, recovery, resource bounds and operator visibility without changing the product's message ownership model.
- **Roadmap:** [Milestone 5](../../ROADMAP.md#milestone-5--robustness-and-production-foundations)
- **Related contracts:** [server process/CLI v1](../architecture/server-process-v1.md), [SQLite storage v1](../architecture/user-storage-sqlite-v1.md), [federation v1](../protocols/federation-v1.md), [cross-server membership v1](../protocols/cross-server-membership-v1.md), [community/messaging v1](../protocols/community-messaging-v1.md), [client/server API v1](../protocols/client-server-api-v1.md), [health API v1](../protocols/server-health-api-v1.md)

## 1. Scope and invariants

Milestone 5 hardens the behaviors that exist in Milestone 4. It does not add a new asynchronous server-to-server event class.

The following are invariants for every M5 implementation and test:

1. A community server remains authoritative for its members, channels, messages and message history. The home server MUST NOT receive a copy of community message bodies as a side effect of M5 work.
2. Federation v1 remains bounded, synchronous and read-only (`descriptor.get`, `peer.list`, `user.profile.get`). No durable federation outbox/inbox, queue, acknowledgement protocol or queue retention rule is added in M5.
3. API v1, federation v1, membership v1 and descriptor v1 wire semantics, signature bytes, error meanings, identifiers and authority boundaries remain unchanged. A future incompatible behavior requires a new version and migration plan.
4. An accepted durable message mutation is committed in SQLite before its HTTP success response. A lost WebSocket event does not undo that mutation; clients recover by message sequence from the community host.
5. M5 MUST NOT silently delete retained messages, profiles, memberships, descriptors or backups to recover capacity. Persistent data retention remains as specified by the current storage and messaging contracts.
6. Route policy, peer allow/deny policy, authentication, authorization, input validation and privacy requirements continue to apply during timeout, retry, restart and overload paths.

Durable queues for encrypted DMs belong to the separately specified Milestone 6 inbox. Any other future queue requires an owner-approved event class, authority, audience, privacy/retention policy and versioned interoperability contract before implementation.

## 2. Failure and recovery semantics

| Operation | Persistence/acknowledgement point | Failure and retry behavior |
|---|---|---|
| Community message create | One SQLite transaction commits the message, sequence and author/idempotency record. HTTP `201` means newly committed; `200` means the same idempotent request was already committed. | After an uncertain response, retry with the exact same UUIDv4 `Idempotency-Key` and identical normalized body. Same key with different body is `409 conflict`. The server MUST NOT allocate another sequence or emit another create event for a duplicate. |
| Community message edit | Compare-and-swap revision commits atomically; HTTP success follows commit. | On an uncertain result, refetch the message. Retry only with the same expected revision; a concurrent edit produces `409 conflict`. |
| Community message delete | First tombstone commits atomically; repeated delete is idempotent and does not emit another deletion event. | On an uncertain result, refetch. Do not restore or re-expose the body. |
| WebSocket message event | Best-effort notification after the corresponding commit. It is not a storage acknowledgement. | Events may be missed, repeated or delayed. Deduplicate by the existing message/event identity and channel sequence/revision, then fetch history after the last contiguous sequence. No offline event queue is implied. |
| Federation descriptor and peer reads | No remote mutation. Local descriptor/high-water state is persisted according to descriptor v1 before an introduced descriptor is used. | Retry only under federation v1 bounds. Invalid, stale, denied or malformed data is rejected without fallback to a forbidden route. |
| Federation home-profile read/refresh | Community-local profile snapshot is replaced only after the signed response, nonce, identity, status and avatar validate and the local snapshot write commits. | A failed request preserves the prior snapshot. A retry uses a fresh nonce and the existing per-member/home-server rate budget. Do not report the failed remote read as a successful refresh. |
| Cross-server join | Membership and verified profile snapshot are persisted by the community server; the scoped session is issued only after successful validation. | A challenge is single-use. After an uncertain/failed completion the client obtains a fresh challenge. Duplicate valid joins return the existing membership and do not duplicate it. No pending join is queued for later completion. |

The exact HTTP shapes, response codes, event envelopes, pagination, sequence, profile and federation retry rules remain those in the linked v1 contracts. M5 may add tests and internal diagnostics; it MUST NOT silently adjust v1 external semantics.

## 3. Resource limits and abuse controls

The following limits are the supported M5 prototype profile. Existing protocol specifications remain the canonical source; this summary is an audit checklist. Operators may use stricter limits where the contract permits but MUST NOT raise a protocol maximum without a new protocol version or compatible negotiation.

| Boundary | Limit/bound | Overload behavior |
|---|---|---|
| Client API headers and JSON | 16 KiB headers; 2 MiB JSON body; server read-header timeout 5 s; idle timeout 90 s | Reject oversized/malformed requests before unbounded allocation; return the existing v1 error shape. |
| Messages/history | Message body defaults to 1 MiB; config range is 1 byte–16 MiB. History pages are 1–100 items. | Reject body over the configured value before persistence; do not truncate. Cursor recovery remains bounded by page size. |
| Avatar | Source and normalized data at most 1 MiB; 4096 pixels per dimension; 16 million pixels; two concurrent decode slots. | Reject invalid/oversized input; when decode slots are occupied return the existing resource-busy failure. Never retain the unnormalized source. |
| Authentication challenges | 10,000 live challenges per process and at most five per `(purpose,user_id)`; expiry is pruned before admission. | Reject new challenge with `resource_limit`; do not evict an unexpired challenge to make room. Challenges remain memory-only and restart-invalidated. |
| Sessions and WebSocket tickets | At most 10,000 of each per process; opaque tokens are 32 random bytes; session absolute lifetime 7 days, idle lifetime 24 hours; ticket lifetime 30 seconds and single-use. | Reject new allocation at capacity. Expired entries are pruned. Restart invalidates both. |
| API request rates | Registration challenge/completion: 5/minute/source; login challenge/completion: 20/minute/source; authenticated writes: 60/minute/account; avatar upload: 10/hour/account. | Return `429 rate_limited` and integer `Retry-After`. Limits are abuse controls, not proof of identity. |
| Federation membership/profile | Join attempts: 20/minute/source; home lookup: at most 120/minute/home server; profile refresh: 30/minute/member; home profile lookup and response limits from membership/federation v1. | Return the existing rate/resource errors; do not issue an unbounded retry or bypass route policy. |
| Federation streams/frames | 2 MiB frame; 10 s request deadline; at most 32 streams/process and 8 per peer; at most 8 profile fetches concurrently per remote server. | Close timed-out/malformed streams and release capacity. Never allocate from an unchecked frame length. |
| Peer discovery | At most 32 authenticated peers, 2 simultaneous discovery dials, 10 new discovery dials/minute, 256 non-connected descriptors and 4096 descriptor high-water records. | Reject/drop the newest ineligible discovery candidate according to federation v1; never evict a rollback-protection high-water record or bypass route/deny policy. |
| Rate limiter state | At most 20,000 active limiter keys in the API process. | Reject excess new work with `resource_limit`; expired keys are pruned. M5 tests must establish that churn cannot grow this map without bound. |
| SQLite | WAL with `synchronous=FULL`, single Acord process lock, 5 s busy timeout. | Busy/constraint/IO failures do not partially commit transactions. Do not auto-prune persistent messages or profiles. Database size has no application hard cap in M5; operators monitor and provision the containing filesystem. |

If the filesystem is full or SQLite reports an IO failure, the server MUST preserve existing rows, surface an operation failure, log a privacy-safe diagnostic, and remain recoverable after the operator restores capacity. The server MUST NOT delete message history, backups, peer high-water state or identity data as an automatic response.

Any limit mismatch between this summary and a canonical v1 contract is a spec defect: correct this summary to match the canonical contract, not the wire contract to match this summary.

## 4. Operations: backup, restore and upgrade

The command contract is in [server-process/CLI v1](../architecture/server-process-v1.md); executable steps are in [Server Backup and Restore](SERVER-OPERATIONS.md).

Required operator guarantees:

- Backups use SQLite `VACUUM INTO`, produce an owner-only file, sync it before publication and never overwrite an existing destination.
- The current CLI backup operation requires the server stopped because the database adapter uses an exclusive process lock.
- Restore is performed with the server stopped, after making a separate pre-restore backup. Restore stages a same-directory temporary file, replaces the database atomically, removes only stale WAL/SHM sidecars while stopped, then verifies normal startup and readiness.
- Backup/restore does not include server keystores, config, peer state, client vaults or logs. Those artifacts need separately protected copies. Database backups are plaintext SQLite and MUST receive owner-only protection.
- Before binary/config/schema upgrades, operators stop the server and preserve config, peer state, keystore and a database backup. Startup may apply forward SQL/peer-state migrations. M5 does not promise downgrade compatibility: rollback to an older binary requires restoring the matching pre-upgrade database and peer state, not just replacing the executable.
- No restore procedure may copy a live SQLite main file or combine a main file with WAL/SHM sidecars from another database state.

M5 acceptance requires a populated disposable database to be backed up, restored, restarted, and checked for accounts, avatars, community memberships and messages. Failure tests must prove a bad backup or failed restore leaves the pre-restore copy intact and never silently falls back to an empty database.

## 5. Monitoring and logs

- `/healthz` and `/readyz` remain the loopback-only health interface in health API v1. Liveness means the process can handle local requests. Readiness means required local startup dependencies are initialized; it does not require an outbound peer and MUST NOT be redefined as mesh health.
- M5 does not add a remotely exposed administration or metrics listener. Operators monitor health endpoints locally, inspect structured server logs, and monitor filesystem/database/backup capacity with their host's tools.
- Logs MUST NOT contain private keys, recovery phrases, bearer tokens, challenge signatures/nonces, message bodies, bio text or avatar bytes. Prefer request IDs, operation names, bounded error categories, elapsed time and aggregate counts. User IDs and raw endpoints are omitted unless needed to diagnose a specific operator action; if logged, follow the applicable retention/access controls.
- Error details returned to clients stay generic and stable. Internal diagnostics may contain wrapped causes but MUST NOT include request bodies or secrets.
- The runbook MUST cover process readiness, database/backup age and free disk space, plus what to inspect when a synchronous federation request fails. Health endpoints do not establish that another server is reachable.

## 6. Compatibility and upgrade rules

1. Preserve all accepted v1 protocol and API wire semantics and published fixtures.
2. Add regression tests before changing a failure path. Do not translate a temporary error into success or treat an unverified profile/descriptor as cached state.
3. Database migrations remain ordered, transactional and forward-only. A failed migration MUST leave the prior schema usable and recorded versions consistent.
4. Peer descriptor high-water state survives restart and may not be reset by cache eviction or recovery automation.
5. Config v1–v4 meanings remain unchanged. A new operator setting requires a documented config-version policy and migration behavior before code relies on it.
6. M5 tests use disposable local services/databases and do not depend on public internet services.

## 7. Required verification

Every M5 increment adds focused tests for its behavior. Before the milestone is declared complete, run and record:

### Persistence and operations

- Backup populated storage; verify owner-only mode, no overwrite, source/destination separation, and active-server lock rejection.
- Restore a populated database after a clean stop; verify account/profile/avatar, community/membership and message data; restart and verify readiness.
- Corrupt/truncate a restore candidate and prove startup fails explicitly while the preserved pre-restore copy remains usable.
- Inject migration failure and unknown newer schema; prove transaction/version rollback and clear startup failure.
- Exercise SQLite busy timeout and disk/IO failure; prove no partially applied account, profile, membership, message or idempotency record.

### Network and client recovery

- Federation malformed/oversized frame, wrong request ID, duplicate request, timeout, reset and restart; verify stream cleanup and existing retry caps.
- Descriptor equivocation/expiry, route denial, peer/dial capacity and restart high-water protection; verify no forbidden fallback.
- Home profile unavailable, invalid signature/nonce/key/status/avatar and rate exhaustion; verify old snapshots remain unchanged and no unverified data is served.
- Message create with lost response then identical-key retry; verify one row, one sequence allocation and one create event. Changed-body reuse must conflict.
- WebSocket disconnect before/after commit, duplicate/out-of-order events and server restart; verify history catch-up restores the authoritative state without duplicate visible messages.
- Cross-server A-to-B and B-to-A join/reconnect journey with independent processes. Verify message bodies remain only at the community host.
- Mixed-version conformance for unchanged v1 fixtures and rejection of unsupported versions/operations.

### Load, limits and platform

- Run bounded load/fault injection at documented concurrency and message sizes. Record machine/OS/Go version, workload shape, latency percentiles, memory/database growth, throttling and failures. M5 defines no universal throughput target; all finite limits above must remain enforced under load and the server must fail closed at capacity.
- Test every quota boundary at limit−1, limit and limit+1, including expiry/prune and contention races.
- Exercise the supported Linux profile. Other platforms remain unsupported until file permissions/locking, process shutdown, filesystem atomicity and tests have an explicit implementation and CI profile.

## 8. Milestone acceptance

Milestone 5 is complete only when:

- Existing synchronous federation and client message recovery preserve data and do not duplicate committed messages across tested timeout/disconnect/restart cases.
- Backup/restore/upgrade/recovery steps are executable and tested with populated disposable data; operators can verify local health and storage capacity.
- Resource limits and overload behavior are documented, enforced and tested without automatic deletion of user data.
- Logs and health monitoring meet the privacy and exposure rules above.
- The supported platform boundary and validation evidence are current in `docs/development/STATUS.md`.
- No M5 implementation introduces a durable federation queue or copies community message content to a home server.
