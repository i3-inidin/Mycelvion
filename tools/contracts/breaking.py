"""Finds out what a change to a contract breaks for those who hold its old version.

Calls are compared by oasdiff and buf, which know in which direction a schema is used. Everything
else is compared here, always in both directions: events and documents are kept, so a reader of the
new version meets old ones, and while an installation is updated a reader of the old version meets
new ones. What cannot be judged counts as breaking.
"""

import json
import os
import re
import subprocess
from pathlib import Path

from declared import COMMON, CONSUMERS, Contract
from differences import Comparison, Difference
from event_types import RELEASED
from generate import generate
from schemas import SchemaCollector

# How the entries of a catalogue are told apart.
NAMES = ("id", "name", "code", "pattern", "form")
BREAKING_FOUND = 100  # the exit code of buf when it has found something
PROTO = re.compile(r'"([^"]+\.proto)"')


def run(command: list[str], accepted: tuple[int, ...] = (0,)) -> str:
    """Run a comparison tool and return its output; anything but an accepted exit code is an error."""
    result = subprocess.run(command, capture_output=True, text=True, encoding="utf-8", check=False)
    if result.returncode not in accepted:
        raise SystemExit(f"{' '.join(command)} failed:\n{result.stdout}{result.stderr}")
    return result.stdout


def described(found: list[Difference], *, sent: bool = True, received: bool = True) -> list[str]:
    """Return the differences that break somebody.

    What the provider sends must not become wider for readers of the old version; what it receives
    must not become narrower for senders of the old version.
    """
    return [f"{each.place}: {each.text}" for each in found if (sent and each.widens) or (received and each.narrows)]


def definitions(document: dict) -> dict:
    """Return the schemas of a generated document by name."""
    return document.get("schemas", {}).get("$defs", {})


def comparison(before: dict, after: dict) -> Comparison:
    """Return a comparison of the schemas of two generated documents; common types are left out."""
    return Comparison(definitions(before), definitions(after), "common.")


def named(name: str) -> dict:
    """Return a reference to a schema of a generated document."""
    return {"$ref": f"#/$defs/{name}"}


def lost_consumers(before: list[str], after: list[str]) -> list[str]:
    """Return who is no longer among the consumers."""
    return [] if "all" in after else [name for name in before if name not in after]


def refused(old: dict, new: dict) -> list[str]:
    """Return the callers of an operation that proved who they are as the old version says, in vain."""
    if old["security"] is None or new["security"] is None:
        return []  # one of them says nothing; declarations.py refuses that
    forms = [set(form) for form in new["security"]] or [set()]
    # Whoever brings more than is asked for is served.
    lost = [form for form in old["security"] or [[]] if not any(needed <= set(form) for needed in forms)]
    return [f"{old['id']}: callers with {' and '.join(form) or 'nothing'} are refused" for form in lost]


def streams(schemas: Comparison, old: dict, new: dict) -> list[str]:
    """Compare the events of a stream; oasdiff does not know them."""
    name, now = old["id"], new.get("events", {})
    for event, schema in old.get("events", {}).items():
        if event in now:
            schemas.compare(named(schema), named(now[event]), f"{name}: event {event}")
    return [f"{name}: event {event} of the stream is gone" for event in old.get("events", {}) if event not in now]


def operations(old: Path, new: Path, before: dict, after: dict) -> list[str]:
    """Compare the operations of an OpenAPI contract."""
    output = run(["oasdiff", "breaking", old.as_posix(), new.as_posix(), "--flatten-allof", "--format", "json"])
    # refused() compares who is let in; it knows that more proof than asked for is no fault.
    entries = [each for each in json.loads(output or "[]") if "security" not in each["id"]]
    result = [f"{each.get('operation', '')} {each.get('path', '')}: {each['text']}".strip() for each in entries]
    now = {each["id"]: each for each in after["operations"]}
    schemas, lost = comparison(before, after), {}
    for operation in before["operations"]:
        current = now.get(operation["id"])
        if current is None:
            continue  # reported above by its path
        result += refused(operation, current) + streams(schemas, operation, current)
        earlier = operation.get("consumers", before["consumers"])
        for name in lost_consumers(earlier, current.get("consumers", after["consumers"])):
            lost.setdefault(name, []).append(operation["id"])
    result += [f"{name} may no longer call {', '.join(names)}" for name, names in lost.items()]
    return result + described(schemas.found)


def events(before: dict, after: dict) -> list[str]:
    """Compare the events of an AsyncAPI contract."""
    now = {(each["subject"], each["message"]): each["schema"] for each in after["events"]}
    schemas, result = comparison(before, after), []
    for event in before["events"]:
        place = f"{event['message']} on {event['subject']}"
        schema = now.get((event["subject"], event["message"]))
        if schema is None:
            result.append(f"{place} is gone")
        else:
            schemas.compare(named(event["schema"]), named(schema), place)
    return result + described(schemas.found)


def evidence_types(before: dict, after: dict, released: dict) -> list[str]:
    """Compare the catalogue of evidence types; K13 only receives entries.

    K13 checks an entry against the version that it names. So each version that was written is compared
    with the one that has the same number now, wherever the catalogue has it.
    """
    listed = [*released["released"], *after.get("next", []), *after["types"]]
    now = {(each["type"], each["version"]): each for each in listed}
    schemas, result = Comparison(definitions(before), definitions(released) | definitions(after), "common."), []
    for old in before["types"]:
        new = now.get((old["type"], old["version"]))
        if new is None:
            result.append(f"{old['type']} version {old['version']} is gone")
            continue
        lost = lost_consumers(old["writers"], new["writers"])
        result += [f"{name} may no longer write {old['type']}" for name in lost]
        if new["exact"] and not old["exact"]:
            result.append(f"{old['type']}: only {', '.join(new['writers'])} may write it, and no other unit")
        for part in ("fields", "persons"):
            schema = [named(each[part]) if each[part] else False for each in (old, new)]
            if schema != [False, False]:
                schemas.compare(*schema, f"{old['type']} {part}")
    return result + described(schemas.found, sent=False)


