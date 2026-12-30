"""Tests what the version of a changed contract has to say."""

import compatibility
from installation import COMMON, TEXT, Installation, common, events, shared

DATA = {"type": "object", "required": ["key"], "properties": {"key": shared("Id")}}
LOOSER = {**DATA, "required": []}
MORE = {**DATA, "properties": {**DATA["properties"], "note": TEXT}}
FILE, NAME = "k18-events.asyncapi.yaml", "k18.events.v1"
PLACE = "k18.key.rotated on mycelvion.k18.keys.data"


class Versions(Installation):
    """The rules of the interface catalogue, section 2."""

    def test_a_breaking_change_to_a_draft_raises_the_minor_version(self) -> None:
        for version, missing in (("0.1.0", True), ("0.1.1", True), ("0.2.0", False), ("1.0.0", False)):
            with self.subTest(version=version):
                result = self.compare({FILE: events(DATA)}, {FILE: events(LOOSER, version)})[NAME]
                self.assertEqual(result.breaking, [f"{PLACE}.key: is no longer required"])
                self.assertEqual("needs version 0.2.0" in result.problem, missing)

    def test_a_compatible_change_may_keep_the_version(self) -> None:
        result = self.compare({FILE: events(DATA)}, {FILE: events(MORE)})[NAME]
        self.assertEqual((result.breaking, result.problem, result.note), ([], "", "compatible, same version"))

    def test_a_contract_that_did_not_change_is_not_named(self) -> None:
        self.assertEqual(self.compare({FILE: events(DATA)}, {FILE: events(DATA)}), {})

    def test_a_breaking_change_after_1_0_is_a_contract_beside_the_old_one(self) -> None:
        old = {FILE: events(DATA, "1.2.0")}
        for version in ("1.3.0", "2.0.0"):
            with self.subTest(version=version):
                problem = self.compare(old, {FILE: events(LOOSER, version)})[NAME].problem
                self.assertIn("add the contract as .v2", problem)
        second = {"k18-events-2.asyncapi.yaml": events(LOOSER, "2.0.0", "k18.events.v2")}
        found = self.compare(old, {**old, **second}).values()
        self.assertEqual([(each.name, each.note, each.problem) for each in found], [("k18.events.v2", "new", "")])

    def test_a_version_never_goes_down(self) -> None:
        result = self.compare({FILE: events(DATA, "0.2.0")}, {FILE: events(MORE, "0.1.9")})[NAME]
        self.assertIn("goes down", result.problem)

    def test_a_version_fits_the_identifier(self) -> None:
        for version, fits in (("0.3.0", True), ("1.4.0", True), ("2.0.0", False)):
            with self.subTest(version=version):
                self.assertEqual(compatibility.majors(self.write({FILE: events(DATA, version)})) == [], fits)

    def test_a_contract_needs_a_version_and_may_get_its_first_one(self) -> None:
        self.assertEqual(self.compare({FILE: events(DATA, "")}, {FILE: events(DATA)})[NAME].note, "first version")
        self.assertEqual(self.compare({FILE: events(DATA)}, {FILE: events(DATA, "")})[NAME].problem, "names no version")

    def test_a_contract_that_is_gone_after_1_0_is_missed(self) -> None:
        self.assertEqual(self.compare({FILE: events(DATA)}, {})[NAME].problem, "")
        self.assertIn("is gone", self.compare({FILE: events(DATA, "1.0.0")}, {})[NAME].problem)

    def test_a_common_type_has_a_version_of_its_own(self) -> None:
        old = {"common.yaml": common(COMMON), FILE: events(DATA)}
        for version, missing in (("0.1.0", True), ("0.2.0", False)):
            changed = common({**COMMON, "Id": {**TEXT, "maxLength": 64}}, version)
            results = self.compare(old, {**old, "common.yaml": changed})
            self.assertEqual([each.breaking for each in results.values()], [["Id: maxLength 36 -> 64"]])
            self.assertEqual(bool(results["common types"].problem), missing)

    def test_a_contract_that_leaves_a_common_type_is_compared_with_the_old_one(self) -> None:
        inline = {**DATA, "properties": {"key": {**TEXT, "maxLength": 36}}}
        new = {"common.yaml": common({"Hash": TEXT}, "0.2.0"), FILE: events(inline)}
        results = self.compare({FILE: events(DATA)}, new)
        self.assertEqual(results["common types"].breaking, ["Id is gone"])
        self.assertEqual(results[NAME].breaking, [])

    def test_the_summary_names_versions_and_what_breaks(self) -> None:
        results = list(self.compare({FILE: events(DATA)}, {FILE: events(LOOSER, "0.2.0")}).values())
        text = compatibility.table(results)
        self.assertIn("| `k18.events.v1` | 0.1.0 -> 0.2.0 | 1 | breaking, and the version says so |", text)
        self.assertIn("data.key: is no longer required", text)
        self.assertIn("No contract has changed", compatibility.table([]))
