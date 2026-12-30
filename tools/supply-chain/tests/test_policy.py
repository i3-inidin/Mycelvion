"""Tests which findings and licences stop a change."""

import datetime
import unittest

import policy

TODAY = datetime.date(2027, 1, 15)
LATER = datetime.date(2027, 2, 15)


def match(severity: str, *fixed: str, place: str = "/go.mod", exploited: bool = False) -> dict:
    """Return one match of a report of grype."""
    return {
        "vulnerability": {
            "id": "GHSA-1", "severity": severity,
            "fix": {"state": "fixed" if fixed else "not-fixed", "versions": list(fixed)},
            "knownExploited": [{"cve": "CVE-2026-1"}] if exploited else [],
        },
        "relatedVulnerabilities": [{"id": "CVE-2026-1"}],
        "artifact": {"name": "parser", "version": "1.0", "locations": [{"path": place}]},
    }  # fmt: skip


def found(*matches: dict, target: str = "repository") -> list[policy.Finding]:
    """Return the findings of a report with some matches."""
    return policy.findings(target, {"matches": list(matches)})


def component(name: str, *licences: dict, kind: str = "golang") -> dict:
    """Return a component of a bill of materials."""
    return {"name": name, "version": "1.0", "purl": f"pkg:{kind}/{name}@1.0", "licenses": list(licences)}


class Vulnerabilities(unittest.TestCase):
    """What a finding does to a change."""

    def test_a_fault_with_a_way_out_stops_from_high_on(self) -> None:
        stops = {name: found(match(name, "1.1"))[0].stops for name in ("Critical", "High", "Medium", "Low")}
        self.assertEqual(stops, {"Critical": True, "High": True, "Medium": False, "Low": False})

    def test_a_fault_nobody_has_rated_yet_counts_as_high(self) -> None:
        self.assertTrue(found(match("Unknown", "1.1"))[0].stops)

    def test_a_fault_without_a_way_out_is_listed_unless_it_is_exploited(self) -> None:
        self.assertFalse(found(match("Critical"))[0].stops)
        self.assertTrue(found(match("Low", exploited=True))[0].stops)

    def test_a_package_in_several_places_is_one_finding_with_the_name_of_the_cve(self) -> None:
        findings = found(match("High", "1.1", place="/b/go.mod"), match("High", "1.1", place="/a/go.mod"))
        text = "parser 1.0: CVE-2026-1, rated high, fixed in 1.1 (/a/go.mod, /b/go.mod)"
        self.assertEqual([str(finding) for finding in findings], [text])


class Exceptions(unittest.TestCase):
    """Entries of exceptions.toml."""

    def entry(self, **changes: object) -> dict:
        """Return a valid entry with some changes."""
        return {"target": "nats:", "names": ["CVE-2026-1"], "reason": "never called", "until": LATER, **changes}

    def accepted(self, kind: str = "vulnerability", **changes: object) -> policy.Accepted:
        """Return what the rules make of a valid entry."""
        valid, faulty, remarks = policy.accepted({kind: [self.entry(**changes)]}, TODAY)
        self.assertEqual((faulty, remarks, len(valid[kind])), ([], [], 1))
        return valid[kind][0]

    def test_an_entry_covers_its_finding_in_its_target(self) -> None:
        entry = self.accepted()
        self.assertTrue(entry.covers(found(match("High", "1.1"), target="nats:2.0")[0]))
        self.assertFalse(entry.covers(found(match("High", "1.1"), target="postgres:18")[0]))

    def test_an_entry_for_a_file_covers_only_what_is_nowhere_else(self) -> None:
        entry = self.accepted(names=[], path="/bin/tool")
        inside, beside = match("High", "1.1", place="/bin/tool"), match("High", "1.1", place="/lib/other")
        self.assertTrue(entry.covers(found(inside, target="nats:2.0")[0]))
        self.assertFalse(entry.covers(found(inside, beside, target="nats:2.0")[0]))

    def test_an_entry_for_unread_files_covers_what_its_path_describes(self) -> None:
        entry = self.accepted("unread", names=[], path="/lib/vectors/*")
        self.assertTrue(entry.explains("nats:2.0", "/lib/vectors/fast.so"))
        self.assertFalse(entry.explains("nats:2.0", "/lib/other.so"))
        self.assertFalse(entry.explains("postgres:18", "/lib/vectors/fast.so"))

    def test_an_entry_ends(self) -> None:
        entries = {"vulnerability": [self.entry(until=datetime.date(2027, 1, 14))]}
        valid, faulty, remarks = policy.accepted(entries, TODAY)
        self.assertEqual((valid["vulnerability"], faulty, len(remarks)), ([], [], 1))

    def test_an_entry_needs_a_reason_an_early_end_and_one_way_to_say_what_it_covers(self) -> None:
        for kind, change in (
            ("vulnerability", {"reason": " "}),
            ("vulnerability", {"until": datetime.date(2027, 6, 1)}),
            ("vulnerability", {"path": "/bin/tool"}),
            ("vulnerability", {"names": []}),
            ("unread", {}),
        ):
            with self.subTest(kind=kind, change=change):
                valid, faulty, _ = policy.accepted({kind: [self.entry(**change)]}, TODAY)
                self.assertEqual((valid[kind], len(faulty)), ([], 1))


