#!/usr/bin/env python3
"""Describes what comes from others and checks it (guideline 6.4).

For every target it writes a bill of materials (CycloneDX) with syft, looks for known
vulnerabilities with grype and judges both with policy.py. A program that syft cannot tell what it
is made of is a problem as well, because nobody can look for its faults.
Usage: tools/supply-chain/scan.py --results <directory> <target>...
  repository           the lock files and the actions of the workflows
  services/<unit>      the image that tools/containers/build.sh made of it
  <image>@sha256:...   a pinned program that is not ours, with its lock file if sources.toml has one
Licence: AGPL-3.0-only
"""

import argparse
import datetime
import hashlib
import json
import os
import subprocess
import sys
import urllib.request
from collections import Counter
from dataclasses import dataclass, field
from pathlib import Path

import policy
from targets import served_by

ROOT = Path(__file__).resolve().parents[2]
SETTINGS = {
    "GRYPE_CHECK_FOR_APP_UPDATE": "false",
    "SYFT_CHECK_FOR_APP_UPDATE": "false",
    # A lock file does not name licences; they are in the module itself.
    "SYFT_GOLANG_SEARCH_REMOTE_LICENSES": "true",
    "SYFT_GOLANG_USE_PACKAGES_LIB": "false",
    "SYFT_JAVASCRIPT_SEARCH_REMOTE_LICENSES": "true",
    "SYFT_JAVASCRIPT_INCLUDE_DEV_DEPENDENCIES": "true",
}
# What the bill of materials of an image must name, by the manifest of the unit inside it.
BUILT_FROM = {"go.mod": "pkg:golang/", "Cargo.toml": "pkg:cargo/", "package.json": "pkg:npm/"}


@dataclass(frozen=True)
class Scan:
    """What the scanners say about one place."""

    bill: dict
    report: dict
    files: list[dict]


@dataclass
class Result:
    """What was found in one target."""

    target: str
    packages: int = 0
    problems: list[str] = field(default_factory=list)
    accepted: list[str] = field(default_factory=list)
    listed: list[policy.Finding] = field(default_factory=list)


def tag() -> str:
    """Return the tag build.sh gives the images."""
    command = ["git", "rev-parse", "--short=12", "HEAD"]
    commit = subprocess.run(command, cwd=ROOT, capture_output=True, text=True, check=True).stdout.strip()
    return os.environ.get("IMAGE_TAG") or commit


def file_name(target: str) -> str:
    """Return the name of a target as a part of file names."""
    return target.replace("/", "_").replace(":", "_").replace(" ", "_")


def lock_file(name: str, source: dict[str, str], results: Path) -> Path:
    """Fetch the lock file of a program and return its directory."""
    with urllib.request.urlopen(source["lock"], timeout=60) as answer:
        content = answer.read()
    if hashlib.sha256(content).hexdigest() != source["sha256"]:
        raise SystemExit(f"{source['lock']} is not the file that sources.toml names")
    place = results / file_name(f"{name} source")
    place.mkdir(exist_ok=True)
    (place / source["lock"].rsplit("/", 1)[1]).write_bytes(content)
    return place


def described(target: str) -> tuple[str, str]:
    """Return the name of a target and where syft reads it."""
    if target == "repository":
        return target, "dir:."
    if target.startswith("services/"):
        name = target.removeprefix("services/")
        return name, f"docker:mycelvion/{name}:{tag()}"
    return target.split("@")[0], f"registry:{target}"


def scanned(source: str, name: str, results: Path) -> Scan:
    """Write the bill of materials of a source and the report about it, and return both."""
    kinds = ("cdx", "vulnerabilities", "files")
    bill, report, inventory = (results / f"{file_name(name)}.{kind}.json" for kind in kinds)
    # The files of git are no part of the repository, and a branch can have the name of a program.
    limits = ["--exclude", "./.git/**"] if source == "dir:." else []
    outputs = ["--output", f"cyclonedx-json={bill}", "--output", f"syft-json={inventory}"]
    environment = {**os.environ, **SETTINGS}
    for command in (
        ["syft", "scan", source, "--quiet", "--source-name", name, *limits, *outputs],
        ["grype", f"sbom:{bill}", "--quiet", "--output", "json", "--file", str(report)],
    ):
        subprocess.run(command, cwd=ROOT, env=environment, check=True)
    read = [json.loads(path.read_text(encoding="utf-8")) for path in (bill, report, inventory)]
    inventory.unlink()  # longer than all the others together, and nobody else needs it
    return Scan(read[0], read[1], read[2]["files"])


def packages(bill: dict) -> int:
    """Count what a bill of materials names besides the single files of an image."""
    return sum(component["type"] != "file" for component in bill.get("components", []))


def missing_content(target: str, bill: dict) -> list[str]:
    """Return a problem for each unit in an image of ours that does not say what it is built from."""
    if not target.startswith("services/"):
        return []
    names = [component.get("purl", "") for component in bill.get("components", [])]
    problems = []
    for unit in (target, *served_by(target)):
        kinds = tuple(kind for manifest, kind in BUILT_FROM.items() if (ROOT / unit / manifest).is_file())
        if not any(name.startswith(kinds) for name in names):
            problems.append(
                f"the bill of materials names nothing of {' or '.join(kinds)} for {unit}, "
                "so nobody can look for its faults"
            )
    return problems


