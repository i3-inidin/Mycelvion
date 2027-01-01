"""Tests for released.py: an installation is updated and rolled back component by component."""

import json
import subprocess
from pathlib import Path
from unittest import mock

import evidence_versions
import generate
import released
from installation import COMMON, TEXT, Installation, common

FIRST = {"version": 1, "writers": ["k03", "k05"], "exact": True, "fields": {"step": {"type": "number", "note": "a"}}}
SECOND = {**FIRST, "version": 2, "fields": {**FIRST["fields"], "rule": {"type": "ref"}}}
NOTHING = {"released": {}}


class Catalogue(Installation):
    """A catalogue with one type."""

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


class Released(Catalogue):
    """Two releases of a catalogue with one type."""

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
        self.assertEqual(evidence_versions.taken(fourth, document).keys(), {("f.access", 2), ("f.access", 3)})
        described = generate.generate(self.release(SECOND, document) / released.RELEASED)["released"]
        self.assertEqual([(each["version"], each["until"], each["gone"]) for each in described], [(1, "1.1.0", True)])

    def test_a_version_cannot_be_written_at_once(self) -> None:
        first, name = self.release(FIRST), "f.access version 2"
        refused = f"{name}: K13 of the last release refuses it; make it the next version"
        self.assertEqual(self.compare(first, self.release(SECOND))[1], [refused])
        # The exception lasts for one release.
        first = self.release({**FIRST, "exact": False})
        urgent = self.release({**SECOND, "exact": False, "k13_first": True})
        document, faults = self.compare(first, urgent)
        kept = {**FIRST, "exact": False, "until": "1.0.0"}
        self.assertEqual((document["released"], faults), ({"f.access": [kept]}, []))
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
        self.assertEqual(self.compare(self.release(SECOND, document), again)[1], [])
        again = self.release({**FIRST, "fields": {}, "version": 0, "next": {**SECOND, "version": 1}}, document)
        self.assertIn(
            "f.access version 1: a release has used the number for something else",
            self.compare(self.release({**FIRST, "fields": {}, "version": 0}, document), again)[1],
        )

    def test_a_type_begins_and_ends_with_a_release_in_which_nobody_writes_it(self) -> None:
        nobody, planned, written = self.release(None), self.release({"next": FIRST}), self.release(FIRST)
        for old, new in ((nobody, planned), (planned, written)):
            self.assertEqual(self.compare(old, new)[1], ["the last release has no types to compare with"])
        described = generate.generate(planned / evidence_versions.CATALOGUE)
        self.assertEqual((described["types"], [each["type"] for each in described["next"]]), ([], ["f.access"]))
        document, faults = self.compare(written, self.release(None))
        gone = "f.access is gone, and somebody reads its entries; keep the type, also when nobody writes it any more"
        self.assertEqual((list(document["released"]), faults), (["f.access"], [gone]))
        # One release later it is still missed.
        self.assertIn(gone, self.compare(self.release(None, document), self.release(None, document), "1.1.0")[1])
        unread = self.release({**FIRST, "exact": False})
        document, faults = self.compare(unread, self.release(None))
        self.assertEqual((list(document["released"]), faults), (["f.access"], []))

    def test_an_exact_type_keeps_its_writers(self) -> None:
        fewer = {**SECOND, "writers": ["k05"]}
        first = self.release({**FIRST, "next": fewer})
        found = self.compare(first, self.release(fewer))[1]
        self.assertEqual(found, ["f.access: readers refuse entries of version 1; give the type a new name"])

        # It is found when the next version is published, before anybody writes it, and without a release.
        self.assertEqual(evidence_versions.number_faults(first, NOTHING), found)
        document = {"released": {"f.access": [{**FIRST, "until": "0.9.0"}]}}
        third = self.release({**SECOND, "next": {**SECOND, "version": 3, "writers": ["k03"]}}, document)
        name = "f.access: readers refuse entries of version"
        self.assertEqual(
            evidence_versions.number_faults(third, document),
            [f"{name} {number}; give the type a new name" for number in (1, 2)],
        )

    def test_readers_of_the_last_release_would_stop_at_the_exception(self) -> None:
        refused = (
            "f.access version 2: readers of the last release stop at it for good, "
            "so it cannot have k13_first; make it the next version"
        )
        urgent = {**SECOND, "k13_first": True}
        self.assertEqual(evidence_versions.exception_faults(self.release(urgent)), [refused])
        self.assertIn(refused, self.compare(self.release(FIRST), self.release(urgent))[1])
        looser = self.release({**urgent, "exact": False})
        self.assertEqual(evidence_versions.exception_faults(looser), [])
        self.assertIn(refused, self.compare(self.release(FIRST), looser)[1])

    def test_a_published_next_version_keeps_its_form(self) -> None:
        first = self.release({**FIRST, "next": SECOND})
        for changes in ({"fields": {}}, {"retention": "short"}):
            other = self.release({**FIRST, "next": {**SECOND, **changes}})
            fault = "f.access version 2: the last release has another next version with this number"
            self.assertEqual(self.compare(first, other)[1], [fault])
        self.assertEqual(self.compare(first, self.release({**FIRST, "next": {**SECOND, "version": 3}}))[1], [])

    def test_the_retention_class_belongs_to_the_form(self) -> None:
        first = self.release(FIRST)
        self.assertEqual(self.compare(first, self.release({**FIRST, "retention": "standard"}))[1], [])
        fault = "f.access version 1 is not what the last release has under this number"
        self.assertIn(fault, self.compare(first, self.release({**FIRST, "retention": "short"}))[1])

    def test_nothing_goes_from_the_file(self) -> None:
        kept = {**FIRST, "until": "1.0.0"}
        earlier = {"last": {"release": "1.1.0", "commit": "c"}, "released": {"f.access": [kept]}}
        gone = "f.access version 1 is gone from the file; its entries stay for good"
        changed = "f.access version 1 is not what the file had; nobody edits it"
        unnamed = "the file does not name the last release any more"
        now = self.release(SECOND)
        for document, faults in (
            (earlier, []),
            ({**earlier, "released": {}}, [gone]),
            ({**earlier, "released": {"f.access": [{**kept, "until": "1.1.0"}]}}, [changed]),
            ({**earlier, "released": {"f.access": [{**kept, "writers": ["k03"]}]}}, [changed]),
            ({"released": earlier["released"]}, [unnamed]),
        ):
            with self.subTest(faults=faults):
                self.assertEqual(evidence_versions.kept_faults(earlier, document, now), faults)
        # A version that is written again leaves the file, unless it is another one.
        nothing = {**earlier, "released": {}}
        self.assertEqual(evidence_versions.kept_faults(earlier, nothing, self.release(FIRST)), [])
        other = self.release({**FIRST, "fields": {}})
        self.assertEqual(evidence_versions.kept_faults(earlier, nothing, other), [gone])
        # The tool puts back what the file of the last release had.
        document, _ = self.compare(self.release(SECOND, earlier), now, "1.1.0")
        self.assertEqual(document["released"], earlier["released"])

    def test_a_field_type_means_the_same_for_good(self) -> None:
        node = {**FIRST, "fields": {"step": {"type": "id"}, "title": {"type": "hash"}}}
        path = self.release(node, {"released": {"f.answer": [{**node, "until": "1.0.0"}]}})
        parts = [path / evidence_versions.CATALOGUE, path / released.RELEASED]
        before = [generate.generate(part) for part in parts]
        self.assertEqual(evidence_versions.type_faults(before, before), [])
        rule = "a field type never changes, a new meaning gets a new name"
        for types, found in (
            ({**COMMON, "Id": {**COMMON["Id"], "description": "Another word for it."}}, []),
            ({**COMMON, "Id": {**TEXT, "maxLength": 35}}, ["step"]),
            ({"Id": TEXT, "Hash": {**TEXT, "maxLength": 9}}, ["step", "title"]),
        ):
            (path / "common.yaml").write_text(json.dumps(common(types)), encoding="utf-8")
            after = [generate.generate(part) for part in parts]
            faults = [f"{name} version 1: the schema of {', '.join(found)} has changed; {rule}"
                      for name in ("f.access", "f.answer") if found]  # fmt: skip
            self.assertEqual(evidence_versions.type_faults(before, after), faults)

    def test_the_newest_release_is_the_one_with_the_highest_number(self) -> None:
        tags = ["v1.9.0", "v1.10.0", "v1.10.1-rc.1", "k01-old", "v2.0.0"]
        self.assertEqual(released.newest(tags, []), "v2.0.0")
        self.assertEqual(released.newest(tags, ["v2.0.0"]), "v1.10.0")  # the release that is being made
        self.assertIsNone(released.newest(["k01-old"], []))


