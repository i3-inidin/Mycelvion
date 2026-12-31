"""Tests what the workflows promise to branch protection and to the queue of runners."""

import re
import unittest
from pathlib import Path

WORKFLOWS = Path(__file__).resolve().parents[3] / ".github" / "workflows"


def text(name: str) -> str:
    """Return the text of a workflow."""
    return (WORKFLOWS / f"{name}.yml").read_text(encoding="utf-8")


class Result(unittest.TestCase):
    """Checks the job that stands for all others of the units workflow."""

    def test_it_needs_every_other_job(self) -> None:
        jobs = text("units").split("\njobs:\n")[1]
        names = re.findall(r"^  ([a-z-]+):$", jobs, re.MULTILINE)
        needs = re.search(r"^    needs: \[(.*)\]$", jobs.split("\n  result:\n")[1], re.MULTILINE)
        self.assertIsNotNone(needs)
        self.assertGreater(len(names), 5)
        self.assertEqual(sorted([*needs[1].split(", "), "result"]), sorted(names))


class Queue(unittest.TestCase):
    """Checks that a pull request never has two runs of a workflow at a time."""

    def test_a_newer_run_ends_the_one_before(self) -> None:
        group = "${{ github.workflow }}-${{ github.event.pull_request.number || github.sha }}"
        for path in WORKFLOWS.glob("*.yml"):
            workflow = path.read_text(encoding="utf-8")
            if "\n  pull_request:\n" in workflow and path.name != "acceptance.yml":
                with self.subTest(workflow=path.name):
                    self.assertIn(f"\n  group: {group}\n  cancel-in-progress: true\n", workflow)

    def test_the_acceptance_on_main_is_never_ended(self) -> None:
        # A pull request has one run at a time here, too. On main the runs wait for each other.
        group = "${{ github.workflow }}-${{ github.event.pull_request.number || github.ref }}"
        ends = "${{ github.event_name == 'pull_request' }}"
        self.assertIn(f"\n  group: {group}\n  cancel-in-progress: {ends}\n", text("acceptance"))


if __name__ == "__main__":
    unittest.main()
