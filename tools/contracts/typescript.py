"""Writes the types of a contract for TypeScript, so that the compiler knows what goes in and out.

The types say which fields there are and what they hold. Lengths, patterns and other limits are only in
the JSON that generate.py makes of the same contract; libs/ts-contract checks them at run time.
"""

import json
import re
import textwrap
from collections import Counter
from collections.abc import Iterable

WIDTH = 100
REFERENCE = "#/$defs/"
# These schemas belong to one operation or event and have no name of their own.
NAMELESS = ("op.", "event.")
SIMPLE = {"boolean": "boolean", "integer": "number", "null": "null", "number": "number", "string": "string"}


def pascal(name: str) -> str:
    """Return a name in the form of a TypeScript type, e.g. K05AssistantAnswer."""
    return "".join(word[:1].upper() + word[1:] for word in re.split(r"[^A-Za-z0-9]+", name))


def type_names(definitions: Iterable[str]) -> dict[str, str]:
    """Name every schema after its last part; two with the same one get the name of their file as well."""
    short = {name: pascal(name.rpartition(".")[2]) for name in definitions if not name.startswith(NAMELESS)}
    often = Counter(short.values())
    return {name: each if often[each] == 1 else pascal(name) for name, each in short.items()}


def comment(text: str | None, indent: str) -> list[str]:
    """Return a doc comment in one line, or in several if it is too long."""
    if not text:
        return []
    clean = " ".join(text.split()).replace("*/", "*\\/")
    if len(indent) + len(clean) + 7 <= WIDTH:
        return [f"{indent}/** {clean} */"]
    lines = textwrap.wrap(clean, WIDTH - len(indent) - 3, break_long_words=False)
    return [f"{indent}/**", *(f"{indent} * {line}" for line in lines), f"{indent} */"]


def key(name: str) -> str:
    """Return the name of a field, in quotes if TypeScript needs them."""
    return name if re.fullmatch(r"[A-Za-z_][A-Za-z0-9_]*|[0-9]+", name) else json.dumps(name)


def union(options: Iterable[str]) -> str:
    """Join types of which one applies; if one of them is unknown, all together are."""
    distinct = list(dict.fromkeys(options))
    return "unknown" if "unknown" in distinct else " | ".join(distinct)


