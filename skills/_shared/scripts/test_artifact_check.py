import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


SCRIPT = Path(__file__).with_name("artifact_check.py")


class ArtifactCheckTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.base = Path(temp.name)
        self.root = self.base / "delivery"
        self.root.mkdir()
        self.before = self.base / "before.json"

    def run_check(self, command, *args):
        return subprocess.run(
            [sys.executable, "-B", str(SCRIPT), command, "--root", str(self.root), *args],
            capture_output=True, text=True,
        )

    def test_delta_reports_new_root_file_external_link_and_runtime_as_advice(self):
        (self.root / "old-dump.json").write_text("{}")
        repo = self.root / "repos" / "frontend"
        repo.mkdir(parents=True)
        snapshot = self.run_check("snapshot", "--watch", "repos/frontend/node_modules")
        self.assertEqual(0, snapshot.returncode, snapshot.stderr)
        self.before.write_text(snapshot.stdout)
        (self.root / "new-dump.json").write_text("{}")
        (self.root / ".runtime" / "test" / "001").mkdir(parents=True)
        (repo / "node_modules").symlink_to(self.base, target_is_directory=True)
        result = self.run_check("check", "--before", str(self.before))
        self.assertEqual(0, result.returncode, result.stderr)
        findings = json.loads(result.stdout)["advisories"]
        self.assertEqual({
            ("unexpected_root", "new-dump.json"),
            ("remaining_runtime", ".runtime/test/001"),
            ("external_link", "repos/frontend/node_modules"),
        }, {(row["code"], row["path"]) for row in findings})
        self.assertEqual(str(self.base.resolve()), next(
            row["target"] for row in findings if row["code"] == "external_link"
        ))

    def test_required_paths_are_checked_even_without_changes(self):
        (self.root / "validation").mkdir()
        evidence = self.root / "validation" / "run.log"
        evidence.write_text("real result")
        outside = self.base / "outside.log"
        outside.write_text("real result")
        (evidence.parent / "external.log").symlink_to(outside)
        snapshot = self.run_check("snapshot")
        self.assertEqual(0, snapshot.returncode, snapshot.stderr)
        self.before.write_text(snapshot.stdout)
        result = self.run_check(
            "check", "--before", str(self.before), "--required", "validation/external.log",
            "--required", "validation/missing.log", "--sha256", "validation/run.log", "0" * 64,
        )
        self.assertEqual(1, result.returncode, result.stderr)
        self.assertEqual({"required_outside", "required_unreadable", "digest_mismatch"},
                         {row["code"] for row in json.loads(result.stdout)["blockers"]})
        result = self.run_check("check", "--changed", "validation/run.log",
                                "--sha256", "validation/run.log",
                                hashlib.sha256(evidence.read_bytes()).hexdigest())
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual([], json.loads(result.stdout)["blockers"])

    def test_explicit_delta_does_not_traverse_link_parents(self):
        outside = self.base / "outside"
        outside.mkdir()
        (outside / "result.log").write_text("external")
        (self.root / "validation").symlink_to(outside, target_is_directory=True)
        result = self.run_check("check", "--changed", "validation/result.log")
        self.assertEqual(0, result.returncode, result.stderr)
        findings = json.loads(result.stdout)["advisories"]
        self.assertEqual(["external_link"], [row["code"] for row in findings])
        self.assertEqual(str(outside.resolve()), findings[0]["target"])
