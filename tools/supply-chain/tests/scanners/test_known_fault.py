"""Checks with the real scanners that a known fault and a licence are found.

A scanner that finds nothing looks the same as a repository without a fault.
"""

import tempfile
import unittest
from pathlib import Path

import policy
from scan import judged, scanned

GO = "module example.org/known\n\ngo 1.27.0\n\nrequire golang.org/x/text v0.14.0\n"
# pnpm can write what it needs itself into a first document. A reader that stops there finds no fault.
PNPM = """---
lockfileVersion: '9.0'
importers: {.: {packageManagerDependencies: {pnpm: {specifier: 12.31.0, version: 12.31.0}}}}
packages: {pnpm@12.31.0: {}}
snapshots: {pnpm@12.31.0: {}}
---
lockfileVersion: '9.0'
importers: {.: {devDependencies: {lodash: {specifier: 4.17.20, version: 4.17.20}}}}
packages: {lodash@4.17.20: {}}
snapshots: {lodash@4.17.20: {}}
"""


class KnownFault(unittest.TestCase):
    """A package with a vulnerability that has been published, in the lock file of each language."""

    def check(self, file: str, content: str, fault: str, licence: str) -> None:
        """Look at one lock file; the fault has to stop the change and the licence has to be read."""
        with tempfile.TemporaryDirectory() as name:
            place = Path(name)
            (place / file).write_text(content, encoding="utf-8")
            bill, report = scanned(f"dir:{place}", "known", place)
        problems = judged("repository", "known", bill, report, []).problems
        self.assertTrue(any(problem.startswith(fault) for problem in problems), problems)
        self.assertIn(licence, policy.licence_problems(bill, {"AGPL-3.0-only"}, []))

    def test_go(self) -> None:
        module = "golang.org/x/text v0.14.0"
        self.check("go.mod", GO, f"{module}: CVE-2026-56852", f"{module}: BSD-3-Clause")

    def test_typescript(self) -> None:
        package = "lodash 4.17.20"
        self.check("pnpm-lock.yaml", PNPM, f"{package}: CVE-2021-23337", f"{package}: MIT")


if __name__ == "__main__":
    unittest.main()
