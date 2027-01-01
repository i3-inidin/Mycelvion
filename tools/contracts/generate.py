#!/usr/bin/env python3
"""Generates the contract files that units embed, from the contracts in contracts/ (I-21).

A unit lists what it needs in the file contracts.txt in its directory, one line per file:

    contracts/k13-evidence.openapi.yaml -> generated/k13.evidence.v1.json

OpenAPI files become a list of operations with self-contained schemas, AsyncAPI files a list of
event types, JSON Schemas one self-contained schema, error catalogues a list of codes together with
the shared reasons, the catalogue of evidence types one schema per type, and any other YAML file the
same content as JSON. A file whose name ends in .ts holds the types of the operations for TypeScript
instead (typescript.py). The files are written in place; CI fails when they differ from what is
committed.

Usage: tools/contracts/generate.py [unit directory ...]   Licence: AGPL-3.0-only
"""

import json
import sys
from pathlib import Path

from event_types import event_types, released_types
from schemas import SchemaCollector
from typescript import module

ROOT = Path(__file__).resolve().parent.parent.parent
METHODS = ("get", "put", "post", "delete", "patch", "head")
JSON_SCHEMA = "https://json-schema.org/draft/2020-12/schema"
CONSUMERS = "x-mycelvion-consumers"
EVENTS = "x-mycelvion-events"
PUBLIC = "x-mycelvion-public"


def body(collector: SchemaCollector, path: Path, content: dict, name: str) -> dict:
    """Return the schema name for every media type of a request or response body."""
    result = {}
    for index, (media_type, value) in enumerate(content.items()):
        schema = value.get("schema", {})
        suffix = "" if index == 0 else f".{index + 1}"
        result[media_type] = collector.define(f"{name}{suffix}", path, schema)
    return result


def stream_events(collector: SchemaCollector, path: Path, content: dict, name: str) -> dict:
    """Return the schema name for the data of every event a stream can carry."""
    events = content.get("text/event-stream", {}).get(EVENTS, {})
    return {
        event: collector.define(f"{name}.event.{event}", path, schema)
        for event, schema in events.items()
    }


def parameters(collector: SchemaCollector, path: Path, nodes: list, name: str) -> list[dict]:
    """Return name, place and schema of every parameter."""
    result = []
    for node in nodes:
        source, parameter = collector.follow(path, node)
        schema = collector.define(
            f"{name}.{parameter['name']}", source, parameter.get("schema", {})
        )
        result.append(
            {
                "name": parameter["name"],
                "in": parameter["in"],
                "required": bool(parameter.get("required")),
                "schema": schema,
            }
        )
    return result


def operation(collector: SchemaCollector, source: tuple[Path, dict], place: tuple[str, str]) -> dict:
    """Return one operation with its caller classes, parameters, body and answers."""
    path, item = source
    method, url = place
    node = item[method]
    name = f"op.{node['operationId']}"
    request = None
    if "requestBody" in node:
        body_path, declared = collector.follow(path, node["requestBody"])
        request = {
            "required": bool(declared.get("required")),
            "content": body(collector, body_path, declared["content"], f"{name}.request"),
        }
    responses, events = {}, {}
    for status, reference in node["responses"].items():
        response_path, declared = collector.follow(path, reference)
        content = declared.get("content", {})
        responses[str(status)] = body(collector, response_path, content, f"{name}.{status}")
        events |= stream_events(collector, response_path, content, name)
    declared_parameters = [*item.get("parameters", []), *node.get("parameters", [])]
    # Only an operation whose callers differ from those of the contract names its own.
    consumers = {"consumers": node[CONSUMERS]} if CONSUMERS in node else {}
    public = {"public": True} if node.get(PUBLIC) else {}
    return {
        "id": node["operationId"],
        "method": method.upper(),
        "path": url,
        "summary": " ".join(node.get("summary", "").split()),
        "security": node.get("security"),
        **consumers,
        **public,
        "parameters": parameters(collector, path, declared_parameters, f"{name}.parameter"),
        "request": request,
        "responses": responses,
        **({"events": events} if events else {}),
    }


