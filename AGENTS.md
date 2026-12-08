# AGENTS.md — Instructions for AI Coding and Documentation Agents

These instructions apply to every agent working in the Acord repository. Follow them unless a higher-priority instruction or an explicit project-owner decision overrides them.

## 1. Mission and priorities

Build Acord as a decentralized, federated communication platform inspired by Discord. Preserve independent server operation, user-controlled cryptographic identity, portable identity, community autonomy and privacy-aware transport selection.

When instructions conflict, use this order:

1. Safety, security and legal requirements.
2. Explicit decisions from the project owner.
3. Accepted ADRs.
4. Normative protocol specifications.
5. Architecture documents and roadmap.
6. Existing implementation conventions.
7. Your own judgement.

Do not treat brainstorming notes, candidate technologies or examples as finalized requirements.

## 2. Before changing anything

1. Read this file and the relevant architecture, protocol and package documentation.
2. Inspect the existing implementation before proposing a replacement. Search for existing abstractions, tests, interfaces and call sites.
3. Identify the precise task, affected modules, protocol versions and data migrations.
4. Check whether the task conflicts with an accepted ADR or an existing wire/API contract.
5. Prefer the smallest coherent change that completes the task.

Do not ask the user to repeat information already present in the repository or conversation.

## 3. Progress and communication

For work that takes more than a trivial edit, communicate:

- What you are changing and why.
- Which modules and specifications are affected.
- What is complete, in progress or blocked.
- Which tests or checks you ran and their results.
- Any unresolved decision that genuinely requires the project owner's input.

Keep `docs/development/STATUS.md` current when a task changes milestone status, a significant capability, a blocker or the next recommended work item. Do not turn it into a noisy log of every small edit. For substantial work, record a concise change summary in the relevant pull request or handoff.

Never claim a test, build, migration or manual verification succeeded unless you actually ran it and observed the result. Distinguish a test that was not run from one that failed.

When a requested task is complete and its checks pass, create a descriptive Git commit and push it to the configured GitHub remote by default. This is the project owner's standing authorization for completed repository work; do not ask for confirmation again. Include only changes belonging to the task. Never commit secrets, credentials, generated build outputs, or unrelated work. If the worktree contains changes whose ownership or intended inclusion is unclear, stop before committing and report the specific files.

### Prototype-first delivery

Follow the current sequencing decision in [ADR-003](docs/decisions/ADR-003-prototype-first-roadmap.md) and `ROADMAP.md`: deliver a coherent working prototype first, including its network foundation, base protocols, user identity and usable client journey. Schedule broad reliability, scale, operational and platform hardening after the end-to-end networked prototype works.

Prototype sequencing does not relax security, privacy, protocol-specification, authentication, authorization, input-validation or data-integrity requirements. Each prototype increment still needs focused tests for its main user journey and security-critical rejection paths. Defer exhaustive failure matrices, load/chaos testing, broad platform coverage and production operations work to the robustness phase unless a current contract or a concrete risk makes them necessary sooner.

## 4. Code style and comments

- Follow the formatter, linter and idioms of the language already used in the affected module.
- Prefer clear names and straightforward control flow over clever abstractions.
- Keep functions focused. Extract a helper when it clarifies a meaningful operation, invariant or reusable behavior; do not fragment code into meaningless one-line wrappers.
- Keep files and packages cohesive. Avoid circular dependencies and broad catch-all packages.
- Keep domain rules independent of database drivers, network transports and UI frameworks where practical.
- Use interfaces at real boundaries (storage, transport, clock, identity/key provider), not for every concrete type.
- Handle errors explicitly. Add context without discarding the underlying error. Never silently ignore an error that affects correctness, security or persistence.
- Validate untrusted input at the boundary where it enters the system. Revalidate security-sensitive claims at the point of use.
- Avoid hidden global state. Pass dependencies explicitly where practical.
- Do not add dependencies without a concrete reason. Explain material dependency choices and assess maintenance, licensing, security and platform implications.

### Comments

Comments should explain **why**, security assumptions, invariants, non-obvious ordering constraints, compatibility constraints or surprising trade-offs. Do not paraphrase an obvious line of code.

- Add language-required documentation comments for exported public APIs (including Go exported declarations).
- Document concurrency ownership, lifecycle and cancellation expectations where they are not obvious.
- Document units, timestamp semantics, identifier scope and nullable/optional field behavior.
- Explain security-sensitive decisions and link to the relevant threat-model or protocol section.
- Keep examples and comments synchronized with behavior.

## 5. Modularity and architecture

