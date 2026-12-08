# ADR-005: SQLite for prototype persistence

- **Status:** Accepted
- **Date:** 2026-12-08
- **Decision owners:** Project owner

## Context

Milestone 2 needs durable storage for local user identities and profiles. The accepted product sequence prioritizes a working prototype and avoids premature operational infrastructure.

## Decision

- Use SQLite as the initial server database for the Acord prototype.
- Use `modernc.org/sqlite` v1.64.0 as the Go `database/sql` driver. Its [upstream project](https://github.com/modernc-org/sqlite) documents a CGo-free driver; this avoids requiring CGO for the exercised Linux prototype and leaves future cross-compilation options open. Its dependency graph is larger than a thin CGO binding, so keep it isolated inside the SQLite adapter and review its transitive licenses and security updates. The driver is BSD-3-Clause and includes SQLite (public domain) plus third-party components with their own notices.
- Store the database as a server-owned local file. The initial deployment profile is one Acord server process using one database file.
- Use versioned, deterministic migrations. Keep SQL driver details behind storage adapters and keep database-specific types out of domain and protocol packages.
- Do not add a remote database service or database portability layer until a concrete deployment requirement justifies it.
- Revisit PostgreSQL support during the robustness phase if measured concurrency or operator requirements need it; any addition must preserve the documented data model and migration path.

## Consequences

- Local setup remains simple and requires no separate database service.
- Backup/restore must include the SQLite database and use SQLite-safe snapshot or backup behavior; copying a live database file without accounting for its journal/WAL state is not a supported backup procedure.
- Storage behavior, migrations, constraints and restart persistence still require integration tests. SQLite is the chosen prototype engine, not a claim that every future deployment profile is covered.

## Alternatives considered

- PostgreSQL as the first required deployment was deferred because the first target is a locally runnable prototype.
- Supporting both SQLite and PostgreSQL from the first migration was rejected as premature duplication before a second deployment profile exists.
