"""Compares the installation guide with the readiness check of K18.

An installation has one documented order and no step by hand that the readiness check does not name
(ADR-0032). So the program must know every item of the guide, and for each one the same steps.
Licence: AGPL-3.0-only
"""

import re
from collections.abc import Callable
from pathlib import Path

GUIDE = "docs/operations/installation.md"
PROGRAM = "services/k18-installer/src/domain/readiness/guide.go"
NAMED = re.compile(r"R-\d{2}|`[a-z-]+`")
RANGE = re.compile(r"R-(\d{2}) to R-(\d{2})")
CONSTANT = re.compile(r'^\s*(\w+)\s+ID = "([^"]+)"$', re.MULTILINE)
ENTRY = re.compile(r"^\t\{(\w+), (?:nil|\[\]int\{([\d, ]+)\}), ", re.MULTILINE)


def items(cell: str) -> set[str]:
    """Return the items that a cell of the guide names, one by one or as a range."""
    ranges = [range(int(first), int(last) + 1) for first, last in RANGE.findall(cell)]
    return {name.strip("`") for name in NAMED.findall(cell)} | {f"R-{each:02}" for one in ranges for each in one}


def section(guide: str, start: str) -> list[list[str]]:
    """Return the cells of all table rows of a section that begins with a heading."""
    _, _, rest = guide.partition(f"\n{start}")
    text = re.split(r"\n#{2,3} ", rest, maxsplit=1)[0]
    return [[cell.strip() for cell in line.strip("|").split(" | ")]
            for line in text.splitlines() if line.startswith("| ")][1:]


def described(guide: str) -> tuple[dict[str, set[int]], list[str]]:
    """Return the steps of every item of the guide, and the steps that name no item they know."""
    known = {row[0] for row in section(guide, "## 1. ")}
    known |= {name for row in section(guide, "## 3. ") for name in items(row[0])}
    steps: dict[str, set[int]] = {name: set() for name in known}
    unnamed = []
    for row in section(guide, "### 2.1 "):
        # Only the check itself is a step without an item.
        named = items(row[-1])
        if not named <= known or not (named or "readiness check" in row[2]):
            unnamed.append(row[0])
        for name in named & known:
            steps[name].add(int(row[0]))
    return steps, unnamed


def programmed(source: str) -> dict[str, set[int]]:
    """Return the steps of every item that the readiness check knows."""
    names = dict(CONSTANT.findall(source))
    return {names[name]: {int(each) for each in steps.split(",") if each} for name, steps in ENTRY.findall(source)}


def check(root: Path, fail: Callable[[Path, str], None]) -> None:
    """Check that guide and program name the same items with the same steps."""
    guide, program = root / GUIDE, root / PROGRAM
    expected, unnamed = described(guide.read_text(encoding="utf-8"))
    for step in unnamed:
        fail(guide, f"step {step} names no item of the readiness check, or one that does not exist")
    found = programmed(program.read_text(encoding="utf-8"))
    for name in sorted(expected.keys() | found.keys()):
        if name not in found or name not in expected:
            fail(program if name not in found else guide, f"the item {name} is missing")
        elif expected[name] != found[name]:
            steps = f"{sorted(expected[name])} of the guide, not {sorted(found[name])}"
            fail(program, f"{name} belongs to the steps {steps}")
