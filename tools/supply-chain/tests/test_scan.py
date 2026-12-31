"""Tests what the scan makes of the reports of the scanners."""

import datetime
import unittest

import policy
from scan import Result, judge_files, missing_content, needs_nothing, packages
from targets import programs_of

FILE = {"type": "file", "name": "/etc/passwd"}
MODULE = {"type": "library", "name": "golang.org/x/text", "purl": "pkg:golang/golang.org/x/text@v0.45.0"}
PACKAGE = {"type": "library", "name": "react", "purl": "pkg:npm/react@19.3.1"}
SYSTEM = {"type": "library", "name": "tzdata", "purl": "pkg:deb/debian/tzdata@2026b"}
UNREAD = "no package identified in executable file"


class Bills(unittest.TestCase):
    """What a bill of materials says about an image."""

    def test_single_files_are_no_packages(self) -> None:
        self.assertEqual(packages({"components": [FILE, MODULE, SYSTEM]}), 2)
        self.assertEqual(packages({}), 0)

    def test_an_image_of_ours_names_what_its_program_is_built_from(self) -> None:
        self.assertEqual(missing_content("services/k19-token", {"components": [FILE, MODULE]}), [])
        self.assertEqual(len(missing_content("services/k19-token", {"components": [FILE, SYSTEM]})), 1)
        self.assertEqual(missing_content("postgres:18@sha256:00", {"components": [SYSTEM]}), [])

    def test_an_image_also_names_what_the_files_it_gives_out_are_built_from(self) -> None:
        problems = missing_content("services/k01-access", {"components": [MODULE]})
        self.assertEqual(len(problems), 1)
        self.assertIn("services/k01-web", problems[0])
        self.assertEqual(missing_content("services/k01-access", {"components": [MODULE, PACKAGE]}), [])


class UnreadFiles(unittest.TestCase):
    """Programs of an image that nobody knows the parts of."""

    def look(self, target: str, *paths: str, valid: tuple[policy.Accepted, ...] = ()) -> Result:
        """Return the result for an image with unread programs, and with one that was read."""
        files = [{"location": {"path": path}, "unknowns": [UNREAD]} for path in paths]
        result = Result(target)
        judge_files(result, [*files, {"location": {"path": "/bin/known"}}], list(valid))
        return result

    def test_an_unread_program_is_a_problem_in_an_image_that_nobody_has_listed(self) -> None:
        problems = self.look("new:1.0", "/new", "/bin/tool").problems
        self.assertEqual(problems, [f"/new: {UNREAD}", f"/bin/tool: {UNREAD}"])
        self.assertEqual(self.look("new:1.0").problems, [])

    def test_an_entry_accepts_them_for_a_time_and_says_how_many(self) -> None:
        entry = policy.Accepted("new:", "links to a shell", datetime.date(2027, 2, 15), path="/bin/*")
        result = self.look("new:1.0", "/new", "/bin/a", "/bin/b", valid=(entry,))
        self.assertEqual(result.problems, [f"/new: {UNREAD}"])
        self.assertEqual(result.accepted, ["/bin/*, 2 files, until 2027-02-15: links to a shell"])

    def test_a_lock_file_explains_one_program(self) -> None:
        name, source = next(iter(policy.sources().items()))
        self.assertEqual(self.look(name, source["file"]).problems, [])
        self.assertEqual(len(self.look(name, source["file"], "/other").problems), 1)

    def test_a_lock_file_without_packages_is_right_only_if_the_package_needs_none(self) -> None:
        self.assertTrue(needs_nothing("/libs/ts-problem/pnpm-lock.yaml"))
        # It uses another library of ours, and nothing else.
        self.assertTrue(needs_nothing("/libs/ts-contract/pnpm-lock.yaml"))
        self.assertFalse(needs_nothing("/tools/typescript/pnpm-lock.yaml"))
        self.assertFalse(needs_nothing("/libs/go-wire/go.mod"))
        self.assertEqual(self.look("repository", "/libs/ts-problem/pnpm-lock.yaml").problems, [])
        self.assertEqual(len(self.look("repository", "/tools/typescript/pnpm-lock.yaml").problems), 1)

    def test_every_lock_file_belongs_to_a_pinned_image(self) -> None:
        pinned = {image.split("@")[0] for image in programs_of("HEAD")}
        self.assertLessEqual(set(policy.sources()), pinned)


if __name__ == "__main__":
    unittest.main()
