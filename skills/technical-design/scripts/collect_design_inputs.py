"""Collect local Git and file identities for technical design."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys


def git_at(path, *args):
    command = ["git", "--no-optional-locks", "-c", "core.fsmonitor=false",
               "-C", str(path), *args]
    result = subprocess.run(command, capture_output=True)
    if result.returncode:
        raise ValueError(f"{path}: {os.fsdecode(result.stderr).strip() or 'Git failed'}")
    return result.stdout


def repository_input(path):
    path = path.resolve(strict=True)
    root = git_at(path, "rev-parse", "--show-toplevel").removesuffix(b"\n")
    if Path(os.fsdecode(root)).resolve() != path:
        raise ValueError(f"{path}: expected a Git worktree root, found {os.fsdecode(root)}")

    records = git_at(path, "status", "--porcelain=v2", "--branch", "-z",
                     "--untracked-files=normal", "--ignore-submodules=none")
    headers = {}
    dirty = False
    for record in records.split(b"\0"):
        if not record.startswith(b"# "):
            dirty = bool(record)
            break
        key, _, value = record[2:].partition(b" ")
        headers[key] = value

    commit = headers.get(b"branch.oid")
    branch = headers.get(b"branch.head")
    if commit == b"(initial)":
        raise ValueError(f"{path}: worktree HEAD has no commit")
    if not commit or not branch:
        raise ValueError(f"{path}: Git status did not report the HEAD identity")
    return {"path": str(path), "branch": None if branch == b"(detached)" else os.fsdecode(branch),
            "commit": commit.decode("ascii"), "dirty": dirty}


def file_input(path):
    path = path.resolve(strict=True)
    if not path.is_file():
        raise ValueError(f"{path}: expected a regular file")
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    return {"path": str(path), "sha256": digest.hexdigest()}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", type=Path, action="append", default=[], help="Git worktree root; repeatable")
    parser.add_argument("--design", type=Path, help="current design file")
    parser.add_argument("--evidence", type=Path, action="append", default=[], help="evidence file; repeatable")
    args = parser.parse_args()
    if not (args.repo or args.design or args.evidence):
        parser.error("provide at least one --repo, --design or --evidence")

    try:
        data = {
            "repositories": [repository_input(repo) for repo in args.repo],
            "design": file_input(args.design) if args.design else None,
            "evidence": [file_input(path) for path in args.evidence],
        }
    except (OSError, RuntimeError, ValueError) as error:
        print(f"collect_design_inputs: {error}", file=sys.stderr)
        return 1
    print(json.dumps(data, indent=2))
    return 0


if __name__ == "__main__":
    sys.exit(main())
