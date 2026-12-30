"""Finds the contracts in a directory and reads what each one says about itself.

A contract is one file with an identifier and a version of its own. Files with another part in their
name (k02-identity.schemas.yaml, k02-identity.plans.yaml, k13-event-types.operations.yaml) belong to
the contract of that name and share its version (interface catalogue 2).
"""

import re
from dataclasses import dataclass, field
from pathlib import Path

from schemas import read

CONSUMERS = "x-mycelvion-consumers"
COMMON = "common.yaml"
KINDS = {"asyncapi", "openapi", "schema"}
SUFFIXES = {".cedarschema", ".json", ".yaml"}
IDENTIFIER = re.compile(r"\(contract ([a-z0-9.-]+)\)")
# JSON Schema and Cedar have no field for a version; there the text says it.
VERSION = re.compile(r"\bVersion (\d+\.\d+\.\d+)\b")
SEMANTIC = re.compile(r"\d+\.\d+\.\d+")
OTHER_FILE = re.compile(r"[\"']?([a-z0-9][a-z0-9.-]*\.(?:yaml|json))#/")


@dataclass
class Contract:
    """One contract file with what it declares; empty where it declares nothing."""

    path: Path
    identifier: str
    version: str
    consumers: list[str]
    document: dict = field(repr=False)


def is_contract(path: Path) -> bool:
    """Tell whether a file is a contract and not a part of one."""
    parts = path.name.split(".")[1:-1]
    return path.suffix in SUFFIXES and (not parts or (len(parts) == 1 and parts[0] in KINDS))


def declared(path: Path) -> Contract:
    """Read one contract file."""
    text = path.read_text(encoding="utf-8")
    document = {} if path.suffix == ".cedarschema" else read(path)
    information = document.get("info", document)
    identifier = information.get("x-mycelvion-contract") or document.get("contract")
    if not identifier:
        found = IDENTIFIER.search(text)
        identifier = "common types" if path.name == COMMON else found[1] if found else ""
    version = information.get("version")
    if not (isinstance(version, str) and SEMANTIC.fullmatch(version)):
        found = VERSION.search(" ".join(text.split()))
        version = found[1] if found else ""
    return Contract(path, identifier, version, information.get(CONSUMERS, []), document)


def contracts(directory: Path) -> dict[str, Contract]:
    """Return every contract of a directory by its identifier, or by its file name without one."""
    found = [declared(path) for path in sorted(directory.iterdir()) if path.is_file() and is_contract(path)]
    return {contract.identifier or contract.path.name: contract for contract in found}


def files_of(path: Path) -> set[str]:
    """Return the names of all files a contract consists of: its own, its parts and what they refer to."""
    stem = path.name.split(".")[0]
    # The second file of the catalogue of evidence types is not referred to by the first one.
    parts = {each.name for each in path.parent.glob(f"{stem}.*") if not is_contract(each)}
    waiting, known = {path.name, *parts}, set()
    while waiting:
        name = waiting.pop()
        known.add(name)
        target = path.parent / name
        if target.is_file():
            waiting |= set(OTHER_FILE.findall(target.read_text(encoding="utf-8"))) - known
    return known
