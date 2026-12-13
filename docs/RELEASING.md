---
owner: release_manager
baseline: n/a
reviewed_at: n/a
status: current
canonical: repo/docs/RELEASING.md
---

# Releasing NanoSec

One version for the whole repository. `v0.2.0` names one commit, and every image
built from that commit carries the tag `0.2.0`. A one-line fix in one service is a
new release number, not a re-tag of that service alone — the trade for never again
having nine version numbers to reconcile.

## 1 What is versioned

| Thing | Version | Changes when |
|---|---|---|
| Repository | `v0.x.y` (git tag) | any commit on `master` |
| Images (10) | the same `0.x.y` | built from that tag |
| `nanoprotocol` | none of its own | it is a package in this module |

There is no per-service version and no protocol tag any more. `versions.lock`
records which commit and which image digests one release means.

## 2 Images and tags

Images live in **Docker Hub, public, under `kobeyoung81`**
(`docker.io/kobeyoung81/<service>`), so a cluster needs no pull secret.

| Tag | Source | Mutable | Use |
|---|---|---|---|
| `0.2.0` | git tag `v0.2.0` | no | release anchor, rollback target |
| `dev-<short sha>` | every dev build | no | the dev environment, traceability |
| `latest` / `stable` | — | — | **not used** |

Every image is built from the repository root; the Dockerfile selects the service:

```sh
docker build -f <service>/Dockerfile -t kobeyoung81/<service>:<version> .
```

| compose service | Dockerfile | image | version variable |
|---|---|---|---|
| `admin-init`, `nanoadmin` | `nanoadmin/Dockerfile` | `kobeyoung81/nanoadmin` | `NANOADMIN_VERSION` |
| `bus-init`, `nanobus` | `nanobus/Dockerfile` | `kobeyoung81/nanobus` | `NANOBUS_VERSION` |
| `nanoauth` | `nanoauth/Dockerfile` | `kobeyoung81/nanoauth` | `NANOAUTH_VERSION` |
| `nanorunner` | `nanoprovisioner/Dockerfile` | `kobeyoung81/nanoprovisioner` | `NANOPROVISIONER_VERSION` |
| `nanoworkspace` | `nanoworkspace/Dockerfile` | `kobeyoung81/nanoworkspace` | `NANOWORKSPACE_VERSION` |
| `nanogateway` | `nanogateway/Dockerfile` | `kobeyoung81/nanogateway` | `NANOGATEWAY_VERSION` |
| `nanoportal` | `nanoportal/Dockerfile` | `kobeyoung81/nanoportal` | `NANOPORTAL_VERSION` |
| `nanoartifacts` | `nanoartifacts/Dockerfile` | `kobeyoung81/nanoartifacts` | `NANOARTIFACTS_VERSION` |
| `nanosec` | `nanoagent/Dockerfile` | `kobeyoung81/nanoagent` | `NANOAGENT_VERSION` |
| `nanobusiness` | `nanobusiness/Dockerfile` | `kobeyoung81/nanobusiness` | `NANOBUSINESS_VERSION` |

The two init containers share their service's image and version variable on
purpose: a released image is what reruns the migrations (see §6).

### 2.1 Base images

The toolchains are not installed by the service builds. Four images are built
once, tagged with their exact contents, and pushed to Docker Hub under
`kobeyoung81`:

| Image | Tag (example) | Built from | Contents |
|---|---|---|---|
| `base-go` | `1.27.4-alpine3.24-r3` | `docker/base/go.Dockerfile` | `golang:1.27.4-alpine3.24` + git, ca-certificates, tzdata; `GOPROXY`/`GOFLAGS`/`CGO_ENABLED` fixed |
| `base-runtime` | `alpine3.24.4-r3` | `docker/base/runtime.Dockerfile` | `alpine:3.24.4` + ca-certificates, tzdata |
| `base-node` | `26.13.1-alpine3.24-r3` | `docker/base/node.Dockerfile` | `node:26.13.1-alpine3.24` + npm registry set globally |
| `nanoagent-runtime` | `24.04-node26.13.1-go1.27.4-r3` | `nanoagent/runtime-base/Dockerfile` | Ubuntu 24.04 tool layer for agent containers: apt packages, nvm/Node, Go, officecli, md2pdf |

The version matrix lives in **`docker/base/versions.env`** (Go, Alpine, Node,
`BASE_REV`). The agent runtime carries its own versions in its Dockerfile
because it is a different kind of image (an application runtime, not a builder).

To bump a toolchain:

1. edit `docker/base/versions.env` (and the agent runtime Dockerfile's ARGs),
2. bump `BASE_REV` — a tag is a promise about the contents, never rebuild one,
3. run `Ops.BaseImages` with `PUSH=true` (or `scripts/base/build-base-images.sh --push`),
4. update the `FROM` lines in the service Dockerfiles to the new tag,
5. `preflight` fails any service that still pulls `golang:*`, `node:*`,
   `alpine:*` or `ubuntu:*` directly.

The images are pushed so a fresh machine does not rebuild them; the CI hits the
local copy first. A tag that already exists is never rebuilt in place.

### 2.2 Layer hygiene and the size baseline

Every install and its cleanup share one `RUN`. `preflight` checks it: an
`apt-get install` without `rm -rf /var/lib/apt/lists` in the same statement, or
an `apk add` without `--no-cache`, fails the release. The rules, in short:

* `apk add --no-cache`; `apt-get install --no-install-recommends`, then
  `apt-get clean` and remove `/var/lib/apt/lists`, `/var/cache/apt/archives`,
  `/usr/share/doc`, `/usr/share/man`, `/usr/share/info` — nothing at runtime
  reads them, and `man` is not installed;
* remove what the installer only needed while installing: `/tmp/*`,
  `$NVM_DIR/.cache`, `$NVM_DIR/.git`, `/root/.npm`,
  `/usr/local/go/{doc,test,api,misc}`;
* multi-stage: compilers, git clones and node_modules stay in the build stage;
* `--mount=type=cache` keeps the Go module cache, the Go build cache and the npm
  cache **outside** the image. They are build machinery, not image content.

Sizes are recorded here after each base image build (`Ops.BaseImages` prints
every layer). The budget is a ceiling, not a target:

| Image | Budget | Measured 2026-11-21 (`-r3`) |
|---|---|---|
| `base-go` | upstream `golang` + ≤ 15 MB | 256 MB (upstream 244 MB) |
| `base-runtime` | ≤ 12 MB | 8 MB |
| `base-node` | upstream `node` + ≤ 5 MB | 171 MB |
| `nanoagent-runtime` | no install layer above 450 MB; total ≤ 1.45 GB | 1131 MB |
| `nanoagent` (final) | does not grow: ≤ 1.25 GB | 1.19 GB |

The `nanoagent` figures are the point of the hygiene rules: the runtime used to be
1.56 GB and the service image 1.59 GB before the man pages, the nvm and npm
caches and `/usr/local/go/{doc,test,api,misc}` were dropped.

`docker builder prune` keeps cache mounts unless `--all` is passed. Use
`docker builder prune --keep-storage=20GB`; `--all` throws away the build cache
this project depends on and the next build falls back to minutes.

## 3 What the reproducibility gate checks, and why not the image digest

The original proposal compared image digests between a dev build and a rebuild from
the tag, and stopped the promotion when they differed. **That check cannot pass on
this toolchain**, and the measurement below is why.

Method: two contexts extracted from the same `git archive` of one commit, two
`docker build --no-cache` runs each, then compare the image ID and the artifact.

| Observation | Result |
|---|---|
| image ID, same commit, two builds (nanobus) | **different** every time |
| image ID, same directory, two `--no-cache` builds | **different** |
| image ID, trivial `FROM alpine` + `COPY` | identical |
| image ID, trivial `FROM alpine` + `RUN apk add …` | **different** |
| main binary's sha256, two independent builds | **identical** for all five measured services (`nanobus`, `nanoauth`, `nanogateway`, `nanoprovisioner`, `nanoagent`; `nanoagent`'s `md2pdf` and syntax files too) |
| frontend `dist/` manifests, two builds in different directories | **identical**, except `ui/dist/@mf-types.zip` |

Cause: reproducibility breaks in `RUN` layers that write to the filesystem (`apk
add`, `go mod download`): the layer carries file timestamps and packing order, and
this builder (Docker 28.2.2, buildx 0.24.0, BuildKit 0.22) has no
`--rewrite-timestamp`; the exporter option `-o type=docker,rewrite-timestamp=true` is
accepted but does not make the layers match. `COPY`-only layers are already stable.

So the gate compares **what the build produced**, not how the layers were packed:

- **Every service**: sha256 of the main binary inside the image
  (`/usr/local/bin/<svc>`, `/usr/local/bin/nanorunner`, `/app/nanoportal-server`).
  `nanoagent` additionally covers `/usr/local/bin/md2pdf` and the md2pdf syntax
  files, because those come from a pinned clone rather than from the repository.
- **The five services that ship a front end** (`nanoportal`, `nanoartifacts`,
  `nanoworkspace`, `nanoadmin`, `nanoauth`): also a sorted `sha256sum` manifest of
  the built `dist/` tree, **excluding `@mf-types.zip`** — it is a zip the Module
  Federation plugin writes with embedded timestamps, and everything it contains
  (the `.d.ts` files) is already in the manifest.

The image digest is still recorded in `versions.lock` for audit; it never blocks a
release.


## 4 Labels

Every image carries:

```
org.opencontainers.image.title      <service>
org.opencontainers.image.version    <tag, without the v>
org.opencontainers.image.revision   <the repository commit>
org.opencontainers.image.created    <SOURCE_DATE_EPOCH: the tagged commit's time>
org.opencontainers.image.source     https://github.com/kobeyoung81/nanosec/tree/master/<service>
org.opencontainers.image.licenses   AGPL-3.0-only
```

`created` is derived from the commit, never from the build clock, so two builds of
one tag describe the same moment.

## 5 `versions.lock`