class Types:
    """Writes schemas as types and remembers what they refer to."""

    def __init__(self, definitions: dict[str, dict]) -> None:
        self.definitions = definitions
        self.names = type_names(definitions)
        self.wanted: set[str] = set()

    def of(self, schema: object, indent: str = "") -> str:
        """Return the type of a schema, or "unknown" if the schema does not say what a value is."""
        if not isinstance(schema, dict):
            return "never" if schema is False else "unknown"
        parts = []
        if "$ref" in schema:
            parts.append(self.referred(schema["$ref"].removeprefix(REFERENCE), indent))
        if "const" in schema:
            parts.append(json.dumps(schema["const"], ensure_ascii=False))
        elif "enum" in schema:
            parts.append(union(json.dumps(value, ensure_ascii=False) for value in schema["enum"]))
        elif "type" in schema or "properties" in schema:
            kinds = schema.get("type", "object")
            kinds = [kinds] if isinstance(kinds, str) else kinds
            parts.append(union(self.plain(kind, schema, indent) for kind in kinds))
        parts += [self.of(part, indent) for part in schema.get("allOf", [])]
        for keyword in ("oneOf", "anyOf"):
            if keyword in schema:
                parts.append(union(self.of(option, indent) for option in schema[keyword]))
        known = [part for part in parts if part != "unknown"]
        if len(known) > 1:
            known = [f"({part})" if " | " in part else part for part in known]
        return " & ".join(known) or "unknown"

    def referred(self, name: str, indent: str) -> str:
        """Return the name of the type for a schema that another one refers to."""
        if name not in self.names:
            return self.of(self.definitions[name], indent)
        self.wanted.add(name)
        return self.names[name]

    def plain(self, kind: str, schema: dict, indent: str) -> str:
        """Return the type for one of the JSON types."""
        if kind == "array":
            return f"ReadonlyArray<{self.of(schema.get('items', True), indent)}>"
        return self.fields(schema, indent) if kind == "object" else SIMPLE[kind]

    def fields(self, schema: dict, indent: str) -> str:
        """Return the type of an object. Fields that the contract does not name are left out of it."""
        inner, required, lines = f"{indent}  ", schema.get("required", ()), []
        properties, others = schema.get("properties", {}), schema.get("additionalProperties", True)
        for name, field in properties.items():
            lines += comment(field.get("description") if isinstance(field, dict) else None, inner)
            mark = "" if name in required else "?"
            lines.append(f"{inner}readonly {key(name)}{mark}: {self.of(field, inner)};")
        if not properties:
            lines.append(f"{inner}readonly [name: string]: {self.of(others, inner)};")
        elif isinstance(others, dict):
            lines.append(f"{inner}readonly [name: string]: unknown;")
        return "\n".join(["{", *lines, f"{indent}}}"])

    def answer(self, content: dict[str, str]) -> str:
        """Return the type of an answer: that of its JSON, a text, or undefined if it has no content."""
        for media_type, name in content.items():
            if media_type.split(";")[0].endswith("json"):
                return self.referred(name, "      ")
        if not content:
            return "undefined"
        return "never" if set(content) == {"text/event-stream"} else "string"

    def given(self, operation: dict) -> str:
        """Return the type of what goes into an operation: its parameters by name, and the body."""
        parameters = operation["parameters"]
        fields = {each["name"]: {"$ref": each["schema"]} for each in parameters}
        required = [each["name"] for each in parameters if each["required"]]
        if len(fields) < len(parameters) or "body" in fields:
            raise ValueError(f"{operation['id']}: two parameters have one name, or one is called body")
        if request := operation["request"]:
            fields["body"] = {"$ref": next(iter(request["content"].values()))}
            required += ["body"] if request["required"] else []
        nothing = {} if fields else {"additionalProperties": False}
        return self.fields({"properties": fields, "required": required, **nothing}, "    ")

    def operation(self, operation: dict) -> str:
        """Return the types of one operation: what goes in, the answers but for errors, the events."""
        answers = [
            f"      readonly {status}: {self.answer(content)};"
            for status, content in operation["responses"].items()
            if int(status) < 400
        ]
        lines = [*comment(operation["summary"], "  "), f"  readonly {operation['id']}: {{"]
        lines += [f"    readonly input: {self.given(operation)};", "    readonly answers: {", *answers, "    };"]
        if events := operation.get("events"):
            sent = {name: {"$ref": schema} for name, schema in events.items()}
            stream = self.fields({"properties": sent, "required": list(sent)}, "    ")
            lines.append(f"    readonly events: {stream};")
        return "\n".join([*lines, "  };"])

    def definition(self, name: str) -> str:
        """Return the declaration of a named type."""
        schema, declared = self.definitions[name], self.of(self.definitions[name])
        lines = comment(schema.get("description") if isinstance(schema, dict) else None, "")
        # Only the end of the outermost object has no indentation; an interface is one object as a whole.
        if declared.startswith("{") and declared.find("\n}") == len(declared) - 2:
            return "\n".join([*lines, f"export interface {self.names[name]} {declared}"])
        return "\n".join([*lines, f"export type {self.names[name]} = {declared};"])


def module(document: dict) -> str:
    """Return the TypeScript file for a document that generate.py has made of an OpenAPI contract."""
    if "operations" not in document:
        raise ValueError(f"{document['contract']}: there are types only for contracts with operations")
    types = Types(document["schemas"]["$defs"])
    operations = "\n\n".join(types.operation(each) for each in document["operations"])
    written: dict[str, str] = {}
    while missing := types.wanted - set(written):
        written |= {name: types.definition(name) for name in missing}
    parts = [
        f"// {document['$comment']}\n// The types of {document['contract']}, version {document['version']}.",
        "/** What goes into every operation and what comes back. */\n"
        f"export interface Operations {{\n{operations}\n}}",
        *(written[name] for name in sorted(written, key=types.names.__getitem__)),
    ]
    return "\n\n".join(parts) + "\n"
