#!/usr/bin/env python3
"""Keeps the versions of evidence types that releases have written (K13 LLD 2.2).

Entries stay for good, so the verifier has to know every version that a release has ever written, and
K13 takes those of the release before its own. contracts/k13-event-types.released.yaml has them;
nobody writes it by hand. The file names the last release and its commit. The tool reads the
catalogue of that commit and adds every version that this release no longer writes.

With --check nothing is written. The exit code is 1 when the file is not what the tool would write,
or when an installation could not be updated or rolled back component by component:
- K13 of the last release has to take what this one writes. A type with "k13_first: true" is the
  exception: this release accepts and writes a version at once, and K13 is updated first;
- K13 of this release has to take what the last one wrote, in the same form;
- a number means the same for good;
- an exact type keeps its writers, because readers refuse the entries of anybody else.

Usage: tools/contracts/released.py [--check]
       tools/contracts/released.py --release <name> <commit>   after a release was made
Needs Python with pyyaml, and the commit of the last release. Licence: AGPL-3.0-only
"""

import argparse
import io
import subprocess
import sys
import tarfile
import tempfile
from pathlib import Path

import yaml
from event_types import RELEASED, catalogue
from schemas import read

CONTRACTS = Path(__file__).resolve().parent.parent.parent / "contracts"
CATALOGUE = "k13-event-types.yaml"
HEAD = """\
# Versions of evidence types that releases have written and that this one does not write any more, part 3 of
# the catalogue k13.event-types.v1. It has the version of part 1. Made by tools/contracts/released.py; do not
# edit it.
# last: the last release and its commit, as soon as there is one.
# until: the last release that wrote the version. K13 takes those of the last release, the verifier knows all.
"""
# What only concerns the release that has it, and what explains.
PASSING = ("next", "k13_first")

# A type and the number of its version.
Key = tuple[str, int]


def current(contracts: Path) -> dict[Key, dict]:
    """Return the versions that a release writes."""
    types = catalogue(contracts / CATALOGUE, read)
    return {(name, node["version"]): node for name, node in types.items() if "version" in node}


def following(contracts: Path) -> dict[Key, dict]:
    """Return the next versions, which K13 takes already."""
    types = catalogue(contracts / CATALOGUE, read)
    return {(name, node["next"]["version"]): node["next"] for name, node in types.items() if "next" in node}


def released(document: dict) -> dict[Key, dict]:
    """Return the versions that only earlier releases wrote."""
    return {(name, node["version"]): node for name, nodes in document["released"].items() for node in nodes}


def taken(contracts: Path, document: dict) -> dict[Key, dict]:
    """Return the versions that K13 of a release takes."""
    last = document.get("last", {}).get("release")
    before = {key: node for key, node in released(document).items() if node["until"] == last}
    return {**before, **following(contracts), **current(contracts)}


def form(node: dict) -> dict:
    """Return what a version allows, without what explains it."""

    def fields(nodes: dict) -> dict:
        return {name: {key: value for key, value in each.items() if key != "note"} for name, each in nodes.items()}

    return {
        "writers": sorted(node["writers"]),
        "exact": node.get("exact", False),
        "fields": fields(node["fields"]),
        "persons": fields(node["persons"]) if "persons" in node else None,
    }


def updated(document: dict, before: dict[Key, dict], now: dict[Key, dict]) -> dict:
    """Return the document with what the last release wrote and this one does not write."""
    versions = released(document)
    until = {"until": document["last"]["release"]} if "last" in document else {}
    for key, node in before.items():
        versions[key] = {**{part: value for part, value in node.items() if part not in PASSING}, **until}
    result: dict[str, list[dict]] = {}
    for key in sorted(versions.keys() - now.keys()):
        result.setdefault(key[0], []).append(versions[key])
    return {**document, "released": result}


