"""Turns the catalogue of evidence types into JSON Schemas (contract k13.event-types.v1).

Writers check an entry before they send it, and K13 checks it before it accepts it, both with the
schemas made here. The field types are defined in contracts/k13-event-types.yaml.
"""

from pathlib import Path

from schemas import SchemaCollector

# The second file of the catalogue; both share one version.
OPERATIONS = "k13-event-types.operations.yaml"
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


def event_types(collector: SchemaCollector, path: Path) -> dict:
    """Return every evidence type with its writers, retention class and schemas."""
    document = collector.document(path)
    operations = collector.document(path.with_name(OPERATIONS))
    if operations["version"] != document["version"]:
        raise SystemExit(f"{path.name} and {OPERATIONS} have different versions")
    types = []
    for name, node in [*document["types"].items(), *operations["types"].items()]:
        exact = node.get("exact", False)
        if exact and "all" in node["writers"]:
            raise SystemExit(f"{name}: with exact the writers are units, not all")
        types.append(
            {
                "type": name,
                "version": node["version"],
                "writers": node["writers"],
                "exact": exact,
                "retention": node.get("retention", "standard"),
                "fields": fields(collector, path, f"type.{name}", node["fields"]),
                "persons": fields(collector, path, f"persons.{name}", node["persons"])
                if "persons" in node
                else "",
            }
        )
    retention = {name: node["period"] for name, node in document["retention_classes"].items()}
    return {"retention_classes": retention, "types": types}
