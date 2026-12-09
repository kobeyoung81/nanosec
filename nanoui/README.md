# nanoui

The WeChat Mini Program and the backend that serves it — the platform's outside
client, deployed on its own.

It is **not part of the compose stack** and holds no database: the Mini Program talks
to this backend, and the backend talks to the platform over its internal API.

## What it is

- **Four tabs in the Mini Program.** Home (your agent at a glance), Chat (wired to the
  gateway's web channel), Me (account, bindings, preferences) and Subscription.
- **WeChat login.** The Mini Program hands over a `code`; the backend exchanges it for
  a platform session, so the client never sees a platform secret.
- **Account and bindings.** Who you are, which agents you may talk to, and the
  preferences the Mini Program shows.
- **Subscription.** Plans, orders and the current tier, read from the platform.
- **No storage of its own.** Everything it returns belongs to a module that owns it.

## Where it sits

| | |
|---|---|
| Deployed | separately from the compose stack; the Mini Program requires an HTTPS origin with a registered domain |
| Collections | none — account, binding and subscription facts come from the platform |
| Port | `8088` by default |
| Talks to | `nanoauth` (WeChat login, token validation), `nanoportal` (agents, preferences), `nanogateway` (the chat channel) |

## Quick start

```bash
cd backend
NANOUI_BACKEND_NANOAUTH_URL="https://your-platform.example.com/auth" \
  go run ./cmd/nanoui-backend
```

The Mini Program itself is opened in WeChat DevTools with `miniapp/` as the project
root; its request domain must point at this backend's HTTPS address.

## API

| Method | Path | Purpose |
|---|---|---|
| POST | `/api/auth/wechat/login` | Exchange a WeChat `code` for a session |
| GET | `/api/miniapp/bootstrap` | Bootstrap configuration for the client |
| GET | `/api/miniapp/account` | The caller's account |
| GET | `/api/miniapp/subscription` | Current subscription |
| GET | `/api/miniapp/plans` | Available plans |
| POST | `/api/miniapp/orders` | Create an order |
| GET | `/api/miniapp/bindings/current/runtime` | Current binding's runtime state |
| GET | `/api/miniapp/bindings/current/preferences` | The binding's preferences |
| PUT | `/api/miniapp/bindings/current/preferences` | Update them |
| GET | `/healthz` | Liveness |

## Configuration

| Variable | Meaning |
|---|---|
| `NANOUI_BACKEND_ADDR` | Listen address, default `:8088` |
| `NANOUI_BACKEND_NANOAUTH_URL` | Where the WeChat code is exchanged and tokens are validated |
| `NANOUI_BACKEND_PORTAL_URL` | Where agents and binding preferences live |

## Design decisions

- **A backend, not a direct client.** The Mini Program cannot hold a platform secret
  and cannot be trusted with one; every call goes through this service, which holds
  the credential and maps the WeChat identity onto a platform account.
- **No database.** A second copy of account state would drift the moment someone
  changed a preference in the console; this service asks instead.
- **Separate deployment, same contract.** The Mini Program lives outside the compose
  stack because WeChat requires a registered HTTPS domain — the platform itself does
  not need one.
- **The chat screen uses the gateway's web channel**, so a Mini Program conversation
  is the same conversation the person sees in the browser.

## Docs

- [`docs/WECHAT_MINI_PROGRAM_DESIGN.md`](https://github.com/kobeyoung81/nanosec/blob/master/docs/WECHAT_MINI_PROGRAM_DESIGN.md) — the client, its screens and the login flow
- [`docs/ACCOUNT_MANAGEMENT_DESIGN.md`](https://github.com/kobeyoung81/nanosec/blob/master/docs/ACCOUNT_MANAGEMENT_DESIGN.md) — accounts and channel links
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
