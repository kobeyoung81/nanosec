# nanoworkspace

The agent's workspace on screen: the file browser, the previews, the git panel and
the chat workbench.

It is one of the eight first-class services. It owns the **conversation domain** —
channels, their topics and the ledger of messages — plus the goal records, and for
everything else it verifies the caller, asks the portal who owns the agent, and
forwards the request through the container's tunnel.

## What it is

- **A file browser.** List, read, write, rename, copy, delete and make directories —
  in the agent's own volume, not in a database.
- **Previews.** Markdown, HTML in a sandboxed frame, images, text, and the records
  that come out of an agent's turn.
- **A git panel.** Status, diff, branches and file history, read through the same
  tunnel.
- **The chat workbench.** The conversation surface itself, contributed to the console
  as a panel, with the agent list beside it.
- **The conversation domain.** Channels with members, their topics, and the
  append-only message ledger. The bus carries a message to the agent containers;
  it does not keep the conversation.
- **Private work threads.** Each turn an agent is given a thread of its own, anchored
  to the message that started it, where its thoughts and tool calls go. The topic
  keeps the answer only, which is what makes a channel quiet to read.

## Where it sits

| | |
|---|---|
| Collections | `workspace_conv_channels`, `workspace_conv_members`, `workspace_conv_threads`, `workspace_conv_messages`, `workspace_cron_tasks` |
| Port | `8080` in the network, reached through the console's nginx at `/api/user/v1/*` and `/api/v1/workspace/*` |
| Upstream | the browser, through the console |
| Downstream | `nanoprovisioner` — tunnels terminate there; `nanobus` is the fallback while a container still dials it |
| Reads from | `nanoportal` (who owns this agent), `nanoauth` (the caller's token) |

## Scheduled tasks

Scheduled tasks are platform objects in `workspace_cron_tasks`, not files in the
agent container. The service's 1s dispatcher finds enabled tasks whose
`state.next_run_at_ms` is due, advances the trigger point with a conditional
update (only the winner of that advance posts, so a trigger point fires once even
with several replicas) and posts one inbound message (`source: cron`) to the task's
own conversation (`channel:chat_id`).

- Browser routes `/api/v1/workspace/cron/tasks` (alias `/api/user/v1/cron/tasks`)
  serve the account's tasks; `/internal/v1/cron/tasks` is the self-scope agent
  surface (`cron` capability) and `/internal/v1/cron/admin/tasks` the account-wide
  `cron_admin` surface; the internal routes reject anything that is not an internal
  token context.
- `nanoworkspace cron import --backup-dir <dir> [--dry-run] [--user <id>]` migrates
  the old per-agent `agent/cron.json` files (idempotent, deterministic ids) and
  leaves the old files untouched.
- `nanoworkspace goals purge --backup <dir> [--dry-run]` backs up and clears the
  retired `workspace_goals` rows and the topics' `task_ref`.

## Reading a channel

The pane opens with one read, not a fan-out:

- `GET /conv/threads/{id}` returns the newest page (`limit`, default 50, max 100)
  together with `channel`, `members` and `latest_seq`. `after_seq` returns only
  newer rows and no roster; `before_seq` pages backwards for "load earlier".
- `GET /conv/channels?expand=members,topic` answers the sidebar in one request
  instead of one per channel.
- The browser paints a cached snapshot of a topic it has already opened, then
  polls `after_seq` every 3 seconds **only while the pane and the page are
  visible**, merges by id, and keeps the last 10 topics warm.

The pane mounts as soon as the route's `?thread=` changes: the query reaches the
plugin's tree through a context, so it renders on the navigation instead of
waiting for an unrelated poll.

## Topics, unread, and archive

- A channel holds topics. The header's **topics** drawer lists them (switch, create,
  close); closing is the only lifecycle — a closed topic answers `409` to a post
  and the pane drops its composer. A channel itself can be archived, which hides
  it from the list without deleting its rows.
- Read positions live in `workspace_conv_reads` (`user_id, topic_id,
  last_read_seq`), so the unread dot is the same on every device. A channel is
  unread when **any** of its topics is newer than the reader's mark for that
  topic; posting marks your own message read.
- Every poll answers an authoritative `pending` map (message → agents still
  replying). A completion changes the anchor row in place and a silent turn adds
  no row at all, so an incremental read of new rows alone could never clear the
  placeholder.

## Private threads: capacity and retention

Private threads are a reading projection; the agent's session already keeps the
full transcript. They are therefore bounded in three ways, configured in
nanoadmin's `workspace` component:

| Key | Default | Meaning |
|---|---|---|
| `conv.pendingMinutes` | 15 | give up on a turn after this long without a new process row |
| `conv.toolResultDays` | 7 | delete `tool_result` rows older than this |
| `conv.privateThreadDays` | 30 | delete a closed private thread and its rows |
| `conv.sweepIntervalSeconds` | 60 | how often the sweeper runs |
| `conv.toolResultMaxBytes` | 16384 | truncate one `tool_result` at write time |

A topic's `post`/`system` rows are never touched by the sweeper.

## Turns that stop making progress

`pending_agents` on a message is the "replying" marker. A turn ends by clearing
it, which never happens if the agent container dies. The module therefore runs a
sweeper every minute (`store.RunConvSweeper`):

