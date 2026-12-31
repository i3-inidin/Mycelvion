"""Tests for released.py: an installation is updated and rolled back component by component."""

from pathlib import Path

import generate
import released
from installation import Installation

FIRST = {"version": 1, "writers": ["k03", "k05"], "exact": True, "fields": {"step": {"type": "number", "note": "a"}}}
SECOND = {**FIRST, "version": 2, "fields": {**FIRST["fields"], "rule": {"type": "ref"}}}
NOTHING = {"released": {}}


class Released(Installation):
    """Two releases of a catalogue with one type."""

    def release(self, node: dict | None, document: dict = NOTHING) -> Path:
        """Write the contracts of a release."""
        head = {"contract": "k13.event-types.v1", "version": "0.1.0"}
        return self.write({
            "k13-event-types.yaml": {**head, "retention_classes": {}, "types": {"f.access": node} if node else {}},
            "k13-event-types.operations.yaml": {**head, "types": {}},
            "k13-event-types.released.yaml": {**head, **document},
        })  # fmt: skip

    def compare(self, old: Path, new: Path, last: str = "1.0.0") -> tuple[dict, list[str]]:
        """Return the document of a release and its faults."""
        document = {**released.read(new / released.RELEASED), "last": {"release": last, "commit": "c"}}
        result, faults = released.compared(new, old, document)
        return {"last": result["last"], "released": result["released"]}, faults

    def test_a_version_is_taken_one_release_before_it_is_written(self) -> None:
        first = self.release(FIRST)
        second = self.release({**FIRST, "next": SECOND})
        document, faults = self.compare(first, second)
        self.assertEqual((document["released"], faults), ({}, []))
        third = self.release(SECOND)
        document, faults = self.compare(second, third, "1.1.0")
        self.assertEqual((document["released"], faults), ({"f.access": [{**FIRST, "until": "1.1.0"}]}, []))
        # After one more release only the verifier knows the first version.
        third = self.release(SECOND, document)
        fourth = self.release({**SECOND, "next": {**SECOND, "version": 3}}, document)
        document, faults = self.compare(third, fourth, "1.2.0")
        self.assertEqual((document["released"], faults), ({"f.access": [{**FIRST, "until": "1.1.0"}]}, []))
        self.assertEqual(released.taken(fourth, document).keys(), {("f.access", 2), ("f.access", 3)})
        described = generate.generate(self.release(SECOND, document) / released.RELEASED)["released"]
        self.assertEqual([(each["version"], each["until"], each["gone"]) for each in described], [(1, "1.1.0", True)])

    def test_a_version_cannot_be_written_at_once(self) -> None:
        first, name = self.release(FIRST), "f.access version 2"
        refused = f"{name}: K13 of the last release refuses it; make it the next version"
        self.assertEqual(self.compare(first, self.release(SECOND))[1], [refused])
        # The exception lasts for one release.
        urgent = self.release({**SECOND, "k13_first": True})
        document, faults = self.compare(first, urgent)
        self.assertEqual((document["released"], faults), ({"f.access": [{**FIRST, "until": "1.0.0"}]}, []))
        faults = self.compare(urgent, urgent, "1.1.0")[1]
        self.assertEqual(faults, [f"{name}: the last release writes it already; take k13_first away"])

    def test_a_number_means_the_same_for_good(self) -> None:
        changed, same = {**SECOND, "version": 1}, {**FIRST, "fields": {"step": {"type": "number", "note": "b"}}}
        first = self.release(FIRST)
        self.assertEqual(self.compare(first, self.release(same))[1], [])
        fault = "f.access version 1 is not what the last release has under this number"
        self.assertIn(fault, self.compare(first, self.release(changed))[1])
        document = {"released": {"f.access": [{**FIRST, "until": "0.9.0"}]}}
        again = self.release({**SECOND, "next": {**SECOND, "version": 3}}, document)
        self.assertEqual(self.compare(self.release(SECOND), again)[1], [])
        again = self.release({**FIRST, "fields": {}, "version": 0, "next": {**SECOND, "version": 1}}, document)
        self.assertIn(
            "f.access version 1: a release has used the number for something else",
            self.compare(self.release({**FIRST, "fields": {}, "version": 0}), again)[1],
        )

    def test_a_type_begins_and_ends_with_a_release_in_which_nobody_writes_it(self) -> None:
        nobody, planned, written = self.release(None), self.release({"next": FIRST}), self.release(FIRST)
        for old, new in ((nobody, planned), (planned, written)):
            self.assertEqual(self.compare(old, new)[1], [])
        described = generate.generate(planned / released.CATALOGUE)
        self.assertEqual((described["types"], [each["type"] for each in described["next"]]), ([], ["f.access"]))
        document, faults = self.compare(written, self.release(None))
        self.assertEqual((list(document["released"]), faults), (["f.access"], []))

    def test_an_exact_type_keeps_its_writers(self) -> None:
        fewer = {**SECOND, "writers": ["k05"]}
        first = self.release({**FIRST, "next": fewer})
        found = self.compare(first, self.release(fewer))[1]
        self.assertEqual(found, ["f.access: readers refuse entries of version 1; give the type a new name"])

    def test_without_a_release_nothing_is_compared(self) -> None:
        self.assertEqual(released.compared(self.release(FIRST), None, NOTHING), (NOTHING, []))