def update_faults(old: Path, before: dict, new: Path, after: dict) -> list[str]:
    """Return why the units of two releases do not understand each other. Both documents name the released versions."""
    wrote, writes = current(old), current(new)
    knew, knows = taken(old, before), taken(new, after)
    result = []
    for (name, number), node in writes.items():
        is_first, known = node.get("k13_first", False), knew.get((name, number))
        if known is not None and form(known) != form(node):
            result.append(f"{name} version {number} is not what the last release has under this number")
        elif known is None and not is_first:
            result.append(f"{name} version {number}: K13 of the last release refuses it; make it the next version")
        elif is_first and (name, number) in wrote:
            result.append(f"{name} version {number}: the last release writes it already; take k13_first away")
    for (name, number), node in wrote.items():
        known = knows.get((name, number))
        if (name, number) not in writes and (known is None or form(known) != form(node)):
            result.append(f"{name} version {number}: the last release writes it, and K13 of this one refuses it")
    return result


def number_faults(new: Path, document: dict) -> list[str]:
    """Return which types use a number again, or lose a writer whose entries are in the chain."""
    writes, result = current(new), []
    present = {**following(new), **writes}
    names = {name: node for (name, _), node in writes.items()}
    for (name, number), node in released(document).items():
        if (name, number) in present and form(present[name, number]) != form(node):
            result.append(f"{name} version {number}: a release has used the number for something else")
        now = names.get(name, {})
        # An exact type is one whose entries somebody reads, and the readers know the writers of today.
        if now.get("exact") and not (node.get("exact") and set(node["writers"]) <= set(now["writers"])):
            result.append(f"{name}: readers refuse entries of version {number}; give the type a new name")
    return result


def contracts_of(commit: str, directory: Path) -> Path:
    """Unpack the contracts of a commit."""
    command = ["git", "archive", commit, "contracts"]
    archive = subprocess.run(command, cwd=CONTRACTS.parent, capture_output=True, check=False)
    if archive.returncode:
        raise SystemExit(f"{' '.join(command)} failed: {archive.stderr.decode(errors='replace')}")
    with tarfile.open(fileobj=io.BytesIO(archive.stdout)) as content:
        content.extractall(directory, filter="data")
    return directory / "contracts"


def text(document: dict) -> str:
    """Return the text of the file."""
    return HEAD + yaml.safe_dump(document, sort_keys=False, allow_unicode=True, width=110)


def compared(new: Path, old: Path | None, document: dict) -> tuple[dict, list[str]]:
    """Return the document as it has to be, and what is wrong with the catalogue."""
    if old is None:
        return document, []
    # Until the second release the one before has no document of its own time.
    before = read(old / RELEASED) if (old / RELEASED).is_file() else {"released": {}}
    result = updated(document, current(old), current(new))
    return result, update_faults(old, before, new, result) + number_faults(new, result)


def main() -> int:
    """Write or check the file and return the exit code."""
    parser = argparse.ArgumentParser(description="Keeps the versions of evidence types that releases have written.")
    parser.add_argument("--check", action="store_true")
    parser.add_argument("--release", nargs=2, metavar=("NAME", "COMMIT"))
    arguments = parser.parse_args()
    path = CONTRACTS / RELEASED
    document = read(path)
    if arguments.release:
        document["last"] = dict(zip(("release", "commit"), arguments.release, strict=True))
        document["released"] = document.pop("released")  # the long part stays behind
    with tempfile.TemporaryDirectory() as directory:
        last = document.get("last")
        old = contracts_of(last["commit"], Path(directory)) if last else None
        wanted, faults = compared(CONTRACTS, old, document)
    if arguments.check and text(wanted) != path.read_text(encoding="utf-8"):
        faults.append("the file is not up to date; run tools/contracts/released.py")
    elif not arguments.check:
        path.write_text(text(wanted), encoding="utf-8", newline="\n")
    for fault in faults:
        print(f"::error file=contracts/{RELEASED}::{fault}")
    since = f"compared with release {last['release']}" if last else "no release yet, so there is nothing to compare"
    print(f"evidence types: {since}; {len(faults)} fault(s)")
    return 1 if faults else 0


if __name__ == "__main__":
    sys.exit(main())