def openapi(collector: SchemaCollector, path: Path) -> dict:
    """Return the operations of an OpenAPI contract."""
    document = collector.document(path)
    operations = []
    for url, reference in document.get("paths", {}).items():
        source = collector.follow(path, reference)
        for method in METHODS:
            if method in source[1]:
                operations.append(operation(collector, source, (method, url)))
    for entry in operations:
        # An operation without its own security uses the one of the document (ADR-0038). Without either
        # it stays empty, and declarations.py refuses the contract.
        security = entry["security"] if entry["security"] is not None else document.get("security")
        entry["security"] = None if security is None else [sorted(requirement) for requirement in security]
    return {"operations": operations}


def asyncapi(collector: SchemaCollector, path: Path) -> dict:
    """Return the event types of an AsyncAPI contract with their subject and data schema."""
    document = collector.document(path)
    events = []
    for channel_name, channel in document.get("channels", {}).items():
        for message_name, reference in channel.get("messages", {}).items():
            source, message = collector.follow(path, reference)
            payload_path, payload = collector.follow(source, message["payload"])
            name = f"event.{channel_name}.{message_name}"
            events.append(
                {
                    "message": message.get("name", message_name),
                    "subject": channel["address"],
                    "schema": collector.define(name, payload_path, payload),
                }
            )
    return {"events": events}


def errors(collector: SchemaCollector, path: Path) -> dict:
    """Return the component's error codes followed by the shared reasons."""
    own = collector.document(path)["errors"]
    shared = collector.document(path.with_name("error-reasons.yaml"))["errors"]
    entries = [dict(entry) for entry in [*own, *(shared if own is not shared else [])]]
    for entry in entries:
        entry["admin_message"] = " ".join(entry["admin_message"].split())
    return {"errors": entries}


def generate(path: Path) -> dict:
    """Return the generated document for one contract file."""
    collector = SchemaCollector(path.parent)
    document = collector.document(path)
    if "openapi" in document:
        content = openapi(collector, path)
    elif "asyncapi" in document:
        content = asyncapi(collector, path)
    elif "errors" in document:
        content = errors(collector, path)
    elif "retention_classes" in document:
        content = event_types(collector, path)
    elif "released" in document:
        content = released_types(collector, path)
    elif "$schema" in document:
        content = {"schema": collector.define("document", path, document)}
    else:
        # The head names the consumers. Some units refuse a member of the content that they do not know.
        content = {"content": {key: value for key, value in document.items() if key != CONSUMERS}}
    information = document.get("info", document)
    result = {
        "$comment": f"@generated from {' '.join(collector.sources())} by tools/contracts/generate.py",
        "contract": information.get("x-mycelvion-contract", document.get("contract", "")),
        "version": str(information.get("version", "")),
        "consumers": information.get(CONSUMERS, []),
        **content,
    }
    if collector.definitions:
        result["schemas"] = {"$schema": JSON_SCHEMA, "$defs": collector.definitions}
    return result


def units(arguments: list[str]) -> list[Path]:
    """Return the given unit directories, or every directory with a contracts.txt."""
    if arguments:
        return [ROOT / argument for argument in arguments]
    return sorted(path.parent for path in ROOT.glob("*/*/contracts.txt"))


def main() -> None:
    """Write the generated files of the selected units."""
    for unit in units(sys.argv[1:]):
        for line in (unit / "contracts.txt").read_text(encoding="utf-8").splitlines():
            if not line.strip() or line.startswith("#"):
                continue
            source, _, target = (part.strip() for part in line.partition("->"))
            output = unit / target
            output.parent.mkdir(parents=True, exist_ok=True)
            document = generate(ROOT / source)
            text = f"{json.dumps(document, indent=1, ensure_ascii=False)}\n"
            if output.suffix == ".ts":
                text = module(document)
            output.write_text(text, encoding="utf-8", newline="\n")
            print(f"{source} -> {output.relative_to(ROOT).as_posix()}")


if __name__ == "__main__":
    main()
