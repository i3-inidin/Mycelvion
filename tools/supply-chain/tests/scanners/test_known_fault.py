"""Checks with the real scanners that a known fault and a licence are found.

A scanner that finds nothing looks the same as a repository without a fault.
"""

import tempfile
import unittest
from pathlib import Path

import policy
from scan import judged, scanned

MODULE = "golang.org/x/text"
LOCKED = f"module example.org/known\n\ngo 1.27.0\n\nrequire {MODULE} v0.14.0\n"


class KnownFault(unittest.TestCase):
    """A module with a vulnerability that has been published."""

    def test_the_fault_stops_the_change_and_the_licence_is_read(self) -> None:
        with tempfile.TemporaryDirectory() as name:
            place = Path(name)
            (place / "go.mod").write_text(LOCKED, encoding="utf-8")
            bill, report = scanned(f"dir:{place}", "known", place)
        problems = judged("repository", "known", bill, report, []).problems
        self.assertTrue(any(f"{MODULE} v0.14.0: CVE-2026-56852" in problem for problem in problems), problems)
        refused = policy.licence_problems(bill, {"MIT"}, [])
        self.assertEqual(refused, [f"{MODULE} v0.14.0: BSD-3-Clause"])


if __name__ == "__main__":
    unittest.main()
