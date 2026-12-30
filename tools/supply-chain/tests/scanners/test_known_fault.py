"""Checks with the real scanners that a known fault, a licence and an unread program are found.

A scanner that finds nothing looks the same as a repository without a fault.
"""

import struct
import tempfile
import unittest
from pathlib import Path

import policy
from scan import Result, Scan, judge_files, judge_packages, scanned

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


def look(file: str, content: bytes) -> tuple[list[str], Scan]:
    """Let the scanners look at a directory with one file and return the problems with it."""
    with tempfile.TemporaryDirectory() as name:
        place = Path(name)
        (place / file).write_bytes(content)
        scan = scanned(f"dir:{place}", "known", place)
    result = Result("known")
    judge_files(result, scan.files, [])
    judge_packages(result, scan, [])
    return result.problems, scan


class KnownFault(unittest.TestCase):
    """A package with a vulnerability that has been published, in the lock file of each language."""

    def check(self, file: str, content: str, fault: str, licence: str) -> None:
        """Look at one lock file; the fault has to stop the change and the licence has to be read."""
        problems, scan = look(file, content.encode())
        self.assertTrue(any(problem.startswith(fault) for problem in problems), problems)
        self.assertIn(licence, policy.licence_problems(scan.bill, {"AGPL-3.0-only"}, []))

    def test_go(self) -> None:
        module = "golang.org/x/text v0.14.0"
        self.check("go.mod", GO, f"{module}: CVE-2026-56852", f"{module}: BSD-3-Clause")

    def test_typescript(self) -> None:
        package = "lodash 4.17.20"
        self.check("pnpm-lock.yaml", PNPM, f"{package}: CVE-2021-23337", f"{package}: MIT")


class UnreadProgram(unittest.TestCase):
    """A program that does not say what it is made of, as in the image of an unknown program."""

    def test_the_smallest_program_for_linux(self) -> None:
        kind, start, header = 2, 0x400078, 64  # a program with one segment, which begins at its first byte
        program = struct.pack("<16sHHIQQQI", b"\x7fELF\x02\x01\x01", kind, 62, 1, start, header, 0, 0)
        program += struct.pack("<6H", header, 56, 1, header, 0, 0)
        program += struct.pack("<2I6Q", 1, 5, 0, 0x400000, 0x400000, 120, 120, 0x1000)
        problems, _ = look("program", program)
        self.assertEqual(len(problems), 1, problems)
        self.assertRegex(problems[0], "^/?program: ")


if __name__ == "__main__":
    unittest.main()
