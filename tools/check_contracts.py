#!/usr/bin/env python3
"""Checks contracts and documents for broken structure and references.

Checks (each failure is printed as "path: message"):
1. Every YAML and JSON file under contracts/ parses.
2. Every file with a top-level "$schema" is a valid JSON Schema (draft 2020-12).
3. Every "$ref" with a file part points to an existing file, and its JSON pointer resolves.
4. Every relative link in Markdown files resolves to an existing file or directory.
5. Every error catalogue matches contracts/error-catalogue.schema.yaml and names each code once.
6. No pattern in a contract looks ahead, looks behind or refers back; not every language can check
   such a pattern.
7. Every component directory has hld.md and lld.md and is listed in docs/components/README.md;
   every ADR file is listed in docs/decisions/README.md and every listed ADR exists.
8. Every service has a unit.json, and one unit.<part>.json for every further unit of its program. They match
   contracts/k18-unit.schema.yaml and name the directory and the part.
9. The collector of K15 keeps exactly the names of contracts/k15-telemetry.yaml.
10. The alert rules and the dashboards of K15 use only measurements and labels of that contract, and
   every alert has its tests.
11. No comma cuts off the end of a text: YAML reads { description: Names, in order } as two members.
12. The readiness check of K18 knows every item of the installation guide with the same steps, and every step
   names an item.

Usage: tools/check_contracts.py   Exit code 1 if any check fails. Licence: AGPL-3.0-only
"""

import json
import re
import sys
from pathlib import Path
from urllib.parse import unquote

import yaml
from contracts import alert_rules, dashboards, guide
from jsonschema import Draft202012Validator
from jsonschema.exceptions import SchemaError

ROOT = Path(__file__).resolve().parent.parent
SKIP = {".git", "node_modules"}
# Lookahead, lookbehind and references to a group; RE2 (Go, Rust) has none of them.
UNPORTABLE = re.compile(r"\(\?<?[=!]|\\[1-9]")
# The members of a contract that may say "null".
EMPTY = {"const", "default", "example"}
# How the collector keeps names and covers people: a place and a list in JSON, or a place and a text.
KEPT = re.compile(r"keep_keys\((resource|datapoint|span|log)\.attributes, (\[.*\])\)")
SENDER = 'set(resource.attributes["service.name"], otelcol.client.metadata["mycelvion-caller"][0])'
MARKED = re.compile(r'set\((datapoint|span|log)\.attributes\["(\w+)"\], [^\n]*')
COVERED = re.compile(r'replace\w+\((datapoint|span|log)\.\w+, (?:"value", )?("\\\\b[^"]*"), "\[person\]"\)')
LINK = re.compile(r"\[[^\]]*\]\(([^)\s]+)(?:\s+\"[^\"]*\")?\)")
errors: list[str] = []


def fail(path: Path, message: str) -> None:
    """Record one failure."""
    errors.append(f"{path.relative_to(ROOT)}: {message}")


def files(base: str, pattern: str) -> list[Path]:
    """Return the files below a directory that match a glob pattern, outside .git and node_modules."""
    return sorted(p for p in (ROOT / base).rglob(pattern) if p.is_file() and not SKIP & set(p.parts))


def load(path: Path) -> object:
    """Parse a YAML or JSON file."""
    text = path.read_text(encoding="utf-8")
    return json.loads(text) if path.suffix == ".json" else yaml.safe_load(text)


def resolve_pointer(document: object, pointer: str) -> bool:
    """Tell whether a JSON pointer resolves in a document."""
    node = document
    for raw in [p for p in pointer.split("/") if p]:
        part = unquote(raw).replace("~1", "/").replace("~0", "~")
        if isinstance(node, dict) and part in node:
            node = node[part]
        elif isinstance(node, list) and part.isdigit() and int(part) < len(node):
            node = node[int(part)]
        else:
            return False
    return True


