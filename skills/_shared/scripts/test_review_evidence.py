import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


SCRIPT = Path(__file__).with_name("review_evidence.py")


class ReviewEvidenceFixture(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.repo = self.root / "repo"
        self.repo.mkdir()
        self.git("init", "-q")
        self.git("config", "user.name", "Test")
        self.git("config", "user.email", "test@example.com")
        self.git("config", "commit.gpgsign", "false")
        self.write("original", "base\n")
        self.write("removed", "old\n")
        self.git("add", ".")
        self.git("commit", "-qm", "base")
        self.base = self.git("rev-parse", "HEAD").decode().strip()

    def git(self, *args):
        return subprocess.check_output(["git", "-C", self.repo, *args])

    def write(self, name, value):
        (self.repo / name).write_text(value)

    def freeze(self, out, *flags, ok=True):
        result = subprocess.run(
            [sys.executable, "-B", SCRIPT, "--repo", self.repo, "--base", self.base,
             "--out", self.root / out, *flags],
            capture_output=True, text=True,
        )
        self.assertEqual(result.returncode == 0, ok, result.stderr)
        return result

    def patch_flags(self, role, patch):
        return [f"--{role}-patch", patch, f"--{role}-sha256",
                hashlib.sha256(patch.read_bytes()).hexdigest()]


class ReviewEvidenceTest(ReviewEvidenceFixture):
    def test_worktree_and_replay_reconstruct_same_patches_without_editing_index(self):
        self.write("original", "previously approved\n")
        self.freeze("approved")
        approved = self.root / "approved/cumulative.diff"
        self.write("original", "staged\n")
        self.write("new staged", "staged addition\n")
        self.git("add", "original", "new staged")
        index = self.repo / ".git/index"
        original_index = index.read_bytes()
        self.write("original", "current\n")
        self.write("new exact[1]", "explicit inclusion\n")
        self.write("new exact1", "leave out\n")
        (self.repo / "removed").unlink()
        os.symlink("missing", self.repo / "symlink")
        previous = self.patch_flags("previous", approved)
        self.freeze("worktree", *previous, "--include", "new exact[1]", "--include", "symlink")

        out = self.root / "worktree"
        data = json.loads((out / "manifest.json").read_text())
        cumulative = (out / "cumulative.diff").read_bytes()
        incremental = (out / "incremental.diff").read_bytes()
        self.assertIn(b"-base\n+current\n", cumulative)
        self.assertIn(b"-previously approved\n+current\n", incremental)
        self.assertIn(b"new staged", cumulative)
        self.assertIn(b"deleted file mode", cumulative)
        self.assertIn(b"120000", cumulative)
        self.assertIn(b"new exact[1]", cumulative)
        self.assertNotIn(b"new exact1", cumulative)
        self.assertEqual(data["omitted_untracked"], ["new exact1"])
        self.assertEqual(index.read_bytes(), original_index)
        self.freeze("replay", *previous, *self.patch_flags("candidate", out / "cumulative.diff"))
        self.assertEqual((self.root / "replay/incremental.diff").read_bytes(), incremental)
        self.assertEqual(json.loads((self.root / "replay/manifest.json").read_text())["candidate_tree"],
                         data["candidate_tree"])

    def test_invalid_anchor_and_output_never_create_evidence(self):
        self.freeze("original")
        path = self.root / "original/cumulative.diff"
        args = ["--previous-patch", path, "--previous-sha256", "0" * 64]
        self.assertIn("SHA-256", self.freeze("bad", *args, ok=False).stderr)
        self.assertFalse((self.root / "bad").exists())
        self.assertIn("exists", self.freeze("original", ok=False).stderr)
        self.assertIn("outside", self.freeze(self.repo / "output", ok=False).stderr)
        self.assertFalse((self.repo / "output").exists())

    def test_validation_preserves_failure_and_separates_scope_and_mismatched_evidence(self):
        self.freeze("initial")
        tree = json.loads((self.root / "initial/manifest.json").read_text())["candidate_tree"]
        (self.root / "test.log").write_text("test evidence\n")
        rows = [
            dict(name="checks", kind="test", mode="run", tree=tree, exit=1,
                 counts={"pass": 8, "fail": 1, "skip": 3}, evidence="test.log",
                 comparison_tree="a" * 40, exception="pending"),
            dict(name="reused tests", kind="test", mode="reused", tree=tree, exit=0,
                 counts={"pass": 2}, evidence="test.log", equivalence="test.log"),
            dict(name="report", kind="tool", mode="run", tree=tree, exit=0, evidence="test.log"),
            dict(name="unexpected source", kind="build", mode="run", tree="b" * 40,
                 exit=0, evidence="test.log"),
            dict(name="deployment", kind="integration", mode="not_run"),
        ]
        check_file = self.root / "checks.json"
        check_file.write_text(json.dumps(rows))
        self.freeze("verified", "--checks", check_file)
        report = json.loads((self.root / "verified/manifest.json").read_text())["checks"]
        self.assertEqual([row["result"] for row in report], [
            "failed", "passed", "recorded", "unverified", "not_run",
        ])
        self.assertEqual(report[0]["counts"]["skip"], 3)
        self.assertEqual(report[0]["exception"], "pending")
        self.assertEqual(report[0]["comparison_tree"], "a" * 40)
        self.assertEqual(report[1]["mode"], "reused")
        self.assertEqual(report[2]["exit"], 0)
        self.assertIn("candidate", report[3]["reason"])

    def test_inventory_covers_separate_hunks_binary_and_mode_changes(self):
        self.write("original", "".join(f"line {i}\n" for i in range(20)))
        self.git("add", ".")
        self.git("commit", "-qm", "separated changes baseline")
        self.base = self.git("rev-parse", "HEAD").decode().strip()
        content = (self.repo / "original").read_text()
        self.write("original", content.replace("line 1\n", "changed 1\n").replace("line 18\n", "changed 18\n"))
        os.chmod(self.repo / "removed", 0o755)
        (self.repo / "binary\tasset").write_bytes(b"\0binary\n")
        self.freeze("inventory", "--include", "binary\tasset")
        manifest = json.loads((self.root / "inventory/manifest.json").read_text())
        inventory = manifest.get("changes", [])
        self.assertEqual(len(inventory), 4, inventory)
        self.assertEqual([item["kind"] for item in inventory], ["file", "hunk", "hunk", "file"])
        self.assertEqual([item["path"] for item in inventory],
                         ["binary\tasset", "original", "original", "removed"])
        self.assertEqual(len({item["id"] for item in inventory}), 4)
        self.freeze("same", "--include", "binary\tasset")
        self.assertEqual(json.loads((self.root / "same/manifest.json").read_text())["changes"], inventory)


if __name__ == "__main__":
    unittest.main()