class Repository(Catalogue):
    """The tool in a repository with commits and tags."""

    def setUp(self) -> None:
        """Begin with a catalogue that has no release."""
        self.root = self.release({**FIRST, "next": SECOND}).parent
        for name, value in (("ROOT", self.root), ("CONTRACTS", self.root / "contracts")):
            patch = mock.patch.object(released, name, value)
            patch.start()
            self.addCleanup(patch.stop)
        self.git("init", "--quiet")

    def git(self, *arguments: str) -> None:
        """Run git with an identity of its own."""
        identity = ("-c", "user.name=test", "-c", "user.email=test@example.org", "-c", "commit.gpgsign=false")
        subprocess.run(["git", *identity, *arguments], cwd=self.root, check=True, capture_output=True)

    def commit(self, node: dict, tag: str = "") -> None:
        """Commit a catalogue with what is generated from it."""
        head = {"contract": "k13.event-types.v1", "version": "0.1.0"}
        path = self.root / "contracts" / evidence_versions.CATALOGUE
        path.write_text(json.dumps({**head, "retention_classes": {}, "types": {"f.access": node}}), encoding="utf-8")
        for part, name in zip((path.name, released.RELEASED), released.PARTS, strict=True):
            output = self.root / released.GENERATED / name
            output.parent.mkdir(parents=True, exist_ok=True)
            output.write_text(json.dumps(generate.generate(path.with_name(part))), encoding="utf-8")
        self.git("add", ".")
        self.git("commit", "--quiet", "--allow-empty", "--message", "change")
        if tag:
            self.git("tag", tag)

    def run_tool(self, *arguments: str) -> tuple[int, str]:
        """Run the tool and return its exit code and its last line."""
        with mock.patch("sys.argv", ["released.py", *arguments]), mock.patch("builtins.print") as printed:
            return released.main(), "\n".join(str(call.args[0]) for call in printed.call_args_list)

    def test_a_comparison_of_nothing_says_so(self) -> None:
        self.commit({**FIRST, "next": SECOND})
        code, said = self.run_tool("--check", "HEAD")
        self.assertEqual(code, 0)
        self.assertIn("0 released version(s) of the commit looked for; there is no release yet to compare with", said)

    def test_a_release_has_to_be_compared_with(self) -> None:
        self.commit({**FIRST, "next": SECOND}, "v1.0.0")
        self.assertEqual(self.run_tool("--check", "HEAD")[0], 0)  # the release that is being made
        self.assertEqual(self.run_tool("--release")[0], 0)  # and here it was made
        self.git("checkout", "--", ".")
        self.commit(SECOND)
        code, said = self.run_tool("--check", "HEAD^")
        self.assertEqual(code, 1)
        self.assertIn("the last release is v1.0.0; run tools/contracts/released.py --release", said)
        self.assertEqual(self.run_tool("--release")[0], 0)
        self.commit(SECOND)
        code, said = self.run_tool("--check", "HEAD^")
        self.assertEqual((code, said), (0, "evidence types: 0 released version(s) of the commit looked for; "
                                           "compared with release v1.0.0; 0 fault(s)"))  # fmt: skip
        self.git("tag", "--delete", "v1.0.0")
        self.assertEqual(self.run_tool("--check", "HEAD^")[0], 1)

    def test_a_change_is_not_compared_with_itself(self) -> None:
        self.commit({**FIRST, "next": SECOND}, "v1.0.0")
        self.run_tool("--release")
        self.commit({**FIRST, "next": SECOND})
        self.git("tag", "base")
        self.commit({**FIRST, "fields": {}}, "v9.0.0")
        self.commit({**FIRST, "fields": {}})
        self.run_tool("--release")
        self.commit({**FIRST, "fields": {}})
        code, said = self.run_tool("--check", "base")
        self.assertEqual(code, 1)
        self.assertIn("release v9.0.0 is not in the history of the commit to compare with", said)

    def test_a_check_without_a_commit_writes_nothing(self) -> None:
        self.commit({**FIRST, "next": SECOND}, "v1.0.0")
        self.commit(SECOND)
        path = self.root / "contracts" / released.RELEASED
        before = path.read_bytes()
        with mock.patch("sys.stderr"):
            for empty in ("", " "):
                with self.assertRaises(SystemExit) as ended:
                    self.run_tool("--check", empty)
                self.assertEqual(ended.exception.code, 2)
        self.assertEqual(path.read_bytes(), before)

    def test_what_was_released_cannot_be_taken_away(self) -> None:
        self.commit({**FIRST, "next": SECOND}, "v1.0.0")
        self.commit(SECOND)
        self.run_tool("--release")
        self.commit(SECOND)
        path = self.root / "contracts" / released.RELEASED
        whole = path.read_text(encoding="utf-8")
        path.write_text(whole.replace("until: v1.0.0", "until: v0.9.0"), encoding="utf-8")
        code, said = self.run_tool("--check", "HEAD")
        self.assertEqual(code, 1)
        self.assertIn("is not what the file had", said)
        self.assertIn("the file is not up to date", said)
        self.assertEqual(self.run_tool()[0], 0)
        self.assertEqual(path.read_text(encoding="utf-8"), whole)
        path.unlink()
        self.assertRaises(FileNotFoundError, self.run_tool, "--check", "HEAD")