Generated, never hand-written (`scripts/release/render-lock.sh`). JSON because both
Go and `jq` read it without a Jenkins plugin. **Before the first release the file
may be absent**: there is nothing to lock until a release tag exists. `render-lock.sh`
writes it and `build-release.sh` refuses to run without it.

```json
{
  "release": "v0.2.0",
  "repo": { "tag": "v0.2.0" },
  "protocol": { "path": "nanoprotocol", "version": "0.2.0" },
  "services": {
    "nanobus": {
      "version": "0.2.0",
      "image": "docker.io/kobeyoung81/nanobus:0.2.0",
      "image_digest": "sha256:…",
      "artifact_digest": "sha256:…"
    }
  }
}
```

`repo` deliberately carries **no commit**: a file cannot record the hash of the
commit that contains it. The tag is the anchor; `git rev-parse v0.2.0` recovers the
commit. `check-lock.sh` fails the release when HEAD is not the tag, when an image is
missing locally, or — with `--artifacts` — when a label or artifact digest differs.

## 6 Release flow

1. **Land the change on `master`**: `develop` is green, then a pull request from
   `develop` (protected branch, CI must pass).
2. **Build and push** `<version>` and `dev-<sha>` for all ten images from that
   commit. Jenkins builds them; nothing is built during the tag step.
3. **Write the lock**: `render-lock.sh vX.Y.Z` (it refuses if the tag exists or
   anything but `versions.lock` is uncommitted), commit it, then
   `check-lock.sh --pre-tag`.
4. **Tag**: `tag-release.sh vX.Y.Z`, then push the branch **and** the tag. A release
   whose lock lives only on a tag leaves `master` without the history of what
   shipped.
5. **Deploy**: `compose up -d --no-build`. Because a release tag is never reused,
   the init containers' image reference changes and they run again — **a reused tag
   is a release whose migrations never ran**. Verify both init containers exited 0.
6. **Agent images** are not compose configuration: `runner.agentImage` lives in the
   configuration store. Set it
   (`nanoadmin config set runner agentImage kobeyoung81/nanoagent:<version>`) and note
   that running agent containers keep their image until restarted or reprovisioned.
7. **Clean up**: keep the current release, the previous one, and the two most recent
   `dev-<sha>` tags. The retention window is the rollback window.

## 7 Branches

`develop` is the integration branch and drives the dev deployment; it is not
protected, so a merged pull request or a direct push both work. `master` is
protected and only takes pull requests from `develop`; every commit on it is a
candidate release.

`release/0.x` is created **when a released minor needs a patch**, at that minor's
last tag. It takes cherry-picked fixes only, and every fix that lands there must also
land on `develop`, otherwise the next minor silently reverts it. Tags are made on the
release branch.

Feature branches stay short-lived: `task/<id>` or `feat/xxx`, off `develop`.

## 8 Rollback

Redeploy the previous release tag's lock; only the services whose digest differs are
recreated. Migrations must stay compatible with the previous release (N-1): a
rollback that only changes code must not need a schema rollback, so destructive
changes are split into "add" and "remove one release later".

## 9 What is in place

- `/healthz` reports `{"status":"ok","version":…}` on every service; dev and staging
  both answer with the tag they run.
- Compose takes `${SERVICE_VERSION}` per image (default `nanosec` for local work)
  and passes `VERSION`/`COMMIT`/`BUILD_DATE` as build args; the k8s and swarm
  manifests carry `${SERVICE_VERSION}` tokens and are rendered from a lock.
- `scripts/release/`: `preflight.sh`, `tag-release.sh`, `render-lock.sh`,
  `check-lock.sh`, `artifact-digest.sh`, `render-manifests.sh`.
- CI builds and tests the one module on every push; the Jenkins dev job builds the
  ten images from `develop` and deploys them.

Removed with the monorepo: `bump-protocol.sh`, `drill-protocol-bump.sh`,
`changed-modules.sh`, and the per-service tag modes of `tag-release.sh`.

## 10 The commands

```sh
# 1. nothing may be dirty, off-branch or missing an identity
scripts/release/preflight.sh

# 2. images for this commit (Jenkins does this; by hand it is one loop)
for s in nanoagent nanoadmin nanoartifacts nanoauth nanobus nanobusiness \
         nanogateway nanoportal nanoprovisioner nanoworkspace; do
  docker build -f $s/Dockerfile -t kobeyoung81/$s:0.2.0 .
done

# 3. write the lock and commit it; the tag must point at the commit that has it
scripts/release/render-lock.sh v0.2.0
git add versions.lock && git commit -m "release: v0.2.0"
scripts/release/check-lock.sh --pre-tag

# 4. tag and push branch + tag
scripts/release/tag-release.sh v0.2.0
git push origin master v0.2.0

# 5. render the cluster manifests from the lock
scripts/release/render-manifests.sh /tmp/nanosec-manifests

# 6. afterwards, from a tag checkout (this is what Stg.NanoSec runs)
scripts/release/check-lock.sh --artifacts
```

Local builds keep the `nanosec` tag: `${SERVICE_VERSION:-nanosec}` is the compose
default, so the image tag and the `version` label agree locally without anyone
having to invent a release number.