Maintain the logical boundaries in `docs/architecture/overview.md` and `docs/architecture/project-structure.md`.

- **Domain:** identity, community, membership, messages and policy concepts.
- **Application:** use cases and orchestration across domain concepts.
- **Ports:** interfaces required by application logic.
- **Adapters/infrastructure:** database, libp2p, relay, filesystem, HTTP/WebSocket and platform-specific integrations.
- **Protocol packages:** versioned serialization, validation and protocol state handling.
- **Client:** UI and client-side application state; do not let UI types leak into server domain models.

Start with a modular monolith unless an accepted ADR justifies service separation. Do not introduce microservices, message brokers, distributed consensus or blockchain infrastructure merely for fashion or speculative scale.

Do not let a transport-specific type become the identity of a user or logical server. In particular, keep the application `server_id` distinct from a libp2p `PeerID`, and maintain an explicit verifiable association between them.

## 6. Protocol and API discipline

Protocol specifications are contracts, not suggestions for each implementation agent to reinterpret.

**Interoperability documentation is required for every communication boundary.** Before or alongside implementing anything that communicates across process, machine, client/server or adapter boundaries, write an implementation-agnostic specification detailed enough for an independent team to build a compatible implementation without consulting this code. This includes network protocols, HTTP/WebSocket APIs, serialized files exchanged between tools, plugin/adapter contracts and externally consumed command interfaces. Specify exact data types and encodings, field semantics, authentication and authorization, state transitions, error behavior, limits, compatibility and test vectors. Code must not be the only definition of observable behavior.

Before implementing or changing a protocol:

1. Read its current specification and versioning rules.
2. Identify participants, trust assumptions, state transitions and error behavior.
3. Check how authentication and authorization are performed.
4. Check idempotency, replay handling, retries, expiry and acknowledgements.
5. Check backward/forward compatibility and mixed-version behavior.
6. Add or update examples, test vectors and interoperability tests.

For any new wire/API behavior, make the canonical specification reviewable before implementation relies on it. TiddlyWiki entries link to and summarize that specification; they do not replace it.

Never silently change a field's meaning, serialization, signature input, identifier format, ordering rule or error behavior. A breaking change requires a new protocol version and a migration/compatibility plan. Update the protocol specification before or alongside the implementation.

Do not invent cryptographic algorithms, key exchange, signature schemes or end-to-end encryption protocols. Use reviewed, established libraries and designs. If a security-sensitive design is not specified, stop short of shipping an improvised implementation; document the gap and propose a decision.

Transport encryption and end-to-end message encryption are different security layers. Do not claim a message is end-to-end encrypted merely because a peer connection is encrypted.

## 7. Documentation requirements

Documentation is part of the implementation, not optional cleanup.

For every meaningful change:

- Update the relevant architecture page if component responsibilities, dependencies or data ownership changed.
- Update the relevant protocol document if observable behavior, wire data, validation or state transitions changed.
- Update configuration examples and operational documentation when settings or deployment behavior change.
- Update tests, examples and TiddlyWiki tiddlers when they describe affected code or behavior.
- Record significant architectural choices in an ADR under `docs/decisions/`.
- Add a concise entry to `docs/development/STATUS.md` when milestone status, blockers or the next work item change.

Do not document an aspiration as an implemented capability. Clearly label material as `Implemented`, `Proposed`, `Planned`, `Deprecated` or `Open` where the distinction matters.

### TiddlyWiki codebase documentation procedure

Use TiddlyWiki as the navigable codebase knowledge base. The source-controlled tiddler files live in `docs/wiki/tiddlers/`.

Create or update a tiddler when a logical module, subsystem, protocol, data model, important workflow, ADR or operational concept is added or materially changed. Prefer one focused tiddler per concept over one enormous page.

Each code/module tiddler should record, as applicable:

- Its exact repository path and package/module name.
- Its responsibility and what it explicitly does not own.
- Public entry points and important interfaces.
- Important dependencies and which direction dependencies flow.
- Data ownership and persistence boundaries.
- Invariants and security assumptions.
- Related protocol specifications and ADRs.
- Relevant tests and commands to run them.
- Current status and known limitations.

Tiddlers should use meaningful titles, useful tags and links to related tiddlers using TiddlyWiki links such as `[[Identity Model]]`. Keep tiddlers concise and interlinked. Do not copy entire Markdown specifications into tiddlers; link to the canonical spec and summarize the navigation-relevant context.

