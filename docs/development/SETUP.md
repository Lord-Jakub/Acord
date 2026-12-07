# Development Setup

## Requirements

- Go 1.26 or newer.
- GNU Make.
- Git.

The current scaffold has no third-party Go dependencies. The libp2p adapter and pinned dependency are introduced in Milestone 1 alongside its local two-node prototype.

## Commands

From the repository root:

```sh
make check       # formatting check, tests, go vet and build
make fmt         # format Go source files
make run         # run the current scaffold status command
```

CI runs `make check` for pushes and pull requests. TiddlyWiki source validation and documentation link checking are not yet automated.

## Initial environment scope

This is the engineering foundation only. It does not start a network listener or claim to be an operational server. Database, client, configuration, logging and server lifecycle setup belong to subsequent milestones.
