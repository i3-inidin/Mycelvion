#!/usr/bin/env python3
"""Keeps the versions of evidence types that releases have written (K13 LLD 2.2).

Entries stay for good, so the verifier has to know every version that a release has ever written, and
K13 takes those of the release before its own. contracts/k13-event-types.released.yaml has them;
nobody writes it by hand. The file names the last release and its commit. The tool reads the
catalogue of that commit and adds every version that this release no longer writes.

With --check nothing is written. The exit code is 1 when the file is not what the tool would write,
when it has lost something that the file of the given commit had, when it does not name the newest
release tag, or when an installation could not be updated or rolled back component by component:
- K13 of the last release has to take what this one writes. A type with "k13_first: true" is the
  exception: this release accepts and writes a version at once, and K13 is updated first. An exact
  type cannot have it, because the readers of the last release would stop at the new entries;
- K13 of this release has to take what the last one wrote, in the same form;
- a number means the same for good, also that of a next version, and so do the field types;
- an exact type keeps its writers, because readers refuse the entries of anybody else, and it stays in
  the catalogue, because they stop at a type that they do not know.
A release tag is v<major>.<minor>.<patch>, on a commit that the given one contains. One on the commit
that is checked out does not count for a check: it is the release that is being made.

Usage: tools/contracts/released.py                    after a version was raised
       tools/contracts/released.py --release          after a release was made and has its tag
       tools/contracts/released.py --check <commit>   compare with this commit and the last release
Needs Python with pyyaml, the tags, and both commits. Licence: AGPL-3.0-only
"""

import argparse
import io
import json
import re
import subprocess
import sys
import tarfile
import tempfile
from pathlib import Path

import yaml
from event_types import RELEASED
from evidence_versions import (
    CATALOGUE,
    Key,
    current,
    ended_faults,
    exception_faults,
    kept_faults,
    number_faults,
    released,
    type_faults,
    update_faults,
)
from generate import generate
from schemas import read

ROOT = Path(__file__).resolve().parent.parent.parent
CONTRACTS = ROOT / "contracts"
# What the verifier of a release was built with: the schemas, as the tools of that time have made them.
GENERATED = "services/k13-verifier/src/domain/contracts/generated"
PARTS = ("k13.event-types.v1.json", "k13.event-types.released.v1.json")
TAG = re.compile(r"v(\d+)\.(\d+)\.(\d+)")
HEAD = """\
# Versions of evidence types that releases have written and that this one does not write any more, part 3 of
# the catalogue k13.event-types.v1. It has the version of part 1. Made by tools/contracts/released.py; do not
# edit it.
# last: the last release and its commit, as soon as there is one.
# until: the last release that wrote the version. K13 takes those of the last release, the verifier knows all.
"""
# What only concerns the release that has it, and what explains.
PASSING = ("next", "k13_first")


def updated(document: dict, before: dict, wrote: dict[Key, dict], writes: dict[Key, dict]) -> dict:
    """Return the document as it has to be.

    It has what the file of the last release had, and what that release wrote, without what is written now.
    """
    versions, until = released(before), document["last"]["release"]
    for key, node in wrote.items():
        versions[key] = {**{part: value for part, value in node.items() if part not in PASSING}, "until": until}
    result: dict[str, list[dict]] = {}
    for key in sorted(versions.keys() - writes.keys()):
        result.setdefault(key[0], []).append(versions[key])
    return {**document, "released": result}


def compared(new: Path, old: Path, document: dict) -> tuple[dict, list[str]]:
    """Return the document as it has to be after the last release, and what is wrong with the catalogue."""
    before = read(old / RELEASED)
    result = updated(document, before, current(old), current(new))
    faults = update_faults(old, before, new, result) + number_faults(new, result)
    faults += exception_faults(new, old) + ended_faults(new, result)
    return result, faults if current(old) else [*faults, "the last release has no types to compare with"]


def git(*arguments: str) -> bytes:
    """Return what git answers; anything but success ends the tool."""
    result = subprocess.run(["git", *arguments], cwd=ROOT, capture_output=True, check=False)
    if result.returncode:
        raise SystemExit(f"git {' '.join(arguments)} failed: {result.stderr.decode(errors='replace')}")
    return result.stdout


def newest(tags: list[str], here: list[str]) -> str | None:
    """Return the newest release among the tags, without those of the commit that is checked out."""
    found = [(tuple(map(int, match.groups())), tag) for tag in tags if (match := TAG.fullmatch(tag))]
    return max((each for each in found if each[1] not in here), default=(None, None))[1]


def last_release(*, made: bool) -> dict | None:
    """Return the last release and its commit. A tag on the commit that is checked out counts once it was made."""
    here = [] if made else git("tag", "--points-at", "HEAD").decode().split()
    name = newest(git("tag").decode().split(), here)
    return name and {"release": name, "commit": git("rev-parse", f"{name}^{{commit}}").decode().strip()}


