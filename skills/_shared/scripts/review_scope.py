"""Check purpose coverage of a frozen candidate; does not decide business semantics."""

import argparse
import json
from pathlib import Path
import re
import subprocess
import sys

sys.dont_write_bytecode = True

from review_evidence import change_inventory, digest


def has_text(value):
    return isinstance(value, str) and bool(value.strip())


def check_scope(args):
    result = dict(scope_ready=False, issues=[], authorization_keys={})

    def issue(code, message, purpose_id=None):
        row = dict(code=code, message=message)
        if purpose_id is not None:
            row["purpose_id"] = purpose_id
        result["issues"].append(row)

    try:
        manifest = json.loads((args.evidence / "manifest.json").read_text())
        review_bytes = args.review.read_bytes()
        review = json.loads(review_bytes)
        cumulative = (args.evidence / "cumulative.diff").read_bytes()
        if not isinstance(manifest, dict) or not isinstance(review, dict):
            raise ValueError("manifest and review must be JSON objects")
        base, tree = manifest.get("base_commit"), manifest.get("candidate_tree")
        if not all(isinstance(value, str) and re.fullmatch(r"[0-9a-f]{40}|[0-9a-f]{64}", value)
                   for value in (base, tree)):
            raise ValueError("missing fixed source identities")
        if digest(cumulative) != manifest.get("patches", {}).get("cumulative.diff"):
            raise ValueError("cumulative patch digest mismatch")
        diff_kind = args.diff
        patch, inventory_base, inventory_key, files_key = cumulative, base, "changes", "changed_files"
        if diff_kind == "incremental":
            previous = manifest.get("previous")
            if not isinstance(previous, dict) or not isinstance(previous.get("tree"), str) or not re.fullmatch(
                r"[0-9a-f]{40}|[0-9a-f]{64}", previous["tree"]
            ):
                raise ValueError("incremental review requires a fixed previous input")
            patch = (args.evidence / "incremental.diff").read_bytes()
            if digest(patch) != manifest.get("patches", {}).get("incremental.diff"):
                raise ValueError("incremental patch digest mismatch")
            inventory_base, inventory_key, files_key = previous["tree"], "incremental_changes", "incremental_changed_files"
            result["incremental_sha256"] = digest(patch)
        changes = change_inventory(patch, inventory_base, tree)
        if changes != manifest.get(inventory_key):
            issue("inventory_mismatch", "regenerate evidence; change inventory does not match the patch")
        if sorted({item["path"] for item in changes}) != sorted(manifest.get(files_key, [])):
            issue("inventory_mismatch", "changed file list does not match the patch")
        if review.get("base_commit") != base or review.get("candidate_tree") != tree:
            issue("candidate_mismatch", "review does not describe this baseline and candidate")
        if not has_text(review.get("reviewer")):
            issue("missing_reviewer", "an identified Reviewer must confirm the mapping")
        excluded = review.get("excluded_untracked", {})
        if not isinstance(excluded, dict) or set(excluded) != set(manifest.get("omitted_untracked", [])) or any(
            not has_text(reason) for reason in excluded.values()
        ):
            issue("unexplained_untracked", "explain every omitted untracked file in excluded_untracked")
        purposes = review.get("purposes")
        if not isinstance(purposes, list):
            raise ValueError("review purposes must be an array")
        result["review_sha256"], result["cumulative_sha256"] = digest(review_bytes), digest(cumulative)
        result["diff"] = diff_kind
    except (OSError, ValueError, TypeError, AttributeError, IndexError) as error:
        issue("invalid_evidence", str(error))
        return result

    def evidence(value, purpose_id, field):
        if has_text(value):
            try:
                location = (args.review.resolve().parent / value).resolve()
                if location.is_file():
                    return digest(location.read_bytes())
            except (OSError, ValueError) as error:
                issue("missing_basis", f"{field}: {error}", purpose_id)
                return None
        issue("missing_basis", f"{field} requires an existing evidence file", purpose_id)
        return None

    approval_view = None

    def authorized(row, key):
        nonlocal approval_view
        purpose_id = row["id"]
        if not all((args.coord, args.delivery, args.task)):
            issue("approval_check_unavailable", "provide --coord, --delivery and --task", purpose_id)
            return
        if approval_view is None:
            proc = subprocess.run(
                [str(args.coord), "status", "--delivery", str(args.delivery)],
                capture_output=True, text=True,
            )
            if proc.returncode:
                raise ValueError("coordctl status failed: " + proc.stderr.strip())
            status = json.loads(proc.stdout)
            if not isinstance(status, dict) or not all(
                isinstance(status.get(field), list) for field in ("graph_issues", "tasks", "pending_decisions")
            ):
                raise ValueError("coordctl status does not provide the required approval diagnostics")
            job_path = status.get("job", status.get("project"))
            if status.get("graph_issues") or not has_text(job_path):
                raise ValueError("coordctl status reports an unavailable or invalid task graph")
            task = next((task for task in status.get("tasks", []) if task.get("id") == args.task), None)
            if task is None or Path(task["worktree"]).resolve() != Path(manifest["repo"]).resolve():
                raise ValueError("task does not register the candidate repository")
            log = Path(job_path).resolve().parent / "decisions.jsonl"
            decisions = [json.loads(line) for line in log.read_text().splitlines() if line.strip()]
            approval_view = status, decisions
        status, decisions = approval_view
        decision = next((item for item in decisions if item.get("id") == row.get("decision_id")), None)
        if decision is None or decision.get("task_id") != args.task or decision.get("needs_approval") is not True:
            issue("decision_scope_mismatch", "decision must request approval for this task", purpose_id)
        elif not has_text(decision.get("choice")) or "review-scope:" + key not in decision["choice"].split():
            issue("decision_scope_mismatch", "decision does not bind this purpose and candidate", purpose_id)
        elif any(item.get("id") == decision["id"] for item in status.get("pending_decisions", [])):
            issue("decision_pending", "coordctl reports this decision still awaiting approval", purpose_id)

    valid_changes = {item["id"] for item in changes}
    covered, purpose_ids = set(), set()
    for row in purposes:
        if not isinstance(row, dict) or not has_text(row.get("id")):
            issue("invalid_purpose", "each purpose needs an id")
            continue
        purpose_id = row["id"]
        if purpose_id in purpose_ids:
            issue("duplicate_purpose", "purpose id is duplicated", purpose_id)
        purpose_ids.add(purpose_id)
        ids = row.get("changes")
        if not isinstance(ids, list) or not ids or not all(has_text(value) for value in ids):
            issue("invalid_changes", "purpose needs a nonempty list of change ids", purpose_id)
            continue
        for change in ids:
            if change not in valid_changes:
                issue("unknown_change", "change id is not in this candidate", purpose_id)
            if change in covered:
                issue("duplicate_change", "a change is assigned more than once", purpose_id)
            covered.add(change)
        if not has_text(row.get("purpose")):
            issue("missing_purpose", "explain the purpose", purpose_id)
        basis = evidence(row.get("basis"), purpose_id, "basis")
        if row.get("verdict") != "confirmed":
            issue("unreviewed_purpose", "Reviewer must confirm the purpose mapping", purpose_id)
        classification = row.get("classification")
        if classification == "requirement":
            continue
        if classification != "extra":
            issue("unresolved_purpose", "classify the purpose as requirement or extra", purpose_id)
            continue
        severity = row.get("severity")
        if severity not in ("low", "medium", "high"):
            issue("unresolved_severity", "record low, medium or high based on actual consequences", purpose_id)
            continue
        detail = {}
        for field in ("trigger", "impact", "affected_scope", "recovery", "risk"):
            detail[field] = row.get(field)
            if not has_text(row.get(field)):
                issue("missing_severity_basis", f"explain {field}", purpose_id)
        proof = evidence(row.get("problem_evidence"), purpose_id, "problem_evidence")
        scope = dict(base_commit=base, candidate_tree=tree, changes=sorted(ids),
                     purpose=row.get("purpose"), basis_sha256=basis, severity=severity,
                     problem_evidence_sha256=proof, **detail)
        key = digest(json.dumps(scope, sort_keys=True).encode())
        result["authorization_keys"][purpose_id] = key
        if not has_text(row.get("decision_id")):
            if severity == "high":
                issue("authorization_required", "request explicit approval of the scoped decision", purpose_id)
            else:
                issue("remove_extra", "remove this non-high extra and regenerate candidate evidence", purpose_id)
            continue
        try:
            authorized(row, key)
        except (OSError, ValueError, TypeError, KeyError) as error:
            issue("approval_check_unavailable", str(error), purpose_id)
    for change in sorted(valid_changes - covered):
        issue("uncovered_change", f"no purpose covers change {change}")
    result["scope_ready"] = not result["issues"]
    result["base_commit"], result["candidate_tree"] = base, tree
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--evidence", required=True, type=Path)
    parser.add_argument("--review", required=True, type=Path)
    parser.add_argument("--diff", choices=("cumulative", "incremental"), default="cumulative")
    parser.add_argument("--coord", type=Path, help="existing coordctl, required to check an extra's approval")
    parser.add_argument("--delivery", type=Path)
    parser.add_argument("--task")
    args = parser.parse_args()
    result = check_scope(args)
    print(json.dumps(result, indent=2))
    return 0 if result["scope_ready"] else 1


if __name__ == "__main__":
    sys.exit(main())