class Licences(unittest.TestCase):
    """Licences of dependencies."""

    def problems(self, *components: dict, entries: tuple[dict, ...] = ()) -> list[str]:
        """Return the problems if only two licences are allowed."""
        return policy.licence_problems({"components": list(components)}, {"MIT", "BSD-3-Clause"}, entries)

    def test_every_licence_of_a_package_must_be_allowed(self) -> None:
        mit, other = {"license": {"id": "MIT"}}, {"license": {"id": "BUSL-1.1"}}
        self.assertEqual(self.problems(component("one", mit)), [])
        self.assertEqual(self.problems(component("two", mit, other)), ["two 1.0: BUSL-1.1"])
        self.assertEqual(self.problems(component("three")), ["three 1.0: names no licence"])

    def test_expressions_may_leave_a_choice(self) -> None:
        cases = {
            "MIT OR SSPL-1.0": True,
            "SSPL-1.0 OR (MIT AND BSD-3-Clause)": True,
            "MIT AND SSPL-1.0": False,
            "(MIT OR SSPL-1.0) AND SSPL-1.0": False,
            "MIT WITH LLVM-exception": True,
        }
        for expression, expected in cases.items():
            with self.subTest(expression=expression):
                self.assertEqual(policy.permitted(expression, {"MIT", "BSD-3-Clause"}), expected)

    def test_an_unknown_text_needs_a_person_who_read_it(self) -> None:
        unknown = component("one", {"license": {"name": "sha256:ab"}})
        read = {"package": "one", "text": "sha256:ab", "licence": "MIT", "reason": "read"}
        self.assertEqual(self.problems(unknown), ["one 1.0: sha256:ab"])
        self.assertEqual(self.problems(unknown, entries=(read,)), [])
        self.assertEqual(self.problems(unknown, entries=({**read, "text": "sha256:cd"},)), ["one 1.0: sha256:ab"])

    def test_one_package_may_have_a_licence_that_is_not_in_the_list(self) -> None:
        entry = {"package": "one", "licence": "BlueOak-1.0.0", "reason": "only a tool"}
        oak, other = {"license": {"id": "BlueOak-1.0.0"}}, {"license": {"id": "BUSL-1.1"}}
        self.assertEqual(self.problems(component("one", oak), entries=(entry,)), [])
        self.assertEqual(self.problems(component("two", oak), entries=(entry,)), ["two 1.0: BlueOak-1.0.0"])
        self.assertEqual(self.problems(component("one", oak, other), entries=(entry,)), ["one 1.0: BUSL-1.1"])

    def test_our_own_modules_and_what_other_tools_check_are_left_out(self) -> None:
        own = component("github.com/i3-inidin/Mycelvion/libs/go-wire")
        self.assertEqual(self.problems(own, component("ring", kind="cargo"), component("base-files", kind="deb")), [])


class Files(unittest.TestCase):
    """The files the rules come from."""

    def test_the_files_can_be_read(self) -> None:
        self.assertIn("AGPL-3.0-only", policy.allowed_licences())
        entries = policy.exceptions()
        self.assertLessEqual(set(entries), {"licence", *policy.NEEDS})
        for entry in entries["licence"]:
            self.assertLessEqual({"target", "package", "licence", "reason"}, set(entry))


if __name__ == "__main__":
    unittest.main()
