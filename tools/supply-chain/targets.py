#!/usr/bin/env python3
"""Works out what of the supply chain a change touches (guideline 6.4).

An image consists of its base, the library of the compiler and the modules of the lock files. The
scan of the repository finds the modules, so a change to a lock file needs no image. A change to the
base or the compiler needs all images, and a change to these tools needs everything.
Prints "targets=...", "services=..." and "everything=..." for the workflows.
Usage: tools/supply-chain/targets.py [--base <commit>]   without a base: everything
Licence: AGPL-3.0-only
"""

import argparse
import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "tools/ci"))

from changed_units import changed_files, find_units  # noqa: E402

TOOLS = ("tools/supply-chain/", ".github/workflows/supply-chain.yml")
BASES = "tools/containers/"
LOCKED = re.compile(
    r"(^|/)(go\.(mod|sum)|Cargo\.(toml|lock)|package\.json|pnpm-lock\.yaml)$"
    r"|^\.github/workflows/|^tools/rust/deny\.toml$"
)
PINNED = "[a-z0-9][a-z0-9./_-]*:[A-Za-z0-9._-]+@sha256:[0-9a-f]{64}"


def programs_of(commit: str) -> set[str]:
    """Return the programs that are not ours: images named with a digest by units, tests or the stand.

    The bases of our own images, in tools/containers/, are part of those images.
    """
    command = ["git", "grep", "-hoE", PINNED, commit, "--", "services", "libs", "tools/stand"]
    result = subprocess.run(command, cwd=ROOT, capture_output=True, text=True, check=False)
    if result.returncode > 1:
        raise SystemExit(f"{' '.join(command)} failed:\n{result.stderr}")
    return {image for image in result.stdout.split() if not image.startswith("example.org/")}


def concerns_everything(changed: list[str]) -> bool:
    """Tell whether a change touches these tools, which every target depends on."""
    return any(path.startswith(TOOLS) for path in changed)


def chosen(changed: list[str], services: list[str], programs: set[str], known: set[str]) -> list[str]:
    """Return the targets of a change; known are the programs its base already had."""
    if concerns_everything(changed):
        return ["repository", *services, *sorted(programs)]
    result = ["repository"] if any(LOCKED.search(path) for path in changed) else []
    every = any(path.startswith(BASES) for path in changed)
    result += [unit for unit in services if every or f"{unit}/Dockerfile" in changed]
    return result + sorted(programs - known)


def main() -> None:
    """Print the targets and the services whose images they need."""
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--base", default="", help="commit to compare with")
    arguments = parser.parse_args()
    # An all-zero base is what GitHub sends for the first push of a branch.
    base = arguments.base if arguments.base.strip("0") else ""
    services = sorted(unit for unit in find_units() if unit.startswith("services/"))
    changed = changed_files(base) if base else list(TOOLS)
    known = programs_of(base) if base else set()
    targets = chosen(changed, services, programs_of("HEAD"), known)
    print(f"targets={' '.join(targets)}")
    print(f"services={' '.join(target for target in targets if target in services)}")
    print(f"everything={str(concerns_everything(changed)).lower()}")


if __name__ == "__main__":
    main()