Use the TiddlyWeb-style `.tid` format for source-controlled tiddlers: field lines, a blank line, then the tiddler body. Keep Markdown specifications canonical. If a wiki page and a Markdown specification disagree, flag the discrepancy and correct the wiki mirror; do not silently change a normative specification through a tiddler edit.

See `docs/wiki/README.md` for the workflow and official format references.

## 8. Testing — required for every change

Test behavior, not just compilation. Every non-trivial function and every externally observable behavior must be covered by an appropriate test, directly or through a higher-level test. Do not add meaningless tests for trivial accessors solely to inflate coverage; ensure those paths are covered where they matter.

Use the appropriate levels:

- **Unit tests:** domain rules, validation, state transitions, serialization boundaries and error cases.
- **Storage integration tests:** migrations, constraints, transactions, persistence and restart behavior.
- **Network integration tests:** at least two independent local nodes, authentication, disconnect/reconnect, timeout and retry behavior.
- **Protocol conformance tests:** valid/invalid messages, version mismatch, malformed input, signatures, replay and duplicate delivery where applicable.
- **End-to-end tests:** important user journeys such as registration, joining a community, sending a message and retrieving missed messages.
- **Interoperability tests:** independently instantiated implementations or versions must interpret the same protocol fixtures consistently.

For bug fixes, add a regression test that fails before the fix when practical. Include boundary conditions and failure paths, not only the happy path. Tests must not depend on public internet services unless the test is explicitly an opt-in external integration test.

During prototype milestones, prioritize a tested end-to-end vertical slice and focused correctness/security failure cases. Reserve exhaustive reliability matrices, load/chaos testing, broad platform matrices and production recovery exercises for the roadmap's robustness phase, except where a current protocol contract or security risk requires them earlier.

Run relevant tests after changes, then run broader tests, formatting, linting and static checks when feasible. Report exact commands and results.

### Permission policy for tests and routine development

**Do not ask permission to run ordinary local tests, builds, formatters, linters, static analysis, local disposable test databases or local test servers. Run them.**

Ask first only when an action has a meaningful external, destructive, costly, privacy-sensitive or irreversible effect, for example:

- Touching production or real user data.
- Deleting or rewriting non-disposable data.
- Running a destructive migration against a shared or persistent environment.
- Deploying, publishing, sending real messages or contacting real users.
- Opening public network services or changing live network infrastructure.
- Spending money, creating paid services or consuming paid quotas.
- Accessing, exposing, transmitting or modifying secrets or credentials.
- Making an unresolved product, privacy, security or compatibility decision that belongs to the project owner.

Use disposable local environments by default. Never use real credentials in tests.

## 9. Database and data migration rules

- Keep schema migrations versioned and reviewable.
- Test migration from an empty database and from the previous supported schema.
- Use transactions where supported and define recovery behavior for multi-step changes.
- Do not silently drop, reinterpret or overwrite user data.
- Add indexes based on query paths and measured need; document important uniqueness and retention rules.
- Keep database-specific behavior behind storage adapters where practical.
- Define stable IDs and timestamps explicitly; do not rely on database row order as protocol order.
- Document data ownership, backup and export implications for every persistent data type.

## 10. Security and privacy rules

- Treat all network input, federation data, client data and imported content as untrusted.
- Apply authentication before attributing an action to an identity; apply authorization before permitting it.
- Avoid logging private keys, tokens, message contents, private metadata or sensitive identifiers.
- Minimize metadata collection and retention.
- Enforce transport allow/deny policies. A forbidden route must never be selected as a fallback.
- Do not assume Tor, I2P, relays or transport encryption automatically provide application-level anonymity or end-to-end encryption.
- Include abuse controls, rate limits and resource limits at protocol boundaries.
- Surface security limitations honestly; do not claim guarantees the implementation has not tested.

## 11. Dependencies and generated code

- Prefer maintained, established libraries for cryptography and networking.
- Pin or constrain dependency versions according to repository policy and record why a new dependency is needed.
- Do not edit generated files by hand if they can be regenerated; update the source and generation instructions.
- Keep build and test commands documented and reproducible.

## 12. Completion checklist

Before declaring a task complete, confirm:

- [ ] The implementation matches the current architecture and protocol contracts.
- [ ] Error handling and input validation are present.
- [ ] Relevant tests were added or updated and run.
- [ ] Formatting and relevant static checks were run.
- [ ] Documentation and TiddlyWiki tiddlers are synchronized.
- [ ] ADRs were added or updated for significant decisions.
- [ ] `docs/development/STATUS.md` reflects material progress or blockers.
- [ ] Known limitations and unrun tests are stated clearly.
- [ ] No destructive or external action was taken without the required approval.
