"""Small contracts of every kind for the tests, and a place to write them to."""

import json
import tempfile
import unittest
from pathlib import Path

import compatibility

DIALECT = "https://json-schema.org/draft/2020-12/schema"
TEXT = {"type": "string"}
COMMON = {"Id": {**TEXT, "maxLength": 36}, "Hash": TEXT}
PROTO = """syntax = "proto3";
package mycelvion.k13.v1;
message Entry {
  string id = 1;
  string type = 2;
}
"""
SCHEMES = {"mtls": {"type": "mutualTLS"}, "accessToken": {"type": "http", "scheme": "bearer"}}
BUF = "version: v2\nbreaking:\n  use:\n    - FILE\n"


def shared(name: str) -> dict:
    """Return a reference to a common type."""
    return {"$ref": f"common.yaml#/$defs/{name}"}


def common(types: dict, version: str = "0.1.0") -> dict:
    """Return the file with the types all contracts share."""
    return {"$schema": DIALECT, "description": f"Version {version}.", "$defs": types}


def events(data: dict, version: str = "0.1.0", name: str = "k18.events.v1") -> dict:
    """Return an AsyncAPI contract with one event."""
    message = {"name": "k18.key.rotated", "payload": {"type": "object", "properties": {"data": data}}}
    return {
        "asyncapi": "3.1.0",
        "info": {"title": "K18", "version": version, "x-mycelvion-contract": name, "x-mycelvion-consumers": ["k13"]},
        "channels": {"keys": {"address": "mycelvion.k18.keys", "messages": {"rotated": message}}},
    }


def calls(request: dict, answer: dict, version: str = "0.1.0", **operation: object) -> dict:
    """Return an OpenAPI contract with one operation."""
    content = {"application/json": {"schema": answer}, "text/event-stream": {"schema": TEXT}}
    content["text/event-stream"]["x-mycelvion-events"] = {"state": answer}
    post = {
        "operationId": "createEntry",
        "requestBody": {"required": True, "content": {"application/json": {"schema": request}}},
        "responses": {"200": {"description": "Done", "content": content}},
        **operation,
    }
    return {
        "openapi": "3.1.0",
        "info": {
            "title": "K13",
            "version": version,
            "x-mycelvion-contract": "k13.evidence.v1",
            "x-mycelvion-consumers": ["k02", "k03"],
        },
        "security": [{"mtls": []}],
        "paths": {"/v1/entries": {"post": post}},
        "components": {"securitySchemes": SCHEMES},
    }


class Installation(unittest.TestCase):
    """Writes contracts to a temporary place and compares two versions of them."""

    def write(self, files: dict[str, object]) -> Path:
        """Write contract files; JSON is YAML, so everything that is no text is written as JSON."""
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        place = Path(directory.name).resolve() / "contracts"
        for name, content in {"common.yaml": common(COMMON), **files}.items():
            path = place / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(content if isinstance(content, str) else json.dumps(content), encoding="utf-8")
        return place

    def compare(self, old: dict[str, object], new: dict[str, object]) -> dict[str, compatibility.Result]:
        """Return the results of a comparison by contract."""
        return {each.name: each for each in compatibility.compare(self.write(old), self.write(new))}

    def breaks(self, file: str, old: object, new: object) -> list[str]:
        """Return what breaks when one file changes; nothing else may be reported."""
        results = list(self.compare({file: old}, {file: new}).values())
        self.assertEqual(len(results), 1, results)
        return results[0].breaking
