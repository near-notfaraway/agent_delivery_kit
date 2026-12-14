"""Freeze a review candidate without changing the business repository."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import stat
import subprocess
import sys
from tempfile import TemporaryDirectory


def digest(data):
    return hashlib.sha256(data).hexdigest()


def paths(data):
    return set(data.split(b"\0")) - {b""}


def git_at(*prefix):
    env = {key: value for key, value in os.environ.items() if not key.startswith("GIT_")}
    env.update(GIT_OPTIONAL_LOCKS="0", GIT_NO_LAZY_FETCH="1", GIT_ALLOW_PROTOCOL="",
               GIT_NO_REPLACE_OBJECTS="1", GIT_CONFIG_GLOBAL=os.devnull,
               GIT_CONFIG_NOSYSTEM="1")

    def git(*args, data=None):
        command = ["git", *prefix, *args]
        result = subprocess.run(command, env=env, input=data, capture_output=True)
        if result.returncode:
            raise ValueError(f"git {' '.join(args)}: {os.fsdecode(result.stderr).strip()}")
        return result.stdout

    return git


def fixed_commit(git, value):
    if not re.fullmatch(r"[0-9a-f]{40}|[0-9a-f]{64}", value):
        raise ValueError("a commit must be a full fixed Git SHA")
    if git("rev-parse", "--verify", value + "^{commit}").decode().strip() != value:
        raise ValueError(f"not a commit: {value}")
    return value


def load_patch(role, path, expected):
    if (path is None) != (expected is None):
        raise ValueError(f"--{role}-patch and --{role}-sha256 must be supplied together")
    if path is None:
        return None
    data = path.read_bytes()
    if digest(data) != expected:
        raise ValueError(f"{role} patch SHA-256 mismatch: {path}")
    return data


def change_inventory(patch, base, tree):
    """Use Git to decode filenames; split text hunks without interpreting their purpose."""
    statistics = git_at()("apply", "--numstat", "-z", "-", data=patch) if patch else b""
    filenames = [os.fsdecode(record.split(b"\t", 2)[2])
                 for record in statistics.split(b"\0") if record]
    files = re.findall(rb"^diff --git .*?(?=^diff --git |\Z)", patch, re.M | re.S)
    if len(files) != len(filenames):
        raise ValueError("unsupported patch file inventory")
    changes = []
    for path, section in zip(filenames, files):
        starts = [match.start() for match in re.finditer(rb"^@@ ", section, re.M)]
        pieces = []
        if not starts:
            pieces.append(("file", section))
        else:
            header = section[:starts[0]]
            if re.search(rb"^(new file mode|deleted file mode|old mode|new mode) ", header, re.M):
                pieces.append(("file", header))
            ends = starts[1:] + [len(section)]
            pieces.extend(("hunk", section[start:end]) for start, end in zip(starts, ends))
        for kind, contents in pieces:
            key = json.dumps([base, tree, path, kind, digest(contents)]).encode()
            changes.append(dict(id=digest(key), path=path, kind=kind,
                                header=os.fsdecode(contents.splitlines()[0])))
    return changes


def worktree_snapshot(source, git, repo, include, head, base):
    if source("ls-files", "-u", "-z") or any(
        entry.startswith(b"S ") or entry[:1].islower()
        for entry in paths(source("ls-files", "-v", "-z"))
    ):
        raise ValueError("unmerged, sparse or assume-unchanged index entries are unsupported")
    source("merge-base", "--is-ancestor", base, head)

    def observed():
        args = ("--name-only", "-z", "--no-renames", "--no-ext-diff", "--no-textconv",
                "--ignore-submodules=none", base, "--")
        return (paths(source("diff", *args)), paths(source("diff", "--cached", *args)),
                paths(source("ls-files", "--others", "--exclude-standard", "-z")))

    def snapshot(path):
        item = repo / os.fsdecode(path)
        if path.endswith(b"/") or not item.parent.resolve().is_relative_to(repo):
            raise ValueError(f"unsupported nested repository or symlink parent: {item}")
        if item.is_symlink():
            return b"120000", os.fsencode(os.readlink(item))
        try:
            mode = item.stat().st_mode
        except (FileNotFoundError, NotADirectoryError):
            return b"0", b""
        if not stat.S_ISREG(mode):
            raise ValueError(f"unsupported changed path: {item}")
        return (b"100755" if mode & stat.S_IXUSR else b"100644"), item.read_bytes()

    seen = observed()
    modified, staged, untracked = seen
    selected = {os.fsencode(path) for path in include}
    if selected - untracked:
        raise ValueError("--include requires an exact visible untracked path: "
                         + ", ".join(map(os.fsdecode, sorted(selected - untracked))))
    changed = modified | staged | selected
    git("read-tree", base)
    records, fingerprints = [], {}
    for path in sorted(changed):
        mode, data = snapshot(path)
        oid = (b"0" * len(base) if mode == b"0" else
               git("hash-object", "-w", "--stdin", data=data).strip())
        fingerprints[path] = mode, digest(data)
        records.append(mode + b" " + oid + b"\t" + path + b"\0")
    if records:
        git("update-index", "-z", "--index-info", data=b"".join(records))
    tree = git("write-tree").decode().strip()
    if observed() != seen or source("rev-parse", "HEAD").decode().strip() != head:
        raise ValueError("worktree changed while freezing; stop the writer and retry")
    for path, expected in fingerprints.items():
        mode, data = snapshot(path)
        if (mode, digest(data)) != expected:
            raise ValueError(f"worktree changed while freezing: {os.fsdecode(path)}")
    return tree, list(map(os.fsdecode, sorted(untracked - changed)))


def summarize_checks(path, tree):
    if path is None:
        return []
    path = path.resolve()
    rows = json.loads(path.read_text(encoding="utf-8"))
    if not isinstance(rows, list):
        raise ValueError("checks must be a JSON array")

    def evidence(value):
        if isinstance(value, str) and value:
            location = (path.parent / value).resolve()
            if location.is_file():
                return str(location)
        return None

    result = []
    for row in rows:
        if not isinstance(row, dict) or not isinstance(row.get("name"), str) or not row["name"]:
            raise ValueError("each check needs a name")
        kind, mode = row.get("kind"), row.get("mode")
        if kind not in ("test", "build", "static", "tool", "integration") or mode not in ("run", "reused", "not_run"):
            raise ValueError(f"invalid check kind or mode: {row['name']}")
        counts = row.get("counts", {})
        if not isinstance(counts, dict) or any(
            key not in ("pass", "fail", "skip") or type(value) is not int or value < 0
            for key, value in counts.items()
        ):
            raise ValueError(f"invalid test counts: {row['name']}")
        entry = {key: row[key] for key in (
            "name", "kind", "mode", "tree", "exit", "counts", "comparison_tree", "exception"
        ) if key in row}
        log, equivalent = evidence(row.get("evidence")), evidence(row.get("equivalence"))
        if log:
            entry["evidence"] = log
        if equivalent:
            entry["equivalence"] = equivalent
        if mode == "not_run":
            entry["result"] = "not_run"
        else:
            reason = None
            if row.get("tree") != tree:
                reason = "source tree does not match candidate"
            elif type(row.get("exit")) is not int or not log:
                reason = "missing exit code or evidence file"
            elif mode == "reused" and not equivalent:
                reason = "missing equivalence evidence"
            if reason:
                entry.update(result="unverified", reason=reason)
            elif row["exit"] != 0 or counts.get("fail", 0):
                entry["result"] = "failed"
            elif kind == "tool":
                entry["result"] = "recorded"
            elif kind == "test" and not counts.get("pass", 0):
                entry.update(result="unverified", reason="no passing test count")
            else:
                entry["result"] = "passed"
        result.append(entry)
    return result


def freeze(args):
    repo, out = args.repo.resolve(), args.out.resolve()
    if out.is_relative_to(repo):
        raise ValueError("output must be outside the business worktree")
    if args.out.is_symlink() or out.exists():
        raise ValueError(f"output already exists: {args.out}")
    candidate = load_patch("candidate", args.candidate_patch, args.candidate_sha256)
    previous = load_patch("previous", args.previous_patch, args.previous_sha256)
    if (candidate is not None or args.candidate_commit) and args.include:
        raise ValueError("--include is only available for a live worktree")
    source = git_at("-C", repo)
    if Path(os.fsdecode(source("rev-parse", "--show-toplevel").rstrip(b"\n"))).resolve() != repo:
        raise ValueError("--repo must be the worktree root")
    common_dir = Path(os.fsdecode(source("rev-parse", "--path-format=absolute",
                                         "--git-common-dir").rstrip(b"\n"))).resolve()
    if out.is_relative_to(common_dir):
        raise ValueError("output must be outside the Git metadata directory")
    base = fixed_commit(source, args.base)
    objects = source("rev-parse", "--path-format=absolute", "--git-path", "objects")
    object_format = source("rev-parse", "--show-object-format").decode().strip()

    with TemporaryDirectory(prefix="delivery-review-") as directory:
        git_at()("init", "-q", "--bare", f"--object-format={object_format}", directory)
        (Path(directory) / "objects/info/alternates").write_bytes(objects)
        git = git_at("--git-dir", directory)

        def tree_at(start, patch):
            git("read-tree", start)
            if patch:
                git("apply", "--cached", "--whitespace=nowarn", "-", data=patch)
            return git("write-tree").decode().strip()

        def diff(before, after, *options):
            return git("diff-tree", "-r", "--no-commit-id", "--no-renames",
                       "--no-ext-diff", "--no-textconv", *options, before, after)

        def anchor(commit, patch, expected):
            if commit:
                fixed_commit(source, commit)
                source("merge-base", "--is-ancestor", base, commit)
                return tree_at(commit, None), {"commit": commit}
            return tree_at(base, patch), {"patch_sha256": expected}

        omitted = []
        if candidate is not None or args.candidate_commit:
            tree, identity = anchor(args.candidate_commit, candidate, args.candidate_sha256)
        else:
            head = source("rev-parse", "HEAD").decode().strip()
            tree, omitted = worktree_snapshot(source, git, repo, args.include, head, base)
            identity = {"worktree_head": head}
        revisions = [("cumulative.diff", base)]
        if previous is not None or args.previous_commit:
            previous_tree, previous_identity = anchor(args.previous_commit, previous, args.previous_sha256)
            previous_identity["tree"] = previous_tree
            revisions.append(("incremental.diff", previous_tree))
        else:
            previous_identity = None
        outputs = {}
        for filename, start in revisions:
            patch = diff(start, tree, "--binary", "--full-index")
            if tree_at(start, patch) != tree:
                raise ValueError(f"{filename} does not reconstruct candidate")
            outputs[filename] = patch
        manifest = dict(repo=str(repo), base_commit=base, candidate=identity, candidate_tree=tree,
                        previous=previous_identity, omitted_untracked=omitted,
                        changed_files=list(map(os.fsdecode, sorted(paths(diff(base, tree, "--name-only", "-z"))))),
                        patches={name: digest(data) for name, data in outputs.items()},
                        changes=change_inventory(outputs["cumulative.diff"], base, tree),
                        checks=summarize_checks(args.checks, tree))
        if previous_identity is not None:
            manifest["incremental_changes"] = change_inventory(
                outputs["incremental.diff"], previous_tree, tree)
            manifest["incremental_changed_files"] = list(map(
                os.fsdecode, sorted(paths(diff(previous_tree, tree, "--name-only", "-z")))))

    outputs["manifest.json"] = (json.dumps(manifest, indent=2) + "\n").encode()
    out.mkdir(mode=0o700)
    try:
        for filename, data in outputs.items():
            (out / filename).write_bytes(data)
    except OSError:
        shutil.rmtree(out)
        raise
    print(out)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", required=True, type=Path)
    parser.add_argument("--base", required=True, help="full development baseline commit SHA")
    parser.add_argument("--out", required=True, type=Path, help="new directory outside the worktree")
    for role in ("candidate", "previous"):
        group = parser.add_mutually_exclusive_group()
        group.add_argument(f"--{role}-commit")
        group.add_argument(f"--{role}-patch", type=Path)
        parser.add_argument(f"--{role}-sha256")
    parser.add_argument("--include", action="append", default=[], help="exact untracked path to include; repeatable")
    parser.add_argument("--checks", type=Path, help="normalized runner evidence JSON")
    args = parser.parse_args()
    try:
        freeze(args)
    except (OSError, ValueError) as error:
        parser.exit(1, f"review evidence: {error}\n")


if __name__ == "__main__":
    main()