def is_part_of(commit: str, later: str) -> bool:
    """Return whether a commit is a later one or stands before it."""
    command = ["git", "merge-base", "--is-ancestor", commit, later]
    result = subprocess.run(command, cwd=ROOT, capture_output=True, check=False)
    if result.returncode not in (0, 1):
        raise SystemExit(f"{' '.join(command)} failed: {result.stderr.decode(errors='replace')}")
    return result.returncode == 0


def unpacked(commit: str, directory: Path, *paths: str) -> Path:
    """Unpack files of a commit and return where they are."""
    with tarfile.open(fileobj=io.BytesIO(git("archive", commit, *paths))) as content:
        content.extractall(directory, filter="data")
    return directory


def schema_faults(old: Path) -> list[str]:
    """Compare what the verifier of the last release was built with and what this one is."""
    before = [json.loads((old / GENERATED / part).read_text(encoding="utf-8")) for part in PARTS]
    return type_faults(before, [generate(CONTRACTS / part) for part in (CATALOGUE, RELEASED)])


def base_faults(base: Path, document: dict) -> tuple[str, list[str]]:
    """Compare the file with that of another commit, and say what was compared."""
    if not (base / RELEASED).is_file():
        missing = ["the commit has no file of released versions, but there is a release"] if "last" in document else []
        return "the commit has no file of released versions", missing
    earlier = read(base / RELEASED)
    count = len(released(earlier))
    return f"{count} released version(s) of the commit looked for", kept_faults(earlier, document, CONTRACTS)


def text(document: dict) -> str:
    """Return the text of the file."""
    return HEAD + yaml.safe_dump(document, sort_keys=False, allow_unicode=True, width=110)


def checked(document: dict, last: dict | None, commit: str, directory: Path) -> tuple[list[str], list[str]]:
    """Return what was compared and what is wrong."""
    base = unpacked(commit, directory / "base", "contracts") / "contracts"
    said, faults = base_faults(base, document)
    notes = [said]
    if document.get("last") != last:
        named = last["release"] if last else "none, or the tags are not here"
        return notes, [*faults, f"the last release is {named}; run tools/contracts/released.py --release"]
    if last is None:
        faults += number_faults(CONTRACTS, document) + exception_faults(CONTRACTS)
        return [*notes, "there is no release yet to compare with"], faults
    if not is_part_of(last["commit"], commit):
        # Otherwise a change that brings its own release tag would be compared with itself.
        return notes, [*faults, f"release {last['release']} is not in the history of the commit to compare with"]
    old = unpacked(last["commit"], directory / "last", "contracts", GENERATED)
    wanted, found = compared(CONTRACTS, old / "contracts", document)
    faults += found + schema_faults(old)
    if text(wanted) != (CONTRACTS / RELEASED).read_text(encoding="utf-8"):
        faults.append("the file is not up to date; run tools/contracts/released.py")
    return [*notes, f"compared with release {last['release']}"], faults


def written(document: dict, last: dict | None, directory: Path) -> tuple[list[str], list[str]]:
    """Write the file, and return what was compared and what is wrong with the catalogue."""
    if last is None:
        return ["there is no release yet, so nothing was written"], []
    # The long part stays behind.
    document = {**{key: value for key, value in document.items() if key != "released"}, "last": last}
    old = unpacked(last["commit"], directory / "last", "contracts") / "contracts"
    wanted, faults = compared(CONTRACTS, old, document)
    (CONTRACTS / RELEASED).write_text(text(wanted), encoding="utf-8", newline="\n")
    return [f"written after release {last['release']}"], faults


def main() -> int:
    """Write or check the file and return the exit code."""
    parser = argparse.ArgumentParser(description="Keeps the versions of evidence types that releases have written.")
    choice = parser.add_mutually_exclusive_group()
    choice.add_argument("--check", metavar="COMMIT", help="write nothing and compare with this commit")
    choice.add_argument("--release", action="store_true", help="take the newest release tag as the last release")
    arguments = parser.parse_args()
    if arguments.check is not None and not arguments.check.strip():
        parser.error("--check needs a commit")
    document, last = read(CONTRACTS / RELEASED), last_release(made=arguments.release)
    if arguments.release and last is None:
        raise SystemExit("no release has a tag, or the tags are not here")
    with tempfile.TemporaryDirectory() as name:
        directory = Path(name)
        if arguments.check is not None:
            notes, faults = checked(document, last, arguments.check, directory)
        else:
            notes, faults = written(document, last if arguments.release else document.get("last"), directory)
    for fault in faults:
        print(f"::error file=contracts/{RELEASED}::{fault}")
    print(f"evidence types: {'; '.join(notes)}; {len(faults)} fault(s)")
    return 1 if faults else 0


if __name__ == "__main__":
    sys.exit(main())