- A (message, agent) pair is stale only when the message is older than 15 minutes
  **and** the agent's private thread for that anchor is closed or has had no new
  row in that window. A long goal round keeps writing process rows, so it is not
  mistaken for a dead one.
- A stale pair is pulled from the row, its private thread is closed, and — once
  every agent on the message is stale — one `kind=system` row says the turn did
  not finish.
- `nanoworkspace conv sweep [--older-than 15m] [--dry-run]` runs the same pass by
  hand; the dry run reports what would change and writes nothing.

## Quick start

```bash
go build ./cmd/nanoworkspace
NANOSEC_PORTAL_URL="http://localhost:14403" \
NANOSEC_PROVISIONER_URL="http://localhost:14404" \
NANOAUTH_JWKS_URL="http://localhost:14401/auth/v1/.well-known/jwks" \
NANOSEC_BUS_INTERNAL_TOKEN="…" \
  ./nanoworkspace
```

Nothing else is needed: there is no database to point at, and the front end is built
into the image.

## Configuration

| Variable | Meaning |
|---|---|
| `NANOSEC_WORKSPACE_ADDR` | Listen address, default `:8080` |
| `NANOAUTH_JWKS_URL` | Key set for validating the caller's token |
| `NANOSEC_PORTAL_URL` | Where an agent's owner is resolved |
| `NANOSEC_PROVISIONER_URL` | Where tunnels terminate (first choice) |
| `NANOSEC_BUS_URL` | Tunnel fallback for containers not yet on the new image |
| `NANOSEC_BUS_INTERNAL_TOKEN` | Shared secret for every internal surface |
| `NANOSEC_WORKSPACE_MONGO_URI` | The database this module writes (required) |
| `NANOSEC_WORKSPACE_UI_DIR` | Built front end to serve under the console's plugin path |

## API

| Surface | What it does |
|---|---|
| `GET` / `POST /conv/channels` | List or create a channel |
| `GET /conv/channels/{id}` | One channel with its members and topics |
| `POST /conv/channels/{id}/threads` | Open a topic |
| `GET /conv/threads/{id}` | One topic or private thread, with its messages |
| `POST /conv/threads/{id}/messages` | Append a human message and deliver it |
| `PUT` / `DELETE /conv/threads/{id}/members/{agentID}/pause` | Pause or resume one member |
| `POST /internal/v1/conv/process`, `/complete` | The agent's turn: process rows, then the answer |
| `GET …/files/{agentID}` | Directory listing |
| `GET` / `PUT` / `DELETE …/files/{agentID}/content` | Read, write, remove a file |
| `POST …/files/{agentID}/mkdir`, `/rename`, `/copy` | File operations |
| `GET /healthz` | Liveness |

Two mounts serve the same handlers: `/api/user/v1/*` (the historical console prefix)
and `/api/v1/workspace/*` (the module prefix). Inside the container the hypervisor
answers them under `/api/v1`.

## Design decisions

- **The conversation belongs to this module (2026-12).** Groups used to live in the
  bus (`bus_threads`); they were moved here in one cut, keeping thread and message
  ids, and the bus now keeps only the pipe. The prefix rule holds: this service
  writes `workspace_conv_*` and nothing else's collections.
- **Names are snapshots.** A member's or an author's display name is written onto the
  row; reading a channel never asks the portal for it.
- **No streaming on the new track.** A topic receives one finished message per turn;
  thoughts and tool calls live in the private thread, so a reader is never shown
  half a sentence and a reload is never needed to settle one.
- **One open private thread per anchor.** Its id is deterministic
  (`priv:<topic>:<agent>:<anchor>`), so even a redelivered message cannot open a
  second workspace for the same turn.
- **The brake is per member.** A paused member is not delivered to and nothing is
  replayed on resume; there is no topic-wide mute in the domain.
- **It holds no data beyond the above, on purpose.** Everything it shows lives in the container's
  volume or in the portal; this service is a verifier and a forwarder, so it scales
  by adding replicas.
- **Tunnels terminate at the provisioner.** The bus endpoint stays only for
  containers whose image predates the move; when the tunnel answers 404, the request
  falls through to it.
- **One handler set, two prefixes.** The historical `/api/user/v1` mount stays so an
  older console keeps working while the module prefix rolls out.
- **The token is verified, then forwarded.** The agent's owner comes from the portal,
  never from the request body.

## Docs

- [`docs/ARCHITECTURE.md`](https://github.com/kobeyoung81/nanosec/blob/master/docs/ARCHITECTURE.md) — the platform around this module
- [`docs/DEPLOYMENT.md`](https://github.com/kobeyoung81/nanosec/blob/master/docs/DEPLOYMENT.md) — ports, tunnels and operations
- [`docs/README.md`](https://github.com/kobeyoung81/nanosec/blob/master/docs/README.md) — every document

## Status

Released as part of `v0.1.0`; the version of this module is pinned in the
repository's `versions.lock`.

## Contributing and security

[`CONTRIBUTING.md`](https://github.com/kobeyoung81/nanosec/blob/master/CONTRIBUTING.md)
for setup and commit rules; report vulnerabilities privately through
[`SECURITY.md`](https://github.com/kobeyoung81/nanosec/blob/master/SECURITY.md), never
in a public issue.

## License

[AGPL-3.0](./LICENSE). The name and logo are covered separately — see
[`NOTICE`](./NOTICE).
