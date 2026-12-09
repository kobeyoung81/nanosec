## What this changes

<!-- One paragraph. Say why, not only what. -->

## How it was verified

<!-- Commands you ran and what they printed. A test that never fails proves nothing. -->

- [ ] the module builds: `go build ./... && go vet ./...`
- [ ] tests pass: `go test ./...`
- [ ] added or updated a test that fails without this change (behaviour changes only)
- [ ] ran `./scripts/install-hooks.sh` so the pre-commit build check is in place

## Does it touch a contract or a collection?

- [ ] `nanoprotocol` changed — the package and every consumer are updated in this PR
      (it is one module now; there is no tag to bump)
- [ ] a collection's shape, name or index changed — the owning service declares the
      index in its own manifest, and `docs/ARCHITECTURE.md` §1.4 is updated
- [ ] neither

## Checklist

- [ ] branch is `feat/xxx` or `fix/xxx`, rebased on `develop`
- [ ] no secrets, tokens or customer data in the diff
- [ ] documentation updated where behaviour changed (README, `docs/`, or the
      service's own README)
