#!/usr/bin/env python3
"""Checks that a change to a contract is compatible, or that its version says it is not.

Compares every contract with the one of another commit (interface catalogue, section 2):
- below version 1.0 a contract is a draft: a breaking change raises its minor version;
- from 1.0 on a breaking change is a new contract beside the old one, with the next major version;
- a version never goes down, and its major version is the one in the identifier.
The types all contracts share (common.yaml) have a version of their own; a change to them counts
there and not in every contract that uses them.

Usage: tools/contracts/compatibility.py <old contracts/ directory> <new contracts/ directory>
Needs oasdiff and buf. Exit code 1 if a version is missing. Licence: AGPL-3.0-only
"""

import json
import os
import shutil
import sys
import tempfile
from dataclasses import dataclass, field
from pathlib import Path

from breaking import breaking, calls_over_grpc
from declared import COMMON, Contract, contracts, files_of
from schemas import read

SHOWN = 40  # breaking changes per contract in the summary; the log has all


@dataclass
class Result:
    """What happened to one contract and what is wrong with it."""

    name: str
    file: str
    old: str
    new: str
    breaking: list[str] = field(default_factory=list)
    problem: str = ""
    note: str = ""


def numbers(version: str) -> tuple[int, ...]:
    """Return the numbers of a version."""
    return tuple(int(part) for part in version.split("."))


def judge(result: Result) -> Result:
    """Say whether the version of a changed contract fits what the change breaks."""
    if not result.new:
        result.problem = "names no version"
        return result
    if not result.old:
        result.note = "first version"
        return result
    old, new = numbers(result.old), numbers(result.new)
    if new < old:
        result.problem = f"the version goes down from {result.old} to {result.new}"
    elif result.breaking and old[0] > 0:
        result.problem = f"a breaking change after 1.0: add the contract as .v{old[0] + 1} and keep this one"
    elif result.breaking and new[:2] == old[:2]:
        result.problem = f"a breaking change needs version 0.{old[1] + 1}.0"
    elif result.breaking:
        result.note = "breaking, and the version says so"
    else:
        result.note = "compatible" if new > old else "compatible, same version"
    return result


def with_common_types_of(new: Path, old: Path, target: Path) -> Path:
    """Copy the old contracts with the shared types of the new ones; types that are gone stay."""
    copy = target / "contracts"
    shutil.copytree(old, copy)
    if (old / COMMON).is_file() and (new / COMMON).is_file():
        before, after = read(old / COMMON), read(new / COMMON)
        merged = {**after, "$defs": {**before["$defs"], **after["$defs"]}}
        (copy / COMMON).write_text(json.dumps(merged), encoding="utf-8")
    return copy


def changed_files(old: Path, new: Path) -> set[str]:
    """Return the names of the contract files that differ."""
    names = {path.name for directory in (old, new) for path in directory.iterdir() if path.is_file()}

    def content(path: Path) -> bytes:
        return path.read_bytes() if path.is_file() else b""

    return {name for name in names if content(old / name) != content(new / name)}


def gone(contract: Contract) -> Result:
    """Return the result for a contract that no longer exists."""
    result = Result(contract.identifier, contract.path.name, contract.version, "", ["the contract is gone"])
    if contract.version and numbers(contract.version)[0] > 0:
        result.problem = "is gone after 1.0; it stays until no consumer is left on it"
    else:
        result.note = "gone"
    return result


def compare(old: Path, new: Path) -> list[Result]:
    """Compare two directories of contracts and return a result for every contract that changed."""
    changed = changed_files(old, new)
    before, after = contracts(old), contracts(new)
    results = [gone(before[name]) for name in before if name not in after]
    with tempfile.TemporaryDirectory() as directory:
        copy = with_common_types_of(new, old, Path(directory).resolve())
        earlier = contracts(copy)
        grpc = calls_over_grpc(old, new) if (old / "proto").is_dir() else {}
        for name, contract in after.items():
            files = files_of(contract.path) - ({COMMON} if contract.path.name != COMMON else set())
            result = Result(name, contract.path.name, "", contract.version)
            if name not in before:
                result.note = "new"
            elif files & changed or name in grpc:
                source = before[name] if contract.path.name == COMMON else earlier[name]
                result.old = before[name].version
                result.breaking = breaking(source, contract) + grpc.get(name, [])
                judge(result)
            else:
                continue
            results.append(result)
    return results


def majors(directory: Path) -> list[Result]:
    """Return every contract whose version does not fit its identifier; drafts are v1."""
    results = []
    for name, contract in contracts(directory).items():
        major = name.rsplit(".v", 1)[-1]
        if contract.version and major.isdigit() and int(major) != max(1, numbers(contract.version)[0]):
            problem = f"version {contract.version} does not fit the identifier"
            results.append(Result(name, contract.path.name, contract.version, contract.version, problem=problem))
    return results


def table(results: list[Result]) -> str:
    """Return the results as Markdown for the summary of the job."""
    if not results:
        return "## Contracts\n\nNo contract has changed.\n"
    lines = ["## Contracts", "", "| Contract | Version | Breaking changes | Result |", "|---|---|---|---|"]
    for each in results:
        version = " -> ".join(dict.fromkeys(number for number in (each.old, each.new) if number))
        outcome = f"**{each.problem}**" if each.problem else each.note
        lines.append(f"| `{each.name}` | {version} | {len(each.breaking) or ''} | {outcome} |")
    for each in (each for each in results if each.breaking):
        lines += ["", f"<details><summary><code>{each.name}</code>: what breaks</summary>", ""]
        lines += [f"- `{line.replace('`', '')}`" for line in each.breaking[:SHOWN]]
        if len(each.breaking) > SHOWN:
            lines.append(f"- and {len(each.breaking) - SHOWN} more, see the log")
        lines += ["", "</details>"]
    return "\n".join(lines) + "\n"


def main() -> int:
    """Compare the two directories, report, and return the exit code."""
    old, new = (Path(argument).resolve() for argument in sys.argv[1:3])
    results = [*majors(new), *compare(old, new)]
    for each in results:
        print(f"{each.name} {each.old or 'new'} -> {each.new or 'gone'}: {each.problem or each.note}")
        for line in each.breaking:
            print(f"    {line}")
        if each.problem:
            print(f"::error file=contracts/{each.file}::{each.name} {each.problem}")
    if summary := os.environ.get("GITHUB_STEP_SUMMARY"):
        with Path(summary).open("a", encoding="utf-8") as file:
            file.write(table(results))
    print(f"{len(results)} contract(s) changed, {sum(bool(each.problem) for each in results)} with a problem")
    return 1 if any(each.problem for each in results) else 0


if __name__ == "__main__":
    sys.exit(main())
