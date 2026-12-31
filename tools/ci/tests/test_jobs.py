"""Tests how the affected units are shared between jobs and how a job reports them."""

import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

SCRIPTS = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(SCRIPTS))

import changed_units  # noqa: E402  (the scripts are no package)


class Jobs(unittest.TestCase):
    """Checks the shares of the jobs."""

    def share(self, efforts: dict[str, int]) -> list[dict[str, str]]:
        """Return the jobs for units with the given efforts in seconds."""
        with mock.patch.object(changed_units, "effort", efforts.__getitem__):
            return changed_units.jobs(sorted(efforts))

    def test_no_unit_needs_no_job(self) -> None:
        self.assertEqual(self.share({}), [])

    def test_a_few_units_share_one_job_named_after_them(self) -> None:
        jobs = self.share({"services/b": 40, "libs/a": 20})
        self.assertEqual(
            jobs, [{"name": "libs/a + services/b", "units": "libs/a services/b"}]
        )

    def test_every_unit_is_in_exactly_one_of_several_jobs_of_similar_length(self) -> None:
        efforts = {f"services/k{number:02}": 20 + number for number in range(40)}
        jobs = self.share(efforts)
        shares = [job["units"].split() for job in jobs]
        self.assertEqual(sorted(unit for share in shares for unit in share), sorted(efforts))
        lengths = [sum(efforts[unit] for unit in share) for share in shares]
        self.assertGreater(len(jobs), 1)
        self.assertLessEqual(max(lengths), changed_units.JOB_SECONDS + max(efforts.values()))
        self.assertLess(max(lengths) - min(lengths), max(efforts.values()))
        self.assertEqual(len({job["name"] for job in jobs}), len(jobs))

    def test_a_unit_that_takes_long_does_not_split(self) -> None:
        jobs = self.share({"services/long": 3 * changed_units.JOB_SECONDS})
        self.assertEqual([job["units"] for job in jobs], ["services/long"])


class Affected(unittest.TestCase):
    """Checks which units a change concerns."""

    NEEDS = {
        "libs/go-a": set(),
        "libs/ts-a": {"contracts/a.yaml"},
        "services/ts-b": {"libs/ts-a"},
        "services/ts-c": set(),
    }

    def concerned(self, *changed: str) -> set[str]:
        """Return the affected units of a small repository."""
        units = {unit: "go" if "go-" in unit else "typescript" for unit in self.NEEDS}
        with mock.patch.object(changed_units, "dependencies", self.NEEDS.__getitem__):
            return changed_units.affected(units, list(changed))

    def test_a_contract_concerns_its_units_and_what_is_built_on_them(self) -> None:
        self.assertEqual(self.concerned("contracts/a.yaml"), {"libs/ts-a", "services/ts-b"})
        self.assertEqual(self.concerned("contracts/b.yaml"), set())

    def test_the_tools_of_a_language_concern_all_its_units(self) -> None:
        typescript = {unit for unit in self.NEEDS if "ts-" in unit}
        self.assertEqual(self.concerned("tools/typescript/pnpm-lock.yaml"), typescript)
        self.assertEqual(self.concerned(".nvmrc"), typescript)
        self.assertEqual(self.concerned(".go-version"), {"libs/go-a"})

    def test_a_document_beside_a_unit_concerns_nothing(self) -> None:
        documents = ["libs/go-a/README.md", "services/ts-c/CHANGELOG.md", "contracts/README.md"]
        others = ["libs/go-a/a.go", "services/ts-c/src/texts/help.md", "libs/go-a/README.md.go"]
        told = mock.Mock(stdout="\n".join(documents + others))
        with mock.patch.object(changed_units.subprocess, "run", return_value=told):
            self.assertEqual(changed_units.changed_files("a"), others)


class Images(unittest.TestCase):
    """Checks which images a change needs."""

    def test_files_that_another_unit_gives_out_are_in_its_image(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            for unit, description in (
                ("k01-access", "{}"), ("k01-web", '{"served_by": "k01-access"}'), ("k02-identity", "{}"),
            ):  # fmt: skip
                place = Path(directory, "services", unit)
                place.mkdir(parents=True)
                (place / "unit.json").write_text(description, encoding="utf-8")
            with mock.patch.object(changed_units, "ROOT", Path(directory)):
                needed = [
                    changed_units.images(units)
                    for units in (
                        ["libs/ts-problem", "services/k01-web"],
                        ["services/k02-identity", "services/k01-web", "services/k01-access"],
                    )
                ]
        self.assertEqual(
            needed, [["services/k01-access"], ["services/k01-access", "services/k02-identity"]]
        )


@unittest.skipIf(os.name == "nt", "the scripts of CI need bash")
class Checks(unittest.TestCase):
    """Runs check-units.sh with a stand-in for the checks of a language."""

    def run_units(self, *units: str) -> subprocess.CompletedProcess[str]:
        """Check units, of which those with "bad" in their name fail."""
        with tempfile.TemporaryDirectory() as directory:
            scripts = Path(directory) / "tools" / "ci"
            scripts.mkdir(parents=True)
            shutil.copy(SCRIPTS / "check-units.sh", scripts)
            language = scripts / "check-test.sh"
            language.write_text(
                '#!/usr/bin/env bash\necho "checking $1"\ncase "$1" in *bad*) exit 1 ;; esac\n',
                encoding="utf-8",
            )
            language.chmod(0o755)
            command = [str(scripts / "check-units.sh"), "test", *units]
            return subprocess.run(command, capture_output=True, text=True, check=False)

    def test_units_without_a_fault_pass(self) -> None:
        result = self.run_units("libs/a", "libs/b")
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(result.stdout.count("passed"), 2)

    def test_a_fault_fails_the_job_and_the_next_units_are_checked(self) -> None:
        result = self.run_units("libs/bad", "libs/b", "services/bad")
        self.assertEqual(result.returncode, 1)
        self.assertIn("checking services/bad", result.stdout)
        self.assertIn("::error::failed: libs/bad services/bad", result.stdout)
        self.assertRegex(result.stdout, r"FAILED\s+libs/bad")
        self.assertRegex(result.stdout, r"passed\s+libs/b")


if __name__ == "__main__":
    unittest.main()
