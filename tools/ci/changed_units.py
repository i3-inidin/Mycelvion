#!/usr/bin/env python3
"""Lists the units a change touches, so that CI builds and tests only those (guideline 5).

A unit is a directory with a manifest (go.mod, Cargo.toml or package.json) below services/, libs/
or tools/. A unit is affected when one of its own files changed, when a local library it depends on
is affected, or when a contract it was generated from changed. Changes to the toolchain or to CI
itself affect every unit of the language concerned.

Usage: tools/ci/changed_units.py --base <commit> [--all]
Prints one line per language, ready for $GITHUB_OUTPUT: go=["libs/go-problem", ...], and one with
the services whose container image has to be built again: images=["services/k05-assistant", ...].
The last line says whether the whole platform has to run (ADR-0043): platform=true or platform=false
"""

import argparse
import json
import re
import subprocess
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent.parent
MANIFESTS = {"go.mod": "go", "Cargo.toml": "rust", "package.json": "typescript"}
PARENTS = ("services", "libs", "tools")
# A change to one of these paths affects every unit of the languages named.
GLOBAL_TRIGGERS = {
    ".github/workflows/units.yml": ("go", "rust", "typescript"),
    "tools/ci/": ("go", "rust", "typescript"),
    ".go-version": ("go",),
    ".golangci.yml": ("go",),
    "rust-toolchain.toml": ("rust",),
    "tools/rust/": ("rust",),
    ".nvmrc": ("typescript",),
}
# The shared Dockerfiles and their scripts; a change to them affects every image.
IMAGES = "tools/containers/"
# A change to what connects the units, or to the trust kernel, affects the whole platform. A change
# inside any other service affects only that service.
PLATFORM = re.compile(
    r"contracts/|libs/|tools/(stand|containers|ci)/|\.github/workflows/units\.yml|\.go-version"
    r"|rust-toolchain\.toml|services/[^/]+/unit\.json|services/(k02|k03|k13|k14|k18|k22)-"
)
LOCAL_DEPENDENCY = re.compile(
    r"""=>\s+(\.\.?/\S+)              # go.mod: replace <module> => ../../libs/x
      | path\s*=\s*"(\.\.?/[^"]+)"    # Cargo.toml: x = { path = "../../libs/x" }
      | "(?:file|link):(\.\.?/[^"]+)" # package.json: "x": "link:../../libs/x"
    """,
    re.VERBOSE,
)
# Written by the contract bundler: the repository paths a generated file was made from.
GENERATED_SOURCES = re.compile(r"@generated from ((?:contracts/\S+ ?)+)")


def find_units() -> dict[str, str]:
    """Return every unit directory with its language."""
    units: dict[str, str] = {}
    for parent in PARENTS:
        for manifest, language in MANIFESTS.items():
            for path in (ROOT / parent).glob(f"*/{manifest}"):
                units[path.parent.relative_to(ROOT).as_posix()] = language
    return units


def dependencies(unit: str) -> set[str]:
    """Return the local units and the contract files one unit is built from."""
    found: set[str] = set()
    base = ROOT / unit
    for manifest in MANIFESTS:
        path = base / manifest
        if path.is_file():
            for groups in LOCAL_DEPENDENCY.findall(path.read_text(encoding="utf-8")):
                target = (base / next(g for g in groups if g)).resolve()
                found.add(target.relative_to(ROOT).as_posix())
    for path in base.rglob("generated/*"):
        head = path.read_text(encoding="utf-8", errors="replace")[:4000]
        for match in GENERATED_SOURCES.findall(head):
            found.update(match.split())
    return found


def changed_files(base: str) -> list[str]:
    """Return the repository paths that differ between a commit and the checked-out state."""
    command = ["git", "diff", "--name-only", base, "HEAD"]
    result = subprocess.run(command, cwd=ROOT, check=True, capture_output=True, text=True)
    return result.stdout.splitlines()


def affected(units: dict[str, str], changed: list[str]) -> set[str]:
    """Return the units affected by a list of changed paths, including dependent units."""
    hit: set[str] = set()
    for trigger, languages in GLOBAL_TRIGGERS.items():
        if any(path.startswith(trigger) for path in changed):
            hit.update(unit for unit, language in units.items() if language in languages)
    hit.update(unit for unit in units if any(path.startswith(f"{unit}/") for path in changed))
    needs = {unit: dependencies(unit) for unit in units}
    marks = hit | {path for path in changed if path.startswith("contracts/")}
    while True:
        dependents = {unit for unit in units if needs[unit] & marks} - marks
        if not dependents:
            return marks & set(units)
        marks |= dependents


def images(units: dict[str, str], selected: set[str], changed: list[str]) -> list[str]:
    """Return the services whose image a change affects."""
    services = {unit for unit in units if unit.startswith("services/")}
    if any(path.startswith(IMAGES) for path in changed):
        return sorted(services)
    return sorted(services & selected)


def main() -> None:
    """Print the affected units per language and the affected images."""
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--base", default="", help="commit to compare with")
    parser.add_argument("--all", action="store_true", help="list every unit")
    arguments = parser.parse_args()
    units = find_units()
    # An all-zero base is what GitHub sends for the first push of a branch.
    everything = arguments.all or not arguments.base.strip("0")
    changed = [] if everything else changed_files(arguments.base)
    selected = set(units) if everything else affected(units, changed)
    for language in sorted(set(MANIFESTS.values())):
        names = sorted(unit for unit in selected if units[unit] == language)
        print(f"{language}={json.dumps(names)}")
    print(f"images={json.dumps(images(units, selected, changed))}")
    platform = everything or any(PLATFORM.match(path) for path in changed)
    print(f"platform={json.dumps(platform)}")


if __name__ == "__main__":
    main()