def needs_nothing(path: str) -> bool:
    """Tell whether it is the lock file of a package of ours that uses nothing from others."""
    file = ROOT / path.lstrip("/")
    if file.name != "pnpm-lock.yaml" or not file.is_file():
        return False
    manifest = json.loads(file.with_name("package.json").read_text(encoding="utf-8"))
    used = [kind for name, kind in manifest.items() if name.lower().endswith("dependencies")]
    return all(version.startswith("link:") for kind in used for version in kind.values())


def judge_files(result: Result, files: list[dict], valid: list[policy.Accepted]) -> None:
    """Add the files that syft could not read or cannot tell what they are made of."""
    explained = policy.sources().get(result.target, {}).get("file")
    accepted = Counter()
    for file in files:
        path, reasons = file["location"]["path"], file.get("unknowns")
        if not reasons or path == explained or (result.target == "repository" and needs_nothing(path)):
            continue
        if entry := next((each for each in valid if each.explains(result.target, path)), None):
            accepted[entry] += 1
        else:
            result.problems.append(f"{path}: {'; '.join(reasons)}")
    for entry, count in accepted.items():
        result.accepted.append(f"{entry.path}, {count} files, until {entry.until}: {entry.reason}")


def judge_packages(result: Result, scan: Scan, valid: list[policy.Accepted]) -> None:
    """Count the packages and add what is known about their faults."""
    result.packages += packages(scan.bill)
    for finding in policy.findings(result.target, scan.report):
        if entry := next((each for each in valid if each.covers(finding)), None):
            result.accepted.append(f"{finding} until {entry.until}: {entry.reason}")
        elif finding.stops:
            result.problems.append(str(finding))
        else:
            result.listed.append(finding)


def looked_at(target: str, results: Path, valid: dict[str, list[policy.Accepted]]) -> Result:
    """Look at one target, and at the lock file of its source if it does not say what is in it."""
    name, place = described(target)
    result, scan = Result(name), scanned(place, name, results)
    result.problems += missing_content(target, scan.bill)
    if target == "repository" or target.startswith("services/"):
        entries = [each for each in policy.exceptions().get("licence", []) if target.startswith(each["target"])]
        result.problems += policy.licence_problems(scan.bill, policy.allowed_licences(), entries)
    judge_files(result, scan.files, valid["unread"])
    judge_packages(result, scan, valid["vulnerability"])
    if source := policy.sources().get(name):
        scan = scanned(f"dir:{lock_file(name, source, results)}", f"{name} source", results)
        judge_packages(result, scan, valid["vulnerability"])
    return result


def summary(results: list[Result], faulty: list[str], remarks: list[str]) -> str:
    """Return the outcome as Markdown; nothing that was found is left out."""
    lines = ["### What comes from others", "", "| Target | Packages | Stops | Accepted for a time | Listed |"]
    lines.append("|---|---|---|---|---|")
    for each in results:
        ratings = Counter(finding.severity.lower() for finding in each.listed)
        listed = ", ".join(f"{count} {rating}" for rating, count in ratings.most_common()) or "0"
        lines.append(f"| {each.target} | {each.packages} | {len(each.problems)} | {len(each.accepted)} | {listed} |")
    for heading, notes in (("Faulty exceptions", faulty), ("Exceptions to look at", remarks)):
        if notes:
            lines += ["", f"**{heading}**", "", *(f"- {note}" for note in notes)]
    for each in results:
        for heading, notes in (
            ("stops", each.problems),
            ("accepted for a time", each.accepted),
            ("listed: rated lower, or no version without it yet", sorted(map(str, each.listed))),
        ):
            if notes:
                opened = " open" if heading == "stops" else ""
                lines += ["", f"<details{opened}><summary>{each.target}: {heading} ({len(notes)})</summary>", ""]
                lines += [*(f"- {note}" for note in notes), "", "</details>"]
    return "\n".join(lines) + "\n"


def main() -> int:
    """Look at every target and return 1 if something stops the change."""
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--results", required=True, type=Path, help="directory for the reports")
    parser.add_argument("targets", nargs="+")
    arguments = parser.parse_args()
    place = arguments.results.resolve()
    place.mkdir(parents=True, exist_ok=True)
    today = datetime.datetime.now(tz=datetime.UTC).date()
    valid, faulty, remarks = policy.accepted(policy.exceptions(), today)
    results = []
    for target in arguments.targets:
        result = looked_at(target, place, valid)
        results.append(result)
        for problem in result.problems:
            print(f"::error::{result.target}: {problem}")
        print(f"looked at {result.target}, {result.packages} packages", flush=True)
    text = summary(results, faulty, remarks)
    print(text)
    if page := os.environ.get("GITHUB_STEP_SUMMARY"):
        with Path(page).open("a", encoding="utf-8") as file:
            file.write(text)
    for entry in faulty:
        print(f"::error file=tools/supply-chain/exceptions.toml::{entry}")
    return int(bool(faulty) or any(each.problems for each in results))


if __name__ == "__main__":
    sys.exit(main())