def texts(node: object, key: str) -> list[str]:
    """Collect every text a parsed document has under a key, e.g. "$ref"."""
    found: list[str] = []
    stack = [node]
    while stack:
        item = stack.pop()
        if isinstance(item, dict):
            text = item.get(key)
            if isinstance(text, str):
                found.append(text)
            stack.extend(item.values())
        elif isinstance(item, list):
            stack.extend(item)
    return found


def cut_ends(node: object) -> list[str]:
    """Return the members without a value: what stands behind a comma in a text without quotes."""
    found: list[str] = []
    stack = [node]
    while stack:
        item = stack.pop()
        if isinstance(item, dict):
            found.extend(str(key) for key, value in item.items() if value is None and key not in EMPTY)
            stack.extend(item.values())
        elif isinstance(item, list):
            stack.extend(item)
    return found


def check_ref(path: Path, document: object, ref: str, cache: dict[Path, object]) -> None:
    """Check that one "$ref" points to an existing file and fragment."""
    if ref.startswith(("http://", "https://", "urn:")):
        return
    file_part, _, pointer = ref.partition("#")
    target = (path.parent / file_part).resolve() if file_part else path
    if not target.is_file():
        fail(path, f"$ref {ref}: file not found")
        return
    if target not in cache:
        cache[target] = document if target == path else load(target)
    if pointer and not resolve_pointer(cache[target], pointer):
        fail(path, f"$ref {ref}: pointer does not resolve")


def check_contracts() -> None:
    """Run checks 1 to 3, 6 and 11 on every contract file."""
    cache: dict[Path, object] = {}
    for path in files("contracts", "*.yaml") + files("contracts", "*.json"):
        try:
            document = load(path)
        except (yaml.YAMLError, json.JSONDecodeError) as exc:
            fail(path, f"does not parse: {exc}")
            continue
        cache[path.resolve()] = document
        if isinstance(document, dict) and "$schema" in document:
            try:
                Draft202012Validator.check_schema(document)
            except SchemaError as exc:
                fail(path, f"invalid JSON Schema: {exc.message}")
        for ref in texts(document, "$ref"):
            check_ref(path.resolve(), document, ref, cache)
        for pattern in texts(document, "pattern"):
            if UNPORTABLE.search(pattern):
                fail(path, f"pattern {pattern} cannot be checked in every language")
        # A corpus holds values to test with, and "null" is one of them.
        for end in [] if path.stem.endswith("-corpus") else cut_ends(document):
            fail(path, f'"{end}" has no value; a text with a comma needs quotes')


def check_error_catalogues() -> None:
    """Run check 5 on the shared error reasons and every component's catalogue (ADR-0042)."""
    validator = Draft202012Validator(load(ROOT / "contracts/error-catalogue.schema.yaml"))
    paths = [ROOT / "contracts/error-reasons.yaml", *files("contracts", "k[0-9][0-9]-errors.yaml")]
    shared = {entry["code"] for entry in load(paths[0])["errors"]}
    for path in paths:
        document = load(path)
        for problem in validator.iter_errors(document):
            fail(path, f"{problem.json_path}: {problem.message}")
        codes = [entry.get("code") for entry in document.get("errors", [])]
        for code in sorted({code for code in codes if codes.count(code) > 1}):
            fail(path, f"{code} listed twice")
        if path != paths[0]:
            for code in sorted(shared & set(codes)):
                fail(path, f"{code} is already a shared reason")
            component = path.name.split("-", 1)[0]
            if document.get("x-mycelvion-contract") != f"{component}.errors.v1":
                fail(path, f"x-mycelvion-contract is not {component}.errors.v1")


def check_links() -> None:
    """Run check 4 on every Markdown file."""
    for path in files(".", "*.md"):
        text = re.sub(r"```.*?```", "", path.read_text(encoding="utf-8"), flags=re.S)
        for target in LINK.findall(text):
            if re.match(r"^[a-z][a-z0-9+.-]*:", target) or target.startswith("#"):
                continue
            file_part = unquote(target.split("#", 1)[0])
            if file_part and not (path.parent / file_part).exists():
                fail(path, f"link target not found: {target}")


