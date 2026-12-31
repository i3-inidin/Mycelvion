"""Collects JSON Schemas from the contract files into one self-contained document.

Contracts reference each other across files ("common.yaml#/$defs/Id"). Code that checks calls at
run time needs one document without external references, so every referenced schema is copied into
"$defs" under a readable name and the reference is rewritten.
"""

import json
from pathlib import Path
from urllib.parse import unquote

import yaml

# Keywords that would change how references inside a copied schema resolve.
IDENTITY_KEYWORDS = {"$id", "$schema"}


def read(path: Path) -> object:
    """Parse a YAML or JSON contract file."""
    text = path.read_text(encoding="utf-8")
    return json.loads(text) if path.suffix == ".json" else yaml.safe_load(text)


def pointer_target(document: object, pointer: str) -> object:
    """Return the node a JSON pointer names."""
    node = document
    for raw in [part for part in pointer.split("/") if part]:
        part = unquote(raw).replace("~1", "/").replace("~0", "~")
        node = node[int(part)] if isinstance(node, list) else node[part]
    return node


class SchemaCollector:
    """Resolves references between contract files and gathers the schemas they need."""

    def __init__(self, contracts: Path) -> None:
        self.contracts = contracts
        self.documents: dict[Path, object] = {}
        self.definitions: dict[str, object] = {}
        self.names: dict[tuple[Path, str], str] = {}

    def document(self, path: Path) -> object:
        """Return a parsed contract file, reading it once."""
        if path not in self.documents:
            self.documents[path] = read(path)
        return self.documents[path]

    def sources(self) -> list[str]:
        """Return the repository paths of every file that was read."""
        base = self.contracts.parent
        return sorted(path.relative_to(base).as_posix() for path in self.documents)

    def locate(self, path: Path, reference: str) -> tuple[Path, str]:
        """Split a reference into the file it points to and the JSON pointer inside it."""
        file_part, _, pointer = reference.partition("#")
        return ((path.parent / file_part).resolve() if file_part else path), pointer

    def follow(self, path: Path, node: object) -> tuple[Path, object]:
        """Follow "$ref" until a node without a reference; for parameters, responses and paths."""
        while isinstance(node, dict) and isinstance(node.get("$ref"), str):
            path, pointer = self.locate(path, node["$ref"])
            node = pointer_target(self.document(path), pointer)
        return path, node

    def define(self, name: str, path: Path, schema: object) -> str:
        """Store a schema under a fixed name and return that name."""
        self.definitions[name] = self.convert(path, schema)
        return name

    def convert(self, path: Path, schema: object) -> object:
        """Return a schema whose references all point into the collected definitions."""
        if isinstance(schema, list):
            return [self.convert(path, item) for item in schema]
        if not isinstance(schema, dict):
            return schema
        result: dict[str, object] = {}
        for key, value in schema.items():
            if key in IDENTITY_KEYWORDS or key == "$defs":
                continue
            if key == "$ref" and isinstance(value, str):
                result[key] = f"#/$defs/{self.reference(path, value)}"
            else:
                result[key] = self.convert(path, value)
        return result

    def reference(self, path: Path, reference: str) -> str:
        """Copy the schema a reference names into the definitions and return its name."""
        target, pointer = self.locate(path, reference)
        known = self.names.get((target, pointer))
        if known is not None:
            return known
        name = self.free_name(target, pointer)
        self.names[(target, pointer)] = name
        self.definitions[name] = {}  # reserves the name while recursive schemas are copied
        self.definitions[name] = self.convert(target, pointer_target(self.document(target), pointer))
        return name

    def free_name(self, target: Path, pointer: str) -> str:
        """Choose a readable name for a definition, e.g. common.Id or k13-evidence.NewEntry."""
        stem = target.name.split(".")[0]
        last = pointer.rsplit("/", 1)[-1]
        base = f"{stem}.{last}" if last else stem
        name, number = base, 2
        while name in self.definitions:
            name, number = f"{base}-{number}", number + 1
        return name
