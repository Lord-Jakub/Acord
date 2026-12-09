# ADR-006: Go Desktop Client and Self-Hostable Web Client

- **Status:** Accepted
- **Date:** 2026-12-08
- **Owners:** Project owner
- **Related:** [Milestone 3 plan](../development/MILESTONE-3-PLAN.md), [ADR-003](ADR-003-prototype-first-roadmap.md), [user identity v1](../protocols/user-identity-v1.md)

## Context

Milestone 3 needs usable Linux desktop and web clients for the single-server prototype. The desktop app must be standalone and communicate directly with Acord servers selected by the user. The project must not require a central Acord login, directory, relay, application proxy or telemetry service. The web client should share its frontend with desktop and remain self-hostable.

The home server is not a trusted source for executable client code: an operator able to replace browser JavaScript could change how the client handles user identity keys. A web client necessarily executes code from its hosting origin; desktop users need locally installed client code that is independent of home-server-hosted UI.

The project owner wants the app's visual design to draw heavily on Discord's familiar navigation and conversation layout while remaining an Acord product with its own identity and assets.

## Decision drivers

- Keep the server and desktop host/integration in Go.
- Produce a standalone desktop client for Linux first.
- Reuse one frontend in desktop and web builds.
- Let anyone host the static web client and provide an official owner-operated web client.
- Send all account and message API traffic directly to the user-selected Acord server.
- Keep identity keys local and do not load executable client assets from home servers.
- Use a familiar, Discord-inspired communication layout without copying Discord branding or artwork.

## Alternatives considered

### Wails v3 with a shared Svelte/TypeScript/Vite frontend

Advantages:
- Go desktop host and bindings with locally bundled static frontend assets.
- The same frontend can be embedded in the desktop app and compiled as a static web client.
- Fits the Go project while preserving a conventional web UI.

Disadvantages:
- Adds a JavaScript/TypeScript frontend and operating-system WebView prerequisites.
- Wails v3 is a recent major release; pin and validate a stable version.

### Fyne with Go UI

Advantages:
- Go-native UI and desktop implementation; Fyne also documents browser delivery.
- Avoids a separate TypeScript UI implementation.

Disadvantages:
- Uses Fyne's widget/UI model rather than a conventional HTML frontend.
- Requires evaluating whether one Fyne UI is the right fit for both desktop and web.

### Tauri with a web frontend

Advantages:
- Bundles a web frontend into a desktop app and supports static frontend builds.

Disadvantages:
- Adds Rust for the desktop shell, which is not the selected project direction.

## Decision

- Use Wails v3 for the standalone Linux desktop client, with Go as the desktop host and integration language.
- Use a shared Svelte/TypeScript/Vite frontend. Build the same frontend into the Wails desktop app and as a static web client.
- Bundle desktop frontend assets locally. The desktop application MUST NOT fetch HTML, scripts or executable app assets from the user's home server or an official central host at runtime.
- Anyone MAY host the static web client. The project owner will also provide the official web client. A web host serves static application files only; client API and WebSocket traffic go directly to the Acord server selected by the user.
- Web users trust the origin serving the web client code. The desktop client is the option for users who want to run locally installed client code and communicate only with Acord servers directly.
- Do not add a mandatory central login, discovery service, application proxy, telemetry service or push service to the client runtime.
- Linux is the initial desktop target. Mobile is outside Milestone 3.
- Design the interface around a Discord-inspired server/community rail, channel list, message timeline and composer, using original Acord branding and assets.

## Rationale

Wails keeps the desktop host in Go and allows the frontend to be reused in a browser build. Local asset bundling lets the desktop client launch without a central service or a home-server-provided UI. Static web distribution supports an official host and independent hosts without making any one static host authoritative for account data or message traffic.

## Consequences

### Positive
- One frontend supports desktop and web clients.
- Desktop launch and identity operations do not require the official web host.
- Users can choose and operate their own Acord servers; the official web client does not proxy application traffic.
- The familiar multi-column chat layout lowers the learning curve while leaving room for Acord-specific behavior.

### Negative / trade-offs
- Web users must trust the origin serving the client code.
- Wails adds platform WebView dependencies and a Go/frontend bridge.
- The web client and desktop bundle need separate packaging and storage adapters.

### Security and privacy
- Keep desktop bridge capabilities minimal and scoped to the locally bundled app.
- Do not execute client UI served by a home server in the desktop app.
- The web-client hosting origin can change code that handles local keys; state this trust boundary in web-client documentation.
- Both clients authenticate directly to selected Acord servers over HTTPS/WSS remotely; the signed server challenge is identity proof, not transport encryption.

### Operations and maintenance
- Pin a stable Wails v3 release and validate the Linux build with a feasibility spike. Do not use nightly versions for the prototype release.
- The official web client is static distribution, not an account or message service. It must not be required for desktop launch or server-to-server operation.
- Document how to self-host a compatible web build and how to verify its version/provenance.

## Compatibility and migration

This decision does not change server identity v1, user identity v1 or existing peer protocols. The client/server API, community/messaging, avatar, local vault/cache, SQLite extension and deployment contracts are documented as proposed versioned specifications for Milestone 3. Implementation must preserve them or update the specs first.

## Validation

- Build and run Wails v3 on Linux with locally embedded frontend assets.
- Verify desktop startup and client API traffic work with the official web host unavailable.
- Build the frontend as static files and self-host it from a different origin; verify its API/WebSocket traffic goes directly to the configured Acord server.
- Verify Go identity behavior in desktop and the chosen web runtime against the existing identity v1 vectors.
- Verify the desktop app does not load remote executable UI content.

## Follow-up work

- [ ] Run the Linux Wails feasibility spike and record the pinned version and system dependencies.
- [x] Write the client/server origin and authentication policy into the client/server API specification.
- [x] Document official and self-hosted web-client trust/provenance behavior.