def errors(before: Contract, after: Contract) -> list[str]:
    """Compare the codes of an error catalogue; callers rely on the code and on what it asks them to do."""
    now, result = {each["code"]: each for each in after.document["errors"]}, []
    for old in before.document["errors"]:
        new = now.get(old["code"])
        if new is None:
            result.append(f"{old['code']} is gone")
            continue
        for key in ("status", "reaction", "retryable"):
            if old.get(key) != new.get(key):
                result.append(f"{old['code']}: {key} {old.get(key)} -> {new.get(key)}")
    return result


def by_name(entries: list) -> dict[str, object]:
    """Return the entries of a list by what tells them apart."""
    result: dict[str, object] = {}
    for entry in entries:
        name = next((str(entry[key]) for key in NAMES if key in entry), "") if isinstance(entry, dict) else ""
        name = name or json.dumps(entry, sort_keys=True, ensure_ascii=False)
        while name in result:
            name += "'"
        result[name] = entry
    return result


def data(schemas: Comparison, old: object, new: object, place: str) -> list[str]:
    """Compare plain data: what is gone or has another value breaks, what is new does not.

    A schema inside the data is left to the comparison of schemas.
    """
    if isinstance(old, list) and isinstance(new, list):
        return data(schemas, by_name(old), by_name(new), place)
    if not (isinstance(old, dict) and isinstance(new, dict)):
        # A text with spaces explains something and may change.
        explains = isinstance(old, str) and isinstance(new, str) and " " in old
        return [] if old == new or explains else [f"{place}: {old} -> {new}"]
    if "type" in old and isinstance(old.get("properties"), dict):
        schemas.compare(old, new, place)
        return []
    result = []
    for key, value in old.items():
        inner = f"{place}.{key}" if place else key
        result += data(schemas, value, new[key], inner) if key in new else [f"{inner} is gone"]
    return result


def catalogue(old: Contract, new: Contract) -> list[str]:
    """Compare a catalogue without a format of its own."""
    collectors, plain = [], []
    for contract in (old, new):
        content = {key: value for key, value in contract.document.items() if key not in {"version", CONSUMERS}}
        collectors.append(SchemaCollector(contract.path.parent))
        plain.append(collectors[-1].convert(contract.path, content))
    schemas = Comparison(*(collector.definitions for collector in collectors), "common.")
    return data(schemas, *plain, "") + described(schemas.found)


def text_lines(old: Path, new: Path) -> list[str]:
    """Compare two texts line by line without comments, for formats no tool compares (Cedar)."""
    lines = []
    for path in (old, new):
        plain = (line.split("//")[0].split() for line in path.read_text(encoding="utf-8").splitlines())
        lines.append([" ".join(words) for words in plain if words])
    return [f"{line} is gone" for line in lines[0] if line not in lines[1]]


def common_types(old: Path, new: Path) -> list[str]:
    """Compare the types every contract shares."""
    collectors = [SchemaCollector(path.parent) for path in (old, new)]
    names = [collector.document(path)["$defs"] for collector, path in zip(collectors, (old, new), strict=True)]
    schemas = Comparison(*(collector.definitions for collector in collectors))
    for name in (each for each in names[0] if each in names[1]):
        for collector, path in zip(collectors, (old, new), strict=True):
            collector.define(f"compared.{name}", path, named(name))
        schemas.compare(named(f"compared.{name}"), named(f"compared.{name}"), name)
    return [f"{name} is gone" for name in names[0] if name not in names[1]] + described(schemas.found)


def breaking(old: Contract, new: Contract) -> list[str]:
    """Return what the new version of a contract breaks, one line each."""
    if new.path.name == COMMON:
        return common_types(old.path, new.path)
    if new.path.suffix == ".cedarschema":
        return text_lines(old.path, new.path)
    if "errors" in new.document:
        return errors(old, new)
    before, after = generate(old.path), generate(new.path)
    if "operations" in after:
        return operations(old.path, new.path, before, after)
    result = [f"{name} is no longer a consumer" for name in lost_consumers(before["consumers"], after["consumers"])]
    if "events" in after:
        return result + events(before, after)
    if "types" in after:
        released = new.path.with_name(RELEASED)
        return result + evidence_types(before, after, generate(released) if released.is_file() else {"released": []})
    if "schema" in after:
        schemas = comparison(before, after)
        schemas.compare(named(before["schema"]), named(after["schema"]), "document")
        return result + described(schemas.found)
    return result + catalogue(old, new)


def calls_over_grpc(old: Path, new: Path) -> dict[str, list[str]]:
    """Return what breaks in the Protobuf files, by the contract each file belongs to."""
    command = [os.environ.get("BUF", "buf"), "breaking", (new / "proto").as_posix()]
    output = run([*command, "--against", (old / "proto").as_posix(), "--error-format", "json"], (0, BREAKING_FOUND))
    result: dict[str, list[str]] = {}
    for line in output.splitlines():
        entry = json.loads(line)
        # mycelvion/k13/v1/evidence.proto carries the calls of k13.evidence.v1; for a file that is
        # gone only the message names it.
        path = entry.get("path") or PROTO.search(entry["message"])[1]
        component, major, name = Path(path).with_suffix("").parts[-3:]
        result.setdefault(f"{component}.{name}.{major}", []).append(f"gRPC: {entry['message']}")
    return result
