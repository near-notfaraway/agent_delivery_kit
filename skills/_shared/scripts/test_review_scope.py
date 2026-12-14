import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

from test_review_evidence import ReviewEvidenceFixture


SCRIPT = Path(__file__).with_name("review_scope.py")


class ReviewScopeTest(ReviewEvidenceFixture):
    @classmethod
    def setUpClass(cls):
        cls.cli_dir = tempfile.TemporaryDirectory(prefix="scope-review-cli-test-")
        cls.addClassCleanup(cls.cli_dir.cleanup)
        cls.coord = Path(cls.cli_dir.name) / "coordctl"
        build = subprocess.run(
            ["go", "build", "-o", cls.coord, "./cmd/coordctl"],
            cwd=Path(__file__).resolve().parents[3], capture_output=True, text=True,
        )
        if build.returncode:
            raise RuntimeError(build.stdout + build.stderr)

    def setUp(self):
        super().setUp()
        self.write("original", "candidate\n")
        self.freeze("evidence")
        self.manifest = json.loads((self.root / "evidence/manifest.json").read_text())
        self.write("basis.md", "Confirmed requirement and source evidence.")
        self.review = dict(
            base_commit=self.base, candidate_tree=self.manifest["candidate_tree"],
            reviewer="independent reviewer", excluded_untracked={}, purposes=[dict(
                id="feature", changes=[item["id"] for item in self.manifest.get("changes", [])],
                purpose="Deliver the confirmed behavior", classification="requirement",
                basis=str(self.repo / "basis.md"), verdict="confirmed",
            )],
        )

    def check(self, *flags):
        review = self.root / "review.json"
        review.write_text(json.dumps(self.review))
        proc = subprocess.run(
            [sys.executable, "-B", SCRIPT, "--evidence", self.root / "evidence",
             "--review", review, *flags], capture_output=True, text=True,
        )
        self.assertIn(proc.returncode, (0, 1), proc.stderr)
        self.assertTrue(proc.stdout, proc.stderr)
        return proc.returncode, json.loads(proc.stdout)

    def extra(self, severity):
        self.review["purposes"][0].update(
            classification="extra", severity=severity, trigger="Concurrent retries",
            impact="Persistent resource corruption", affected_scope="Shared resource",
            recovery="No safe existing recovery", risk="Changed locking order",
            problem_evidence=str(self.repo / "basis.md"),
        )

    def test_complete_mapping_passes_but_unreviewed_or_missing_changes_do_not(self):
        code, report = self.check()
        self.assertEqual(code, 0, report)
        self.assertTrue(report["scope_ready"])
        self.review["purposes"][0]["changes"] = []
        code, report = self.check()
        self.assertEqual(code, 1)
        self.assertIn("uncovered_change", {item["code"] for item in report["issues"]})
        self.review["purposes"][0]["changes"] = [item["id"] for item in self.manifest["changes"]]
        self.review["purposes"][0]["verdict"] = "pending"
        self.assertEqual(self.check()[0], 1)

    def test_duplicate_coverage_and_stale_candidate_do_not_pass(self):
        self.review["purposes"].append(dict(self.review["purposes"][0], id="duplicate"))
        code, report = self.check()
        self.assertEqual(code, 1)
        self.assertIn("duplicate_change", {item["code"] for item in report["issues"]})
        self.review["purposes"].pop()
        self.review["candidate_tree"] = "0" * 40
        code, report = self.check()
        self.assertEqual(code, 1)
        self.assertIn("candidate_mismatch", {item["code"] for item in report["issues"]})

    def test_incremental_review_covers_only_repair_and_keeps_cumulative_evidence(self):
        self.git("add", "original")
        self.git("commit", "-qm", "approved")
        approved = self.git("rev-parse", "HEAD").decode().strip()
        self.write("removed", "repair\n")
        self.freeze("repair", "--previous-commit", approved)
        manifest = json.loads((self.root / "repair/manifest.json").read_text())
        self.assertEqual(manifest.get("incremental_changed_files"), ["removed"])
        changes = manifest.get("incremental_changes", [])
        self.assertTrue(changes)
        self.review.update(candidate_tree=manifest["candidate_tree"])
        self.review["excluded_untracked"] = {
            path: "Existing reference material outside this repair"
            for path in manifest["omitted_untracked"]
        }
        self.review["purposes"][0]["changes"] = [item["id"] for item in changes]
        for name in ("manifest.json", "cumulative.diff", "incremental.diff"):
            (self.root / "evidence" / name).write_bytes((self.root / "repair" / name).read_bytes())
        code, report = self.check("--diff", "incremental")
        self.assertEqual(code, 0, report)
        self.assertEqual(report["diff"], "incremental")
        self.assertEqual(report["cumulative_sha256"], manifest["patches"]["cumulative.diff"])
        self.assertEqual(report["incremental_sha256"], manifest["patches"]["incremental.diff"])
        self.assertEqual(self.check()[0], 1, "cumulative review must still require all changes")
        (self.root / "evidence/cumulative.diff").write_text("tampered\n")
        self.assertEqual(self.check("--diff", "incremental")[0], 1)

    def test_incremental_review_requires_previous_input_and_rejects_tampering(self):
        self.assertEqual(self.check("--diff", "incremental")[0], 1)
        self.freeze("repair", "--previous-commit", self.base)
        manifest = json.loads((self.root / "repair/manifest.json").read_text())
        self.review["excluded_untracked"] = {
            path: "Existing reference material outside this repair"
            for path in manifest["omitted_untracked"]
        }
        self.review["purposes"][0]["changes"] = [
            item["id"] for item in manifest.get("incremental_changes", [])
        ]
        for name in ("manifest.json", "cumulative.diff", "incremental.diff"):
            (self.root / "evidence" / name).write_bytes((self.root / "repair" / name).read_bytes())
        self.assertEqual(self.check("--diff", "incremental")[0], 0)
        (self.root / "evidence/incremental.diff").write_text("tampered\n")
        self.assertEqual(self.check("--diff", "incremental")[0], 1)

    def test_non_high_extra_and_unresolved_purpose_are_blocked(self):
        for severity in ("low", "medium"):
            with self.subTest(severity=severity):
                self.extra(severity)
                code, report = self.check()
                self.assertEqual(code, 1)
                self.assertIn("remove_extra", {item["code"] for item in report["issues"]})
        self.review["purposes"][0]["classification"] = "unresolved"
        code, report = self.check()
        self.assertEqual(code, 1)
        self.assertIn("unresolved_purpose", {item["code"] for item in report["issues"]})

    def test_tampered_inventory_or_missing_basis_cannot_hide_changes(self):
        for basis in ("does-not-exist.md", "\0"):
            with self.subTest(basis=basis):
                self.review["purposes"][0]["basis"] = basis
                self.assertEqual(self.check()[0], 1)
        self.review["purposes"][0]["basis"] = str(self.repo / "basis.md")
        manifest_path = self.root / "evidence/manifest.json"
        altered = dict(self.manifest, changes=[])
        manifest_path.write_text(json.dumps(altered))
        code, report = self.check()
        self.assertEqual(code, 1)
        self.assertIn("inventory_mismatch", {item["code"] for item in report["issues"]})

    def test_omitted_files_need_explicit_reviewer_explanation(self):
        self.write("untracked asset", "not delivered\n")
        self.freeze("with-omission")
        self.manifest = json.loads((self.root / "with-omission/manifest.json").read_text())
        for name in ("manifest.json", "cumulative.diff"):
            (self.root / "evidence" / name).write_bytes((self.root / "with-omission" / name).read_bytes())
        code, report = self.check()
        self.assertEqual(code, 1)
        self.assertIn("unexplained_untracked", {item["code"] for item in report["issues"]})
        self.review["excluded_untracked"] = {
            path: "Reference material outside the delivered change"
            for path in self.manifest["omitted_untracked"]
        }
        self.assertEqual(self.check()[0], 0)

    def test_high_extra_reuses_cli_decision_and_requires_exact_scope(self):
        self.extra("high")
        code, report = self.check()
        self.assertEqual(code, 1)
        key = report["authorization_keys"]["feature"]
        project = self.root / "project.json"
        project.write_text(json.dumps(dict(version=1, name="demo", tasks=[dict(
            id="api", repo=str(self.repo), status="claimed", owner="writer", depends_on=[],
        )])))
        delivery = self.root / "delivery.json"
        delivery.write_text(json.dumps(dict(schema_version=1, name="demo", status="developing",
                                            control=dict(project=str(project)))))
        decision_args = [
            self.coord, "decide", "--project", project, "--id", "fix", "--task", "api",
            "--original", "Leave existing behavior", "--problem", "Confirmed severe corruption",
            "--choice", "Retain fix; review-scope:" + key, "--needs-approval",
        ]
        subprocess.run(decision_args, capture_output=True, check=True)
        self.review["purposes"][0]["decision_id"] = "fix"
        flags = ["--coord", self.coord, "--delivery", delivery, "--task", "api"]
        code, report = self.check(*flags)
        self.assertEqual(code, 1)
        self.assertIn("decision_pending", {item["code"] for item in report["issues"]})
        patch = self.root / "approval.json"
        patch.write_text(json.dumps(dict(approvals=[dict(
            id="approval", decision_id="fix", reviewer="user", at="2026-12-09",
            evidence="Explicit permission for this decision",
        )])))
        subprocess.run([
            self.coord, "delivery-update", "--delivery", delivery, "--patch", patch,
            "--expected-sha256", hashlib.sha256(delivery.read_bytes()).hexdigest(),
        ], capture_output=True, check=True)
        code, report = self.check(*flags)
        self.assertEqual(code, 0, report)
        self.review["purposes"][0]["purpose"] = "Also change another behavior"
        code, report = self.check(*flags)
        self.assertEqual(code, 1)
        self.assertIn("decision_scope_mismatch", {item["code"] for item in report["issues"]})

        self.review["purposes"][0]["purpose"] = "Deliver the confirmed behavior"
        self.review["candidate_tree"] = "0" * 40
        self.assertEqual(self.check(*flags)[0], 1)
        self.review["candidate_tree"] = self.manifest["candidate_tree"]
        patch.write_text(json.dumps(dict(approvals=[dict(
            id="approval", decision_id="fix", reviewer="user", at="2026-12-09",
            evidence="Withdrawn permission", status="revoked",
        )])))
        subprocess.run([
            self.coord, "delivery-update", "--delivery", delivery, "--patch", patch,
            "--expected-sha256", hashlib.sha256(delivery.read_bytes()).hexdigest(),
        ], capture_output=True, check=True)
        code, report = self.check(*flags)
        self.assertEqual(code, 1)
        self.assertIn("decision_pending", {item["code"] for item in report["issues"]})


if __name__ == "__main__":
    unittest.main()
