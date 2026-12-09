# Migration state after the cutover (2026-12-09)

| Repository | GitHub | Gitee |
| --- | --- | --- |
| `nanosec` (new) | public, AGPL-3.0, `master` + `develop` at `31adb1e` | public, `master` + `develop` at `31adb1e` |
| `nanosec-super-legacy` | private, archived | private, issues off |
| `nanoagent-mono-legacy` … `nanoprotocol-mono-legacy` (12) | private, archived | private, issues off |

Notes:

- The suffix is `-mono-legacy`, not `-legacy`: six `-legacy` names were already
  taken on Gitee by older, unrelated repositories, so both platforms use the
  longer suffix to stay consistent.
- Gitee has no `archived` field; private + `has_issues=false` + a migration
  description is the closest equivalent.
- Anonymous `git ls-remote` against every legacy URL now asks for credentials;
  the new repository is readable anonymously on both platforms.
- The Gitee mirror of the new repository is not configured yet: Gitee exposes no
  API for mirror settings, so it is either a manual step in the repository
  settings or one Jenkins `push --mirror` job (the previous twelve are still
  enabled and failing on SSH to GitHub).
