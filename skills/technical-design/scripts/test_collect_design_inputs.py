import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


SCRIPT = Path(__file__).with_name("collect_design_inputs.py")


class CollectDesignInputsTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve()
        self.repo = self.root / "business repo"
        self.repo.mkdir()
        self.git("init", "-q", "-b", "design-baseline")
        self.git("-c", "user.name=Test", "-c", "user.email=test@example.invalid",
                 "commit", "-q", "--allow-empty", "-m", "baseline")

    def git(self, *args):
        return subprocess.check_output(["git", "-C", str(self.repo), *args], text=True).strip()

    def collect(self, *args):
        return subprocess.run(
            [sys.executable, "-B", str(SCRIPT), *args],
            cwd=self.root, capture_output=True, text=True,
        )

    def test_collects_repo_and_exact_file_bytes(self):
        (self.repo / "untracked").write_text("local changes")
        design = self.root / "design.md"
        design.write_bytes(b"design\r\n")
        evidence = self.root / "contract.md"
        evidence.write_bytes(b"contract\n")
        result = self.collect("--repo", self.repo.name, "--design", design.name,
                              "--evidence", evidence.name)
        self.assertEqual(result.returncode, 0, result.stderr)
        data = json.loads(result.stdout)
        self.assertEqual(data["repositories"], [{
            "path": str(self.repo), "branch": "design-baseline",
            "commit": self.git("rev-parse", "HEAD"), "dirty": True,
        }])
        for entry, path in [(data["design"], design), (data["evidence"][0], evidence)]:
            self.assertEqual(entry, {
                "path": str(path), "sha256": hashlib.sha256(path.read_bytes()).hexdigest(),
            })

    def test_distinguishes_clean_detached_head(self):
        self.git("switch", "-q", "--detach")
        result = self.collect("--repo", str(self.repo))
        self.assertEqual(result.returncode, 0, result.stderr)
        repo = json.loads(result.stdout)["repositories"][0]
        self.assertIsNone(repo["branch"])
        self.assertEqual(repo["commit"], self.git("rev-parse", "HEAD"))
        self.assertFalse(repo["dirty"])

    def test_rejects_incomplete_collection_without_partial_json(self):
        result = self.collect("--repo", self.repo.name, "--evidence", "missing.md")
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertIn("missing.md", result.stderr)
        self.assertEqual(result.stdout, "")

    def test_rejects_parent_repository_fallback(self):
        child = self.repo / "subdir"
        child.mkdir()
        result = self.collect("--repo", str(child))
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertIn("worktree root", result.stderr)

    def test_rejects_unborn_head(self):
        self.git("switch", "-q", "--orphan", "unborn")
        result = self.collect("--repo", self.repo.name)
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertIn("no commit", result.stderr)


if __name__ == "__main__":
    unittest.main()