def check_indexes() -> None:
    """Run check 7 on the component and ADR indexes."""
    components = ROOT / "docs/components"
    index = (components / "README.md").read_text(encoding="utf-8")
    for directory in sorted(p for p in components.iterdir() if p.is_dir()):
        for name in ("hld.md", "lld.md"):
            if not (directory / name).is_file():
                fail(directory, f"{name} missing")
        if f"({directory.name}/)" not in index:
            fail(components / "README.md", f"{directory.name} not listed")
    decisions = ROOT / "docs/decisions"
    listed = set(re.findall(r"\((ADR-\d{4})\.md\)", (decisions / "README.md").read_text(encoding="utf-8")))
    present = {p.stem for p in decisions.glob("ADR-*.md")}
    for name in sorted(present - listed):
        fail(decisions / "README.md", f"{name} not listed")
    for name in sorted(listed - present):
        fail(decisions / "README.md", f"{name} listed but missing")


def check_units() -> None:
    """Run check 8 on the descriptions of every service (ADR-0043)."""
    validator = Draft202012Validator(load(ROOT / "contracts/k18-unit.schema.yaml"))
    for directory in sorted(path for path in (ROOT / "services").iterdir() if path.is_dir()):
        if not (directory / "unit.json").is_file():
            fail(directory / "unit.json", "is missing")
        for path in sorted(directory.glob("unit*.json")):
            document = load(path)
            for problem in validator.iter_errors(document):
                fail(path, f"{problem.json_path}: {problem.message}")
            if document.get("unit") != directory.name:
                fail(path, f"describes another unit: {document.get('unit')}")
            part = document.get("part")
            if path.name != (f"unit.{part}.json" if part else "unit.json"):
                fail(path, f"describes another unit of the program: {part or 'the first one'}")
            server = document.get("served_by")
            if server and not (ROOT / "services" / server / "unit.json").is_file():
                fail(path, f"is served by a unit that does not exist: {server}")


def check_collector() -> None:
    """Run check 9 on the filter of the collector (K15 LLD 2)."""
    contract = load(ROOT / "contracts/k15-telemetry.yaml")
    path = ROOT / "services/k15-collector/files/collector.yaml"
    rules = load(path)["processors"]["transform"]
    signals = {"metric": "datapoint", "trace": "span", "log": "log"}
    places = {"metric": {"all"}, "trace": {"all", "steps"}, "log": {"all", "steps", "logs"}}
    for signal, place in signals.items():
        statements = [line for group in rules[f"{signal}_statements"] for line in group["statements"]]
        kept = {found[1]: json.loads(found[2]) for line in statements if (found := KEPT.fullmatch(line))}
        names = [each["name"] for each in contract["names"] if each["place"] in places[signal]]
        if kept.get(place) != names:
            fail(path, f"{signal}: the names are not those of contracts/k15-telemetry.yaml")
        if kept.get("resource") != [each["name"] for each in contract["sender"]]:
            fail(path, f"{signal}: the names for the sender are not those of the contract")
        # The name of the sender comes from its certificate, not from its report.
        if SENDER not in statements:
            fail(path, f"{signal}: the name of the sender is not that of its certificate")
        marks = {found.groups() for line in statements if (found := MARKED.fullmatch(line))}
        if marks != {(place, each["name"]) for each in contract["collector"]}:
            fail(path, f"{signal}: the marks of the collector are not those of the contract")
        covered = [json.loads(found[2]) for line in statements if (found := COVERED.fullmatch(line))]
        if set(covered) != {contract["values"]["person"]} or len(covered) != (2 if place == "log" else 1):
            fail(path, f"{signal}: people are not covered as the contract says")


def main() -> int:
    """Run all checks and report the result."""
    check_contracts()
    check_error_catalogues()
    check_links()
    check_indexes()
    check_units()
    check_collector()
    alert_rules.check(ROOT, fail)
    dashboards.check(ROOT, fail)
    guide.check(ROOT, fail)
    for line in errors:
        print(line)
    print(f"{len(errors)} problem(s)" if errors else "contracts and documents: ok")
    return 1 if errors else 0


if __name__ == "__main__":
    sys.exit(main())
