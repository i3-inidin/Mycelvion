"""Tests what the scan reads from a bill of materials."""

import unittest

from scan import missing_content, packages

FILE = {"type": "file", "name": "/etc/passwd"}
MODULE = {"type": "library", "name": "golang.org/x/text", "purl": "pkg:golang/golang.org/x/text@v0.45.0"}
SYSTEM = {"type": "library", "name": "tzdata", "purl": "pkg:deb/debian/tzdata@2026b"}


class Bills(unittest.TestCase):
    """What a bill of materials says about an image."""

    def test_single_files_are_no_packages(self) -> None:
        self.assertEqual(packages({"components": [FILE, MODULE, SYSTEM]}), 2)
        self.assertEqual(packages({}), 0)

    def test_an_image_of_ours_names_what_its_program_is_built_from(self) -> None:
        self.assertEqual(missing_content("services/k19-token", {"components": [FILE, MODULE]}), [])
        self.assertEqual(len(missing_content("services/k19-token", {"components": [FILE, SYSTEM]})), 1)
        self.assertEqual(missing_content("postgres:18@sha256:00", {"components": [SYSTEM]}), [])


if __name__ == "__main__":
    unittest.main()
