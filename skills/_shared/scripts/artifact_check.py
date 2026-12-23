"""Read-only checks for artifacts in a delivery handoff."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import stat


ROOT_ENTRIES = {
    "AGENTS.md", "requirement.md", "design.md", "delivery.json", "delivery-report.md",
    "control", "repos", "assets", "sources", "reviews", "validation", ".runtime",
}
SHALLOW = {"repos": 2, "control/bin": 2, ".runtime": 3}
LARGE_BYTES = 50 * 1024 * 1024


def relative_path(value):
    path = Path(value)
    if not path.parts or path.is_absolute() or ".." in path.parts:
        raise ValueError(f"expected a path relative to the delivery: {value!r}")
    return path


def metadata(path, info):
    mode = info.st_mode
    if stat.S_ISDIR(mode):
        return [mode, info.st_ino]
    return [mode, info.st_ino, info.st_mtime_ns, info.st_ctime_ns, info.st_size,
            os.readlink(path) if stat.S_ISLNK(mode) else None]


def inspect_path(root, relative):
    """Inspect a path, stopping at the first symbolic link, including parent links."""
    path = root
    for part in relative_path(relative).parts:
        path /= part
        try:
            info = path.lstat()
        except (FileNotFoundError, NotADirectoryError):
            return None
        if stat.S_ISLNK(info.st_mode):
            break
    return path.relative_to(root).as_posix(), metadata(path, info)


def inventory(root, watched):
    found = {}

    def scan(directory):
        for path in directory.iterdir():
            if path.name in {".DS_Store", ".git"}:
                continue
            key = path.relative_to(root).as_posix()
            parts = Path(key).parts
            info = path.lstat()
            found[key] = metadata(path, info)
            if stat.S_ISDIR(info.st_mode) and not any(
                (key == prefix or key.startswith(prefix + "/")) and len(parts) >= depth
                for prefix, depth in SHALLOW.items()
            ):
                scan(path)

    scan(root)
    for path in watched:
        entry = inspect_path(root, path)
        if entry:
            found[entry[0]] = entry[1]
    return found


def advisories(root, entries):
    for key, info in sorted(entries.items()):
        parts = Path(key).parts
        mode = info[0]
        if len(parts) == 1 and key not in ROOT_ENTRIES and not (
            key.endswith(".lock") and stat.S_ISREG(mode) or key == ".DS_Store"
        ):
            yield {"code": "unexpected_root", "path": key}
        if stat.S_ISLNK(mode):
            try:
                target = (root / key).resolve()
                if not target.is_relative_to(root):
                    yield {"code": "external_link", "path": key, "target": str(target)}
                elif not target.exists():
                    yield {"code": "unresolved_link", "path": key}
            except (OSError, RuntimeError):
                yield {"code": "unresolved_link", "path": key}
        if stat.S_ISREG(mode) and info[4] >= LARGE_BYTES:
            yield {"code": "large_file", "path": key, "bytes": info[4]}
        if parts[0] == ".runtime" and (len(parts) == 3 or len(parts) == 2 and not stat.S_ISDIR(mode)):
            yield {"code": "remaining_runtime", "path": key}


def required_issue(root, key, expected):
    path = root / relative_path(key)
    try:
        resolved = path.resolve()
        if not resolved.is_relative_to(root):
            return {"code": "required_outside", "path": key, "target": str(resolved)}
        if not resolved.is_file():
            return {"code": "required_unreadable", "path": key}
        with resolved.open("rb") as stream:
            if expected:
                digest = hashlib.sha256()
                for block in iter(lambda: stream.read(1024 * 1024), b""):
                    digest.update(block)
                if digest.hexdigest() != expected:
                    return {"code": "digest_mismatch", "path": key}
    except (OSError, RuntimeError):
        return {"code": "required_unreadable", "path": key}
    return None


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    snapshot = commands.add_parser("snapshot")
    check = commands.add_parser("check")
    for command in (snapshot, check):
        command.add_argument("--root", type=Path, required=True)
    snapshot.add_argument("--watch", action="append", default=[])
    delta = check.add_mutually_exclusive_group(required=True)
    delta.add_argument("--before", type=Path)
    delta.add_argument("--changed", action="append", default=[])
    check.add_argument("--required", action="append", default=[])
    check.add_argument("--sha256", nargs=2, metavar=("PATH", "DIGEST"), action="append", default=[])
    args = parser.parse_args()

    try:
        root = args.root.resolve(strict=True)
        if not root.is_dir():
            raise ValueError("delivery root must be a directory")
        if args.command == "snapshot":
            print(json.dumps({"root": str(root), "watch": args.watch, "entries": inventory(root, args.watch)}))
            return 0
        if args.before:
            before = json.loads(args.before.read_text(encoding="utf-8"))
            if before["root"] != str(root) or not isinstance(before["entries"], dict) or not isinstance(
                before["watch"], list
            ) or not all(isinstance(path, str) for path in before["watch"]):
                raise ValueError("snapshot does not match this delivery or has invalid entries")
            current = inventory(root, before["watch"])
            changed = {key: info for key, info in current.items() if before["entries"].get(key) != info}
        else:
            changed = dict(entry for path in args.changed if (entry := inspect_path(root, path)))
        required = dict.fromkeys(str(relative_path(path)) for path in args.required)
        for path, digest in args.sha256:
            if not re.fullmatch(r"[0-9a-fA-F]{64}", digest):
                raise ValueError(f"invalid SHA-256 for {path!r}")
            key = str(relative_path(path))
            if required.get(key) not in (None, digest.lower()):
                raise ValueError(f"conflicting SHA-256 values for {path!r}")
            required[key] = digest.lower()
        blockers = [issue for path, digest in sorted(required.items()) if (issue := required_issue(root, path, digest))]
        print(json.dumps({"blockers": blockers, "advisories": list(advisories(root, changed))}, indent=2))
        return int(bool(blockers))
    except (OSError, RuntimeError, ValueError, KeyError, TypeError) as error:
        parser.exit(2, f"artifact check: {error}\n")


if __name__ == "__main__":
    raise SystemExit(main())
