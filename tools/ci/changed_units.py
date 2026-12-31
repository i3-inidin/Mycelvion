#!/usr/bin/env python3
"""Lists the units a change touches, so that CI builds and tests only those (guideline 5), and
shares them between as few jobs as their work needs.

A unit is a directory with a manifest (go.mod, Cargo.toml or package.json) below services/, libs/
or tools/. A unit is affected when one of its own files changed, when a local library it depends on
is affected, or when a contract it was generated from changed. Changes to the toolchain or to CI
itself affect every unit of the language concerned. A README or a changelog affects nothing.

Usage: tools/ci/changed_units.py --base <commit> [--all]
Prints one line per language with its jobs, ready for $GITHUB_OUTPUT:
go=[{"name": "1 of 2 (9 units)", "units": "libs/go-problem ..."}, ...], one that says whether the
whole platform has to run (ADR-0043): platform=true or platform=false, and one with the services
whose container image is needed: images=["services/k05-assistant", ...]. The platform needs the
images of all services; a program that is not ours has no manifest and brings its own image. Files
that another unit gives out, such as the web application of K01, are in the image of that unit.
"""

import argparse
import json
import math
import re
import subprocess
from collections.abc import Iterable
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
    ".rustfmt.toml": ("rust",),
    ".clippy.toml": ("rust",),
    ".nvmrc": ("typescript",),
    "tools/typescript/": ("typescript",),
    ".editorconfig": ("typescript",),
}
# A change to what connects the units, or to the trust kernel, affects the whole platform. A change
# inside any other service affects only that service.
PLATFORM = re.compile(
    r"contracts/|libs/|tools/(stand|containers|ci)/|\.github/workflows/(units|platform)\.yml"
    r"|\.go-version|rust-toolchain\.toml|services/[^/]+/(unit\.json|files/)"
    r"|services/(k02|k03|k13|k14|k18|k22)-"
)
# People read these files, and no unit is built from them. The other workflows check them.
DOCUMENTS = ("README.md", "CHANGELOG.md")
LOCAL_DEPENDENCY = re.compile(
    r"""=>\s+(\.\.?/\S+)              # go.mod: replace <module> => ../../libs/x
      | path\s*=\s*"(\.\.?/[^"]+)"    # Cargo.toml: x = { path = "../../libs/x" }
      | "(?:file|link):(\.\.?/[^"]+)" # package.json: "x": "link:../../libs/x"
    """,
    re.VERBOSE,
)
# Written by the contract bundler: the repository paths a generated file was made from.
GENERATED_SOURCES = re.compile(r"@generated from ((?:contracts/\S+ ?)+)")

# Units share a job until their checks take longer than this many seconds: every job costs a runner,
# the tools and the first compilation of what all units use, and GitHub runs only a few at a time.
JOB_SECONDS = 300
# What the checks of a unit take after that first compilation, for the unit itself and for each of
# its test programs. Measured in CI; it only has to be good enough for jobs of similar length.
UNIT_SECONDS = 8
TEST_PROGRAM_SECONDS = 5
# A job with more units than this is named by its number.
NAMED_UNITS = 3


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
    """Return the paths whose content differs from a commit and can change what a unit does."""
    command = ["git", "diff", "--name-only", base, "HEAD"]
    result = subprocess.run(command, cwd=ROOT, check=True, capture_output=True, text=True)
    return [path for path in result.stdout.splitlines() if Path(path).name not in DOCUMENTS]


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


def image_of(unit: str) -> str:
    """Return the service in whose image a service is: its own, or that of the one that serves it."""
    description = json.loads((ROOT / unit / "unit.json").read_text(encoding="utf-8"))
    server = description.get("served_by")
    return f"services/{server}" if server else unit


def images(units: Iterable[str]) -> list[str]:
    """Return the services whose images some units need."""
    return sorted({image_of(unit) for unit in units if unit.startswith("services/")})


def effort(unit: str) -> int:
    """Estimate the seconds that the checks of a unit take when the shared code is compiled."""
    base = ROOT / unit
    # Go makes one test program of every package, Cargo and Node.js one of every file in tests/.
    programs = {path.parent for path in base.rglob("*_test.go")}
    programs |= {*base.glob("tests/*.rs"), *base.glob("tests/**/*.test.ts")}
    return UNIT_SECONDS + TEST_PROGRAM_SECONDS * len(programs)


def jobs(units: list[str]) -> list[dict[str, str]]:
    """Share units between jobs of about the same length and name each job."""
    efforts = {unit: effort(unit) for unit in units}
    count = min(len(units), math.ceil(sum(efforts.values()) / JOB_SECONDS))
    shares: list[list[str]] = [[] for _ in range(count)]
    for unit in sorted(units, key=lambda unit: (-efforts[unit], unit)):
        min(shares, key=lambda share: sum(efforts[other] for other in share)).append(unit)
    described = []
    for number, share in enumerate(shares, start=1):
        name = f"{number} of {count} ({len(share)} units)"
        if len(share) <= NAMED_UNITS:
            name = " + ".join(sorted(share))
        described.append({"name": name, "units": " ".join(sorted(share))})
    return described


def main() -> None:
    """Print the jobs per language and the affected images."""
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
        print(f"{language}={json.dumps(jobs(names))}")
    platform = everything or any(PLATFORM.match(path) for path in changed)
    print(f"platform={json.dumps(platform)}")
    needed = units if platform else selected
    print(f"images={json.dumps(images(needed))}")


if __name__ == "__main__":
    main()
