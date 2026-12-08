# TiddlyWiki Documentation Workflow

**Purpose:** Keep a navigable, interconnected knowledge base about the Acord codebase, architecture, protocols and decisions.

## 1. What TiddlyWiki is used for

TiddlyWiki is the project's browsable knowledge layer. It organizes information into small, reusable, linked units called *tiddlers*. Use it to navigate from a subsystem to its source packages, important interfaces, invariants, tests, protocols and ADRs.

TiddlyWiki is **not** an Acord runtime protocol, identity provider, database or substitute for tests.

## 2. Source-of-truth rule

- Markdown architecture documents and protocol specifications in this repository are canonical and reviewable.
- Source code and tests define implemented behavior.
- TiddlyWiki tiddlers provide a navigable map and concise explanations of the codebase.
- An ADR records a significant accepted architectural choice.

A tiddler must not independently redefine a protocol. If a tiddler and a canonical Markdown specification disagree, check the implementation and accepted ADR, then correct the outdated documentation layer. Do not silently change a protocol contract via a wiki edit.

## 3. Repository layout

```text
docs/wiki/
├── README.md
└── tiddlers/
    ├── Acord-Project-Overview.tid
    ├── Acord-Architecture.tid
    ├── Acord-Protocol-Map.tid
    └── Acord-Glossary.tid
```

Keep tiddlers as normal text files in source control. The `.tid` files use the TiddlyWeb-style format: field lines, a blank line, then the tiddler body. TiddlyWiki's Node.js edition supports individual tiddler text files in this style. A tiddler may be imported into a wiki or placed in its `tiddlers/` directory.

Official references:

- Introduction to tiddlers and links: https://tiddlywiki.com/prerelease/editions/introduction/
- Tiddler file formats: https://tiddlywiki.com/static/TiddlerFiles.html
- Importing tiddlers: https://tiddlywiki.com/static/Importing%20Tiddlers.html

## 4. Tiddler conventions

Use one tiddler for one coherent concept. Typical tiddlers include:

- Project overview and architectural boundaries.
- A subsystem or Go package.
- An important domain model or persistent data type.
- A protocol and its state machine.
- A major request/delivery workflow.
- An ADR and why the decision exists.
- A test suite or development workflow.

Recommended fields:

```text
title: <Stable human-readable title>
tags: Acord Architecture <Subsystem>
type: text/vnd.tiddlywiki

Tiddler body starts here.
```

Use stable, descriptive titles. Link related concepts with `[[Tiddler Title]]`. Use tags consistently; avoid creating near-duplicate tags for the same concept.

## 5. Code/module tiddler template

```text
title: Module — <package name>
tags: Acord Code Module <Subsystem>
type: text/vnd.tiddlywiki

!! Status
Implemented | Planned | Proposed | Deprecated

!! Responsibility
What this module owns and what it does not own.

!! Source
`internal/path/to/package`

!! Public entry points
Important functions, interfaces or commands.

!! Dependencies
What this package imports and what imports it.

!! Data and invariants
Persistent data ownership, consistency rules and security assumptions.

!! Protocols and decisions
Links to canonical Markdown documents and related tiddlers.

!! Tests
Test packages and commands.

!! Limitations
Known gaps and follow-up work.
```

Do not leave template placeholders in a published tiddler. Include only relevant sections.

## 6. Required update procedure

When adding or materially changing a subsystem:

1. Update code and tests.
2. Update the canonical Markdown architecture/protocol document.
3. Create or update the subsystem/module tiddler with exact repository paths and entry points.
4. Link the module tiddler to the relevant protocol, ADR, domain model and test tiddlers.
5. Verify the tiddler titles used in `[[links]]` exist.
6. Update `docs/development/STATUS.md` when milestone progress or blockers materially change.

When renaming a package or protocol, update all references and links. Do not leave stale paths or dead links.

## 7. Keep the wiki useful

- Prefer short, linked tiddlers rather than a single giant narrative.
- Describe actual code, not only intended future behavior.
- Mark status explicitly and distinguish planned from implemented.
- Include exact package paths and test commands.
- Explain boundaries and invariants, not every line of code.
- Avoid copying full Markdown specs into the wiki.
- Do not put credentials, private keys, tokens or real user data in tiddlers.

## 8. Validation

At minimum, check that `.tid` files have a title, field/body separator and unique title. Check that internal links resolve. If a buildable TiddlyWiki instance is added later, add its build/import validation to CI and document the exact command.

## 9. Previewing the source tiddlers locally

Install Node.js, then install the TiddlyWiki command-line package with `npm install --global tiddlywiki`. Create a separate local wiki and copy the repository's source tiddlers into it:

```sh
tiddlywiki /tmp/acord-wiki --init server
cp docs/wiki/tiddlers/*.tid /tmp/acord-wiki/tiddlers/
tiddlywiki /tmp/acord-wiki --listen
```

Open `http://127.0.0.1:8080/`. The default listener is local-only. This preview is a copy: edits made in the running wiki are saved to `/tmp/acord-wiki`, not back to the repository. Copy changed `.tid` files back deliberately if you want to keep them in source control. The official Node.js instructions describe the [listen command](https://tiddlywiki.com/static/ListenCommand.html) and [server behavior](https://tiddlywiki.com/static/WebServer.html).
