# Milestone 4 Local Federation Runbook

This runbook exercises the networked prototype with disposable local data and no public services. It starts independent Acord server processes with temporary identities and databases, then drives their HTTP APIs as a client would.

## Requirements

- Go version from `go.mod`.
- Node.js and npm for the frontend checks.
- Linux, because the server process test uses Unix process signals and local TCP sockets.

## Run the process journey

From the repository root:

```sh
GOCACHE=/tmp/acord-go-cache go test ./cmd/acord-server -run TestThreeIndependentServerProcessesExchangeAndPersistDescriptors -count=1 -v
```

The test creates four independent server processes in a temporary directory. A is the user's home server; B hosts the community; C discovers A transitively through B; D is denied by A's server-ID policy. It verifies:

1. C receives and persists signed descriptors for A and B through bounded peer exchange, and A observes C's authenticated connection.
2. A user registers and logs in at A, then proves the same root identity to B and joins B's community.
3. The user sends a message at B. B returns it from history, while A's community history does not contain its body.
4. B restarts with its existing database. The user rejoins with a fresh scoped session and retrieves the message written before restart.
5. D learns descriptors but its denied route does not establish a connection to A.
6. C restarts and retains its learned descriptor cache.

Every process, database, key and listening port belongs to the test's temporary directory or local loopback. The test stops its server processes before returning.

## Check the full implementation

```sh
GOCACHE=/tmp/acord-go-cache make check
git diff --check
```

The frontend is checked and built separately:

```sh
cd client/desktop/frontend
npm run check
npm run build
```

`npm run build` also compiles the identity bridge to WebAssembly. A manual browser or Wails interaction is still useful for reviewing the presentation and live event recovery; the process test above verifies the server-side join, message, persistence and route-policy journey.
