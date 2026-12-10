# Contributing to NanoSec

Thanks for wanting to help. This document covers the setup that actually works
for this repository, the conventions the code follows, and what a pull request has
to contain.

## Setup

Prerequisites: Go 1.26 (the module declares 1.26.0), Git with SSH access to
GitHub, and optionally Docker with Compose v2 for the containerized stack.

```bash
git clone git@github.com:kobeyoung81/nanosec.git
cd nanosec
./scripts/install-hooks.sh
```

The hook builds and vets the module before each commit. There is one module, so a
change that passes here is a change the image build will also accept.

## Building and testing

Everything builds from the repository root — there is one module:

```bash
go build ./...
go vet ./...
go test ./...
```

A single service still builds alone (`go build ./nanoauth/...`), because it is a
package of that module rather than a module of its own.

Tests that need a live MongoDB skip themselves unless `NANOSEC_BUS_DATABASE_URI`
(or the module's own `*_MONGO_URI`) points at one. Running them against a real
database is strongly recommended before a pull request that touches a store.

Format with `gofmt -l .` (the answer should be no files) — the CI does not enforce
formatting, the pre-commit hook does.

## Branches and commits

- Branch from `develop`: `feat/xxx`, `fix/xxx`, `docs/xxx`, `chore/xxx`. `master`
  is the released line and takes pull requests from `develop` only. The full model
  — release branches, rc tags, auto-merge and who may merge — is in
  [`docs/GIT-WORKFLOW.md`](./docs/GIT-WORKFLOW.md).
- Commits follow Conventional Commits with a scope that is the module or area:
  `feat(workspace): own the git panel`, `fix(nanobus): clamp the SSE resume point`,
  `docs: describe the account page`.
- Keep the subject line under 72 characters; put the reasoning in the body.
- One concern per commit. A protocol bump is its own commit.

## The rules the code is built on

1. **One collection, one writer.** A collection belongs to exactly one service;
   every other service reads it over that service's HTTP API. Do not open a second
   connection into somebody else's prefix.
2. **The bus carries messages.** Queues, the event stream, tunnel forwarding. New
   features do not add state to the bus process.
3. **Configuration lives in the admin module**, not in environment variables.
   Environment variables are connection-level only (URIs, the shared token,
   listen addresses).
4. **Never compare marshalled documents byte-for-byte** in a test. Go map order is
   not stable across encodes; compare field by field.

## Changing the protocol

`nanoprotocol` is a package inside this module. Change it and its consumers in the
same commit — there is no tag to bump, no `go.mod` to update, and no push order to
respect.

## Pull requests

A pull request should say:

- what changed and why;
- how you verified it — commands and their output, not "tested locally";
- whether it touches `nanoprotocol` or a collection's shape or index.

The template in `.github/PULL_REQUEST_TEMPLATE.md` asks for exactly that. Behaviour
changes need a test that fails without the change; a test that never fails proves
nothing.

## Documentation

- Behaviour change → update the README of the module you touched.
- Shape change (a collection, a prefix, a port) → update `docs/ARCHITECTURE.md` §1.4
  and the owning service's manifest.
- A new design worth discussing → add it under `docs/` and link it from
  `docs/README.md`.

## Security

Do not open a public issue for a vulnerability. See [`SECURITY.md`](./SECURITY.md).
