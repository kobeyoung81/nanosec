#!/usr/bin/env python3
"""Check (and, with --write, add) the five-line front-matter on docs pages.

The rule this enforces is the one the doc audit kept finding by hand: a page
says it is current, but nothing records who owns it, what code it was true
against, or when anyone last looked at it.

    python3 scripts/frontmatter.py                 # suggest headers, write nothing
    python3 scripts/frontmatter.py --check         # fail on a page without them
    python3 scripts/frontmatter.py --check --changed-only   # CI: only files in the diff
    python3 scripts/frontmatter.py --write         # add the suggested header

Unknown values are written as `n/a` rather than guessed. A shallow clone cannot
say when a file last changed (git log stops at the boundary commit), so the
suggestion is `n/a` there and the check reports it as a warning, not a failure.
"""

import argparse
import datetime as dt
import re
import subprocess
import sys
from pathlib import Path

FIELDS = ("owner", "baseline", "reviewed_at", "status", "canonical")
STATUSES = {"current", "stale", "archived"}
UNKNOWN = {"", "n/a", "unknown"}

OWNER_RULES = [
    (r"^RELEASING\.md$", "release_manager"),
    (r"^(DEPLOYMENT|CUTOVER|LEGACY_BROWSER_COMPATIBILITY)\.md$", "sre"),
    (r"^PRD\.md$", "product_owner"),
    (r".*", "architect"),
]

FM_RE = re.compile(r"\A---\n(.*?)\n---\n", re.S)
DATE_RE = re.compile(r"\d{4}-\d{2}-\d{2}")
SHA_RE = re.compile(r"[0-9a-f]{7,40}")


def git(*args, cwd):
    out = subprocess.run(["git", *args], cwd=cwd, capture_output=True, text=True)
    return out.stdout.strip() if out.returncode == 0 else ""


def repo_root(start: Path) -> Path:
    top = git("rev-parse", "--show-toplevel", cwd=start)
    return Path(top) if top else start


def is_shallow(root: Path) -> bool:
    return git("rev-parse", "--is-shallow-repository", cwd=root) == "true"


def parse(text: str) -> dict:
    m = FM_RE.match(text)
    if not m:
        return {}
    data = {}
    for line in m.group(1).splitlines():
        if ":" in line:
            key, value = line.split(":", 1)
            data[key.strip()] = value.strip()
    return data


def owner_for(name: str) -> str:
    for pattern, owner in OWNER_RULES:
        if re.match(pattern, name):
            return owner
    return "architect"


def suggest(path: Path, root: Path) -> dict:
    rel = path.relative_to(root).as_posix()
    shallow = is_shallow(root)
    baseline = "n/a" if shallow else (git("log", "-1", "--format=%h", "--", rel, cwd=root) or "n/a")
    status = "archived" if "/design/" in rel or path.name.endswith("_IMPLEMENTATION.md") else "current"
    return {
        "owner": owner_for(path.name),
        "baseline": baseline,
        "reviewed_at": "n/a" if shallow else dt.date.today().isoformat(),
        "status": status,
        "canonical": f"repo/{rel}",
    }


def render(fm: dict) -> str:
    return "---\n" + "\n".join(f"{k}: {fm.get(k, 'n/a')}" for k in FIELDS) + "\n---\n"


def problems_for(path: Path, fm: dict) -> tuple[list, list]:
    errors, warnings = [], []
    if not fm:
        return [f"{path}: 缺 front-matter（五个字段：{', '.join(FIELDS)}）"], warnings
    for key in FIELDS:
        if key not in fm:
            errors.append(f"{path}: 缺 {key}")
    if fm.get("status") and fm["status"] not in STATUSES:
        errors.append(f"{path}: status 只能是 {sorted(STATUSES)}")
    if fm.get("reviewed_at") not in (None, "n/a") and not DATE_RE.fullmatch(fm["reviewed_at"]):
        errors.append(f"{path}: reviewed_at 需 YYYY-MM-DD 或 n/a")
    if fm.get("baseline") not in (None, "n/a") and not SHA_RE.fullmatch(fm["baseline"]):
        errors.append(f"{path}: baseline 需提交 sha 或 n/a")
    for key in ("baseline", "reviewed_at"):
        if fm.get(key, "n/a") in UNKNOWN:
            warnings.append(f"{path}: {key} 仍是 n/a（浅克隆或未复核），需人工确认")
    return errors, warnings


def changed_files(root: Path) -> set:
    base = ""
    for ref in ("origin/master", "origin/main"):
        if git("rev-parse", "--verify", "--quiet", ref, cwd=root):
            base = git("merge-base", ref, "HEAD", cwd=root) or ref
            break
    if not base:
        base = "HEAD~1"
    # two-dot against the working tree: CI sees committed changes, a local run
    # sees them before the commit too.
    out = git("diff", "--name-only", "--diff-filter=ACMRT", base, cwd=root)
    return {line.strip() for line in out.splitlines() if line.strip()}


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--docs", default="docs", help="docs 目录（默认 docs）")
    ap.add_argument("--check", action="store_true")
    ap.add_argument("--changed-only", action="store_true", help="只检查本次 diff 里的文件")
    ap.add_argument("--write", action="store_true")
    args = ap.parse_args()

    start = Path(args.docs).resolve()
    root = repo_root(start)
    docs = start
    if not docs.is_dir():
        print(f"找不到 docs 目录：{docs}", file=sys.stderr)
        return 2
    if is_shallow(root):
        print("note: shallow clone — baseline/reviewed_at 一律给 n/a", file=sys.stderr)

    changed = changed_files(root) if args.changed_only else set()
    files = sorted(p for p in docs.rglob("*.md"))
    if args.changed_only:
        files = [p for p in files if p.relative_to(root).as_posix() in changed]
        if not files:
            print("no docs changed in this diff", file=sys.stderr)
            return 0

    errors, warnings = [], []
    for path in files:
        text = path.read_text(encoding="utf-8")
        fm = parse(text)
        if args.check:
            e, w = problems_for(path, fm)
            errors += e
            warnings += w
            continue
        if fm:
            missing = [k for k in FIELDS if k not in fm]
            if missing:
                errors.append(f"{path}: 已有头部但缺 {','.join(missing)}")
            continue
        suggestion = suggest(path, root)
        print(f"# {path.relative_to(root)}")
        print(render(suggestion), end="")
        if args.write:
            path.write_text(render(suggestion) + text, encoding="utf-8")

    for w in warnings:
        print(f"::warning::{w}", file=sys.stderr)
    if errors:
        for e in errors:
            print(f"::error::{e}", file=sys.stderr)
        return 1
    print(f"ok: {len(files)} page(s) checked", file=sys.stderr)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
