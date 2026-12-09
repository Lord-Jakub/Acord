# Proposed Repository and Project Structure

**Status:** Go server/network foundation plus Milestone 2 identity and SQLite adapters implemented; Milestone 3 client and API boundaries are specified and planned.
**Goal:** Keep the working prototype modular without turning it into a distributed microservice system.

The tree below combines implemented packages with planned boundaries. Go/libp2p, SQLite and the Wails v3/shared Svelte client are selected in ADR-001/ADR-005/ADR-006.

```text
acord/
├── AGENTS.md
├── README.md
├── ROADMAP.md
├── go.mod                         # github.com/Lord-Jakub/Acord
├── go.sum
├── cmd/
│   └── acord-server/
│       └── main.go                # executable wiring only
├── internal/
│   ├── app/                       # use-case orchestration / dependency wiring
│   ├── domain/
│   │   ├── identity/              # identity rules and value types
│   │   ├── account/               # local account and profile
│   │   ├── community/             # community and channel model
│   │   ├── membership/            # membership and admission model
│   │   ├── authorization/         # roles, permissions and moderation rules
│   │   ├── messaging/             # community messages and message events
│   │   ├── inbox/                 # recipient inbox and envelopes
│   │   └── notification/          # persistent notification model
│   ├── ports/                     # interfaces required by application logic
│   │   ├── repositories/
│   │   ├── network/
│   │   ├── clock/
│   │   └── keyprovider/
│   ├── services/                  # application use cases, grouped by domain
│   ├── protocols/                 # versioned protocol handlers and schemas
│   │   ├── common/
│   │   ├── handshake/
│   │   ├── identity/
│   │   ├── federation/
│   │   ├── membership/
│   │   ├── community/
│   │   ├── messaging/
│   │   ├── inbox/
│   │   └── notification/
│   └── adapters/
│       ├── storage/
│       │   └── sqlite/            # implemented user-account schema v1
│       ├── network/
│       │   └── libp2p/            # selected; introduce with Milestone 1 prototype
│       ├── transport/             # client-facing HTTP/WebSocket/etc.
│       └── filesystem/
├── client/
│   ├── frontend/                  # planned shared Svelte/TypeScript/Vite app
│   ├── web/                       # planned static browser build and IndexedDB adapter
│   └── desktop/                   # planned Wails v3 host and local storage adapter
├── migrations/
│   └── README.md
├── tests/
│   ├── integration/
│   ├── protocol/
│   ├── interoperability/
│   └── e2e/
├── docs/
│   ├── architecture/
│   │   ├── server-process-v1.md
│   │   └── server-keystore-v1.md
│   ├── protocols/
│   ├── decisions/
│   ├── development/
│   └── wiki/
│       └── tiddlers/
└── scripts/
```

## Package dependency direction

Prefer this direction:

```text
cmd / composition root
        |
        v
application services  ---> domain
        |                    ^
        v                    |
ports / interfaces ----------+
        ^
        |
adapters (database, network, transport, filesystem)
```

The domain must not import database drivers, libp2p packages, HTTP frameworks or client UI packages. Adapters implement interfaces required by the application layer. The composition root wires concrete implementations together.

Protocol packages translate and validate external protocol messages, then call application use cases. Domain packages should not depend on wire serialization types.

## Practical rules

- Start with one server executable and a modular monolith.
- Do not create a package for every struct or trivial helper.
- Keep packages cohesive around stable responsibilities.
- Avoid cycles between domain packages. Move shared value types into a small, well-named package only when they genuinely belong to multiple domains.
- Keep `main.go` limited to configuration, dependency construction, lifecycle and error reporting.
- Keep protocol versions explicit in package paths or generated schema locations.
- Keep database migrations outside domain packages.
- Keep generated protocol code separate from handwritten validation and application logic.
- Keep client UI models separate from server domain entities.
- Add a package README or a TiddlyWiki module entry when a package has non-obvious contracts or invariants.

## Client architecture note

ADR-006 selects Wails v3 with a shared Svelte/TypeScript/Vite frontend. The frontend is built as embedded desktop assets and as a self-hostable static web app. Both connect directly to user-selected servers. Linux is first; mobile is deferred. Discord-inspired navigation is a visual direction, with original Acord branding and assets. Run the Wails/WebAssembly feasibility spike before full client implementation.

## Initial implementation subset

Do not create all directories and packages immediately. Create them as the roadmap reaches them. The current server contains process/configuration/lifecycle, libp2p handshake, peer-state storage, server identity, user identity/account service, SQLite user storage and focused tests. Add future packages only as their roadmap work begins.
