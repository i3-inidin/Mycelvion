#!/usr/bin/env python3
"""Works out what of the supply chain a change touches (guideline 6.4).

An image consists of its base, the library of the compiler and the modules of the lock files. The
scan of the repository finds the modules, so a change to a lock file needs no image. A change to the
base or the compiler needs all images, and a change to these tools needs everything.
Prints "targets=...", "services=..." and "everything=..." for the workflows.
Usage: tools/supply-chain/targets.py [--base <commit>]   without a base: everything
       tools/supply-chain/targets.py --pinned            only the names of all pinned images
Licence: AGPL-3.0-only
"""

import argparse
import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "tools/ci"))

from changed_units import changed_files, find_units, image_of, images  # noqa: E402

TOOLS = ("tools/supply-chain/", ".github/workflows/supply-chain.yml")
BASES = "tools/containers/"
LOCKED = re.compile(
    r"(^|/)(go\.(mod|sum)|Cargo\.(toml|lock)|package\.json|pnpm-lock\.yaml)$"
    r"|^\.github/workflows/|^tools/rust/deny\.toml$"
)
DIGEST = "@sha256:[0-9a-f]{64}"
PINNED = "[a-z0-9][a-z0-9./_-]*:[A-Za-z0-9._-]+" + DIGEST


def git(*arguments: str) -> str:
    """Return what git prints. A search without a result has the status 1."""
    command = ["git", *arguments]
    result = subprocess.run(command, cwd=ROOT, capture_output=True, encoding="utf-8", check=False)
    if result.returncode > int(arguments[0] == "grep"):
        raise SystemExit(f"{' '.join(command)} failed:\n{result.stderr}")
    return result.stdout


def images_in(text: str) -> list[str]:
    """Return the images that a file names with a digest."""
    # Go needs two texts for a name that is longer than a line.
    joined = re.sub(r'"\s*\+\s*"', "", text)
    images = re.findall(PINNED, joined)
    if len(images) != len(re.findall(DIGEST, joined)):
        raise ValueError("a digest without the name of its image, which nobody can look at")
    return [image for image in images if not image.startswith("example.org/")]


def programs_of(commit: str, *, with_bases: bool = False) -> set[str]:
    """Return the programs that are not ours: images named with a digest by units, tests or the stand.

    The bases of our own images, in tools/containers/ and in the Dockerfile that a service has of its
    own, are part of those images, or only build them.
    """
    found = set()
    places = ("services", "libs", "tools/stand", BASES if with_bases else ":(exclude)services/*/Dockerfile")
    for file in git("grep", "-lE", DIGEST, commit, "--", *places).splitlines():
        try:
            found.update(images_in(git("show", file)))
        except ValueError as error:
            raise SystemExit(f"{file}: {error}") from error
    return found


def served_by(service: str) -> list[str]:
    """Return the units whose files are in the image of a service, such as the web application of K01."""
    units = [unit for unit in find_units() if unit.startswith("services/") and unit != service]
    return sorted(unit for unit in units if image_of(unit) == service)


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
    parser.add_argument("--pinned", action="store_true", help="print only the names of all pinned images")
    arguments = parser.parse_args()
    if arguments.pinned:
        print("\n".join(sorted(programs_of("HEAD", with_bases=True))))
        return
    # An all-zero base is what GitHub sends for the first push of a branch.
    base = arguments.base if arguments.base.strip("0") else ""
    services = images(find_units())
    changed = changed_files(base) if base else list(TOOLS)
    known = programs_of(base) if base else set()
    targets = chosen(changed, services, programs_of("HEAD"), known)
    print(f"targets={' '.join(targets)}")
    print(f"services={' '.join(target for target in targets if target in services)}")
    print(f"everything={str(concerns_everything(changed)).lower()}")


if __name__ == "__main__":
    main()
