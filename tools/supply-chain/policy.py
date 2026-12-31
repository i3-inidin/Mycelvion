"""Decides which known vulnerabilities and licences stop a change (guideline 6.4).

A vulnerability stops it when a version without it exists and it is rated high, critical or not at
all, and always when it is known to be exploited. Every other one is listed. An entry in
exceptions.toml lets a finding through for a time and says why.
"""

import datetime
import fnmatch
import re
import tomllib
from collections.abc import Sequence
from dataclasses import dataclass
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
EXCEPTIONS = ROOT / "tools/supply-chain/exceptions.toml"
SOURCES = ROOT / "tools/supply-chain/sources.toml"
# One list for all languages; cargo deny reads the same file for Rust.
LICENCES = ROOT / "tools/rust/deny.toml"
STOPPING = {"Critical", "High", "Unknown"}
LONGEST = datetime.timedelta(days=90)
# The kinds of exceptions that end, and what each needs to say.
NEEDS = {"vulnerability": "either names or a path", "unread": "a path"}
OWN = "pkg:golang/github.com/i3-inidin/"
# cargo deny checks the licences of Rust, and the licence of an action does not reach our programs.
LICENSED = ("pkg:golang/", "pkg:npm/")


@dataclass(frozen=True)
class Finding:
    """A known vulnerability of one package in one target."""

    target: str
    package: str
    version: str
    names: tuple[str, ...]
    severity: str
    fixed: tuple[str, ...]
    exploited: bool
    places: tuple[str, ...]

    @property
    def stops(self) -> bool:
        """Tell whether it may not stay as it is."""
        return self.exploited or (bool(self.fixed) and self.severity in STOPPING)

    def __str__(self) -> str:
        """Describe the finding in one line."""
        rating = "known to be exploited" if self.exploited else f"rated {self.severity.lower()}"
        way_out = f"fixed in {' or '.join(self.fixed)}" if self.fixed else "no version without it"
        return f"{self.package} {self.version}: {self.names[0]}, {rating}, {way_out} ({', '.join(self.places)})"


@dataclass(frozen=True)
class Accepted:
    """An entry of exceptions.toml that ends: some findings, one file of an image, or unread files."""

    target: str
    reason: str
    until: datetime.date
    names: tuple[str, ...] = ()
    path: str = ""

    def covers(self, finding: Finding) -> bool:
        """Tell whether a finding is the one that was accepted."""
        if not finding.target.startswith(self.target):
            return False
        return bool({*self.names} & {*finding.names}) if self.names else {*finding.places} == {self.path}

    def explains(self, target: str, path: str) -> bool:
        """Tell whether it is about a file that the scanner could not read."""
        return target.startswith(self.target) and fnmatch.fnmatchcase(path, self.path)

    def __str__(self) -> str:
        """Describe the entry in one line."""
        return f"{self.target}, {', '.join(self.names) or self.path}, until {self.until}: {self.reason}"


def findings(target: str, report: dict) -> list[Finding]:
    """Return the vulnerabilities of a report of grype, each package and version once."""
    places: dict[tuple, set[str]] = {}
    for match in report["matches"]:
        found, package, related = match["vulnerability"], match["artifact"], match["relatedVulnerabilities"]
        names = {found["id"], *(each["id"] for each in related)}
        ordered = tuple(sorted(names, key=lambda name: (not name.startswith("CVE-"), name)))
        fixed = tuple(found["fix"]["versions"]) if found["fix"]["state"] == "fixed" else ()
        exploited = any(each.get("knownExploited") for each in (found, *related))
        key = (package["name"], package["version"], ordered, found.get("severity") or "Unknown", fixed, exploited)
        paths = {location["path"] for location in package["locations"]}
        places.setdefault(key, set()).update(paths)
    return [Finding(target, *key, tuple(sorted(paths))) for key, paths in places.items()]


def accepted(
    entries: dict[str, list[dict]], today: datetime.date
) -> tuple[dict[str, list[Accepted]], list[str], list[str]]:
    """Return the exceptions that hold today by kind, the faulty ones and remarks about the others."""
    valid, faulty, remarks = {kind: [] for kind in NEEDS}, [], []
    for kind, entry in ((kind, entry) for kind in NEEDS for entry in entries.get(kind, [])):
        each = Accepted(**{**entry, "names": tuple(entry.get("names", ()))})
        if bool(each.names) == bool(each.path) or (kind == "unread" and each.names):
            faulty.append(f"exception {each}: needs {NEEDS[kind]}")
        elif not each.reason.strip():
            faulty.append(f"exception {each}: needs a reason")
        elif each.until - today > LONGEST:
            faulty.append(f"exception {each}: ends later than {LONGEST.days} days from now")
        elif each.until < today:
            remarks.append(f"exception {each}: has ended")
        else:
            valid[kind].append(each)
    return valid, faulty, remarks


def permitted(expression: str, allowed: set[str]) -> bool:
    """Tell whether an SPDX expression leaves a choice that is allowed."""
    words = re.findall(r"[()]|[^\s()]+", expression)

    def one() -> bool:
        word = words.pop(0)
        if word == "(":
            result = choice()
            words.pop(0)
            return result
        if words[:1] == ["WITH"]:
            del words[:2]  # an exception only adds rights
        return word in allowed

    def every() -> bool:
        result = one()
        while words[:1] == ["AND"]:
            words.pop(0)
            result = one() and result
        return result

    def choice() -> bool:
        result = every()
        while words[:1] == ["OR"]:
            words.pop(0)
            result = every() or result
        return result

    return choice()


def licence_names(component: dict) -> set[str]:
    """Return the licences a bill of materials names for a component."""
    names = set()
    for entry in component.get("licenses", []):
        licence = entry.get("license", {})
        names.add(entry.get("expression") or licence.get("id") or licence["name"])
    return names


def licence_problems(bill: dict, allowed: set[str], entries: Sequence[dict]) -> list[str]:
    """Return the packages whose licences are not all allowed.

    A text that the scanner does not know has the name of its digest; an entry with this text says
    which licence a person has recognised in it. An entry without a text allows one package a
    licence that is not in the list.
    """
    known = {(each["package"], each["text"]): each["licence"] for each in entries if "text" in each}
    single = {(each["package"], each["licence"]) for each in entries if "text" not in each}
    problems = set()
    for component in bill.get("components", []):
        origin = component.get("purl", "")
        if not origin.startswith(LICENSED) or origin.startswith(OWN):
            continue
        name = component["name"]
        licences = {known.get((name, licence), licence) for licence in licence_names(component)}
        others = {licence for licence in licences if (name, licence) not in single}
        refused = sorted(licence for licence in others if not permitted(licence, allowed))
        if refused or not licences:
            problems.add(f"{name} {component.get('version', '')}: {', '.join(refused) or 'names no licence'}")
    return sorted(problems)


def allowed_licences() -> set[str]:
    """Return the licences a dependency may have (ADR-0011 and ADR-0041)."""
    return set(tomllib.loads(LICENCES.read_text(encoding="utf-8"))["licenses"]["allow"])


def sources() -> dict[str, dict[str, str]]:
    """Return the lock files of the programs whose images do not say what is in them."""
    return tomllib.loads(SOURCES.read_text(encoding="utf-8"))


def exceptions() -> dict[str, list[dict]]:
    """Return the entries of exceptions.toml by kind."""
    return tomllib.loads(EXCEPTIONS.read_text(encoding="utf-8"))
