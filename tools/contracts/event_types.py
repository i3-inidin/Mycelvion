"""Turns the catalogue of evidence types into JSON Schemas (contract k13.event-types.v1).

Writers check an entry before they send it, and K13 checks it before it accepts it, both with the
schemas made here. The field types are defined in contracts/k13-event-types.yaml.

A type has the version that this release writes and, under "next", the one that the next release
will write (K13 LLD 2.2). Versions that only earlier releases wrote are in a file of their own, which
released.py makes; K13 and the verifier need it, and nobody else does.
"""

from collections.abc import Callable
from pathlib import Path

from schemas import SchemaCollector

# The second file of the catalogue; both share one version.
OPERATIONS = "k13-event-types.operations.yaml"
# The versions that releases have written and that this one does not write.
RELEASED = "k13-event-types.released.yaml"
REF = {
    "type": "string",
    "maxLength": 256,
    "pattern": r"^[A-Za-z0-9][A-Za-z0-9._:/#+~=%-]*(@([0-9]+|sha256:[0-9a-f]{64}))?$",
}
CODE = {"type": "string", "pattern": r"^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$"}
# Printable ASCII without the space and without "@".
SHORT_TEXT = {"type": "string", "pattern": r"^[A-Za-z0-9][!-?A-~]{0,63}$"}
PERSONAL_TEXT = {"type": "string", "minLength": 1, "maxLength": 64}
COMMON = {"id": "Id", "timestamp": "Timestamp", "hash": "Hash"}
PLAIN = {
    "ref": REF,
    "code": CODE,
    "short_text": SHORT_TEXT,
    "number": {"type": "number"},
    "boolean": {"type": "boolean"},
    "ref_list": {"type": "array", "maxItems": 200, "items": REF},
}


def field(collector: SchemaCollector, path: Path, node: dict) -> dict:
    """Return the schema of one field."""
    kind = node["type"]
    if "values" in node:
        return {"type": "string", "enum": [str(value) for value in node["values"]]}
    if kind in COMMON:
        return collector.convert(path, {"$ref": f"common.yaml#/$defs/{COMMON[kind]}"})
    if node.get("personal") and kind == "short_text":
        return PERSONAL_TEXT
    return PLAIN[kind]


def fields(collector: SchemaCollector, path: Path, name: str, nodes: dict) -> str:
    """Store the schema of an object that holds only the given fields and return its name."""
    collector.definitions[name] = {
        "type": "object",
        "properties": {key: field(collector, path, node) for key, node in nodes.items()},
        "additionalProperties": False,
    }
    return name


def described(collector: SchemaCollector, path: Path, name: str, node: dict, suffix: str = "") -> dict:
    """Return one version of a type with its writers, retention class and schemas."""
    exact = node.get("exact", False)
    if exact and "all" in node["writers"]:
        raise SystemExit(f"{name}: with exact the writers are units, not all")
    persons = node.get("persons")
    return {
        "type": name,
        "version": node["version"],
        "writers": node["writers"],
        "exact": exact,
        "retention": node.get("retention", "standard"),
        "fields": fields(collector, path, f"type.{name}{suffix}", node["fields"]),
        "persons": "" if persons is None else fields(collector, path, f"persons.{name}{suffix}", persons),
    }


def catalogue(path: Path, read: Callable[[Path], dict]) -> dict:
    """Return the types of both files of the catalogue by name."""
    document, operations = read(path), read(path.with_name(OPERATIONS))
    if operations["version"] != document["version"]:
        raise SystemExit(f"{path.name} and {OPERATIONS} have different versions")
    return {**document["types"], **operations["types"]}


def event_types(collector: SchemaCollector, path: Path) -> dict:
    """Return every evidence type, and the next versions that nobody writes yet."""
    document = collector.document(path)
    types, following = [], []
    for name, node in catalogue(path, collector.document).items():
        # A new type is only a next version.
        if "version" in node:
            types.append(described(collector, path, name, node))
        if "next" in node:
            later = node["next"]
            if later["version"] <= node.get("version", 0):
                raise SystemExit(f"{name}: the next version is not higher than the one that is written")
            following.append(described(collector, path, name, later, f".v{later['version']}"))
    retention = {name: node["period"] for name, node in document["retention_classes"].items()}
    return {"retention_classes": retention, "types": types, **({"next": following} if following else {})}


def released_types(collector: SchemaCollector, path: Path) -> dict:
    """Return the versions that only earlier releases wrote. K13 takes those of the last release."""
    document, result = collector.document(path), []
    last = document.get("last", {}).get("release", "")
    for name, versions in document["released"].items():
        for node in versions:
            entry = described(collector, path, name, node, f".v{node['version']}")
            result.append({**entry, "until": node["until"], "gone": node["until"] != last})
    return {"released": result}
