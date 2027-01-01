"""Tests which commit CI compares a change with."""

import subprocess
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).resolve().parent.parent / "base.sh"


class Base(unittest.TestCase):
    """Checks the base in a repository in which main went on after a pull request was opened."""

    def setUp(self) -> None:
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.git("init", "--quiet", "--initial-branch=main")
        self.commit("first")
        self.git("switch", "--quiet", "--create", "change")
        self.commit("change")
        self.git("switch", "--quiet", "main")
        self.newest = self.commit("other")

    def git(self, *arguments: str) -> str:
        """Run git in the repository and return what it prints."""
        author = ["-c", "user.name=test", "-c", "user.email=test@example.org"]
        command = ["git", *author, "-c", "commit.gpgsign=false", *arguments]
        result = subprocess.run(command, cwd=self.root, check=True, capture_output=True, text=True)
        return result.stdout.strip()

    def commit(self, name: str) -> str:
        """Commit a file with a name and return the commit."""
        (self.root / name).write_text(name, encoding="utf-8")
        self.git("add", name)
        self.git("commit", "--quiet", "--message", name)
        return self.git("rev-parse", "HEAD")

    def base(self, event: str, before: str) -> subprocess.CompletedProcess[str]:
        """Run the script for an event."""
        command = ["bash", str(SCRIPT), event, before]
        return subprocess.run(command, cwd=self.root, capture_output=True, text=True, check=False)

    def test_a_pull_request_is_compared_with_the_main_it_is_merged_into(self) -> None:
        self.git("merge", "--quiet", "--no-ff", "--message", "merge", "change")
        base = self.base("pull_request", "the head before the push")
        self.assertEqual((base.returncode, base.stdout.strip()), (0, self.newest))
        changed = self.git("diff", "--name-only", self.newest, "HEAD")
        self.assertEqual(changed, "change", "what others merged is no change of the pull request")

    def test_without_a_merge_commit_there_is_no_answer(self) -> None:
        base = self.base("pull_request", "")
        self.assertEqual((base.returncode, base.stdout), (1, ""))

    def test_on_main_it_is_the_commit_before_the_push(self) -> None:
        self.assertEqual(self.base("push", "before").stdout, "before\n")


if __name__ == "__main__":
    unittest.main()
