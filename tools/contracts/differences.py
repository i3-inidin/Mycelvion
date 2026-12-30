"""Compares two versions of a JSON Schema and says what every difference means.

A difference widens a schema when the new version accepts something the old one refuses, and narrows
it when the new version refuses something the old one accepts. Which of the two breaks somebody
depends on who still holds the old version (breaking.py). What cannot be judged counts as both.
"""

import json
from dataclasses import dataclass

# Keywords that explain and do not check anything; the same holds for every extension ("x-").
ANNOTATIONS = {
    "$comment", "deprecated", "description", "discriminator", "example", "examples", "externalDocs",
    "readOnly", "title", "writeOnly", "xml",
}  # fmt: skip
TYPES = ("array", "boolean", "integer", "null", "number", "object", "string")
UPPER = ("exclusiveMaximum", "maxContains", "maxItems", "maxLength", "maxProperties", "maximum")
LOWER = ("exclusiveMinimum", "minContains", "minItems", "minLength", "minProperties", "minimum")
ALTERNATIVES = ("anyOf", "oneOf")
MERGED = {"properties", "required"}
# What one of these says holds only for the fields that stand beside it, not for those of an "allOf".
OWN_FIELDS = {"additionalProperties", "patternProperties"}
# Keywords with a comparison of their own; every other one is only equal or not.
COMPARED = {
    "additionalProperties", "allOf", "const", "enum", "items", "properties", "required", "type",
    "unevaluatedProperties", *ALTERNATIVES, *LOWER, *UPPER,
}  # fmt: skip


@dataclass(frozen=True)
class Difference:
    """One difference between two versions of a schema."""

    place: str
    text: str
    widens: bool = False
    narrows: bool = False


def allowed_values(schema: dict) -> set[str] | None:
    """Return the values a schema lists as JSON texts, or None if it lists none."""
    if "const" in schema:
        return {json.dumps(schema["const"], sort_keys=True)}
    if "enum" in schema:
        return {json.dumps(value, sort_keys=True) for value in schema["enum"]}
    return None


def type_of(text: str) -> str:
    """Return the JSON Schema type of a value given as JSON text."""
    names = {bool: "boolean", int: "integer", float: "number", str: "string", list: "array", dict: "object"}
    return names.get(type(json.loads(text)), "null")


def type_names(schema: dict) -> set[str]:
    """Return the types a schema accepts; a list of values decides without the keyword "type"."""
    declared = schema.get("type", TYPES)
    names = {declared} if isinstance(declared, str) else set(declared)
    if "number" in names:
        names.add("integer")
    values = allowed_values(schema)
    return names if values is None else names & {type_of(value) for value in values}


def other_fields(schema: dict) -> object:
    """Return the schema for fields an object does not name; True if it accepts any."""
    return schema.get("additionalProperties", schema.get("unevaluatedProperties", True))


def target(schema: dict) -> str:
    """Return the name of the definition a reference points to."""
    return schema["$ref"].rsplit("/", 1)[-1]


def definition(schema: object) -> str:
    """Return the name of the definition a schema is nothing but a reference to, or an empty text."""
    alone = isinstance(schema, dict) and "$ref" in schema and not set(schema) - ANNOTATIONS - {"$ref"}
    return target(schema) if alone else ""


def together(schema: dict, parts: list) -> dict:
    """Add the parts of an "allOf" to the schema they stand in, as far as nothing contradicts."""
    result, rest = dict(schema), []
    limited = bool(OWN_FIELDS & set(schema))
    for part in parts:
        apart = limited or not isinstance(part, dict) or bool((OWN_FIELDS | {"unevaluatedProperties"}) & set(part))
        if apart or any(result.get(key, part[key]) != part[key] for key in set(part) - ANNOTATIONS - MERGED):
            rest.append(part)
            continue
        fields = dict(result.get("properties", {}))
        for name, field in part.get("properties", {}).items():
            fields[name] = {"allOf": [fields[name], field]} if fields.get(name, field) != field else field
        required = [*result.get("required", []), *part.get("required", [])]
        result = {**part, **result, **({"properties": fields} if fields else {}), "required": required}
    return {**result, "allOf": rest} if rest else result


class Comparison:
    """Walks through two versions of a schema and collects their differences.

    Both versions come with their own definitions ("$defs"); references have the form
    "#/$defs/<name>". Definitions with the prefix shared are compared elsewhere: two references to
    the same one are equal. A definition used in several places is compared once.
    """

    def __init__(self, old: dict, new: dict, shared: str = "") -> None:
        self.definitions = (old, new)
        self.shared = shared
        self.found: list[Difference] = []
        self.seen: set[tuple[str, str]] = set()

    def compare(self, old: object, new: object, place: str) -> None:
        """Add the differences between two schemas at one place."""
        if old is True and new is True:
            return
        names = (definition(old), definition(new))
        if all(names):
            if names in self.seen:
                return
            self.seen.add(names)
            if self.shared and names[0] == names[1] and names[0].startswith(self.shared):
                return
        old, new = self.resolve(0, old), self.resolve(1, new)
        if old is False or new is False:
            if old is not new:
                text = "is accepted now" if old is False else "is no longer accepted"
                self.add(place, text, widens=old is False, narrows=new is False)
            return
        for check in (self.types, self.values, self.bounds, self.fields, self.elements, self.combinations, self.rest):
            check({} if old is True else old, {} if new is True else new, place)

    def add(self, place: str, text: str, *, widens: bool = False, narrows: bool = False) -> None:
        """Record one difference."""
        self.found.append(Difference(place, text, widens, narrows))

    def resolve(self, side: int, schema: object) -> object:
        """Follow references and write everything that applies together as one schema."""
        if not isinstance(schema, dict):
            return schema
        parts = list(schema.get("allOf", []))
        if "$ref" in schema:
            parts.insert(0, self.definitions[side][target(schema)])
        beside = {key: value for key, value in schema.items() if key not in {"$ref", "allOf"}}
        if not parts:
            return beside
        if len(parts) == 1 and not set(beside) - ANNOTATIONS:
            return self.resolve(side, parts[0])
        return together(beside, [self.resolve(side, part) for part in parts])

    def same(self, old: object, new: object) -> bool:
        """Tell whether two schemas accept the same."""
        other = Comparison(*self.definitions, self.shared)
        other.seen = set(self.seen)
        other.compare(old, new, "")
        return not other.found

    def types(self, old: dict, new: dict, place: str) -> None:
        """Compare the accepted types."""
        before, after = type_names(old), type_names(new)
        if before != after:
            gone, added = sorted(before - after), sorted(after - before)
            text = "; ".join(
                f"type {word}: {', '.join(names)}"
                for word, names in (("no longer accepted", gone), ("accepted now", added))
                if names
            )
            self.add(place, text, widens=bool(added), narrows=bool(gone))

    def values(self, old: dict, new: dict, place: str) -> None:
        """Compare fixed values and lists of values."""
        before, after = allowed_values(old), allowed_values(new)
        if before is None and after is not None:
            self.add(place, f"only {', '.join(sorted(after))} accepted now", narrows=True)
        elif after is None and before is not None:
            self.add(place, "no longer limited to a list of values", widens=True)
        elif before is not None and after is not None:
            for value in sorted(after - before):
                self.add(place, f"value {value} is new", widens=True)
            for value in sorted(before - after):
                self.add(place, f"value {value} is gone", narrows=True)

    def bounds(self, old: dict, new: dict, place: str) -> None:
        """Compare minimum and maximum numbers, lengths and counts."""
        for key in (*UPPER, *LOWER):
            before, after = old.get(key), new.get(key)
            if before == after:
                continue
            wider = after is None or (before is not None and (after > before) == (key in UPPER))
            text = f"{key} {'none' if before is None else before} -> {'none' if after is None else after}"
            self.add(place, text, widens=wider, narrows=not wider)

    def fields(self, old: dict, new: dict, place: str) -> None:
        """Compare the fields of an object."""
        required = set(old.get("required", [])), set(new.get("required", []))
        for name in sorted(required[1] - required[0]):
            self.add(f"{place}.{name}", "is required now", narrows=True)
        for name in sorted(required[0] - required[1]):
            self.add(f"{place}.{name}", "is no longer required", widens=True)
        before, after = old.get("properties", {}), new.get("properties", {})
        others = other_fields(old), other_fields(new)
        for name in sorted(set(before) | set(after)):
            if name in before and name in after:
                self.compare(before[name], after[name], f"{place}.{name}")
            elif name in after and others[0] is not True:
                # A new optional field of an open object breaks nobody (interface catalogue 2).
                self.compare(others[0], after[name], f"{place}.{name}")
            elif name in before and others[1] is not True:
                self.compare(before[name], others[1], f"{place}.{name}")
            elif name in before:
                self.add(f"{place}.{name}", "is no longer described", widens=True)
        self.compare(*others, f"{place}.*")

    def elements(self, old: dict, new: dict, place: str) -> None:
        """Compare the elements of a list."""
        if "items" in old or "items" in new:
            self.compare(old.get("items", True), new.get("items", True), f"{place}[]")

    def combinations(self, old: dict, new: dict, place: str) -> None:
        """Compare alternatives (anyOf, oneOf) and conditions that apply together (allOf)."""
        for key in (*ALTERNATIVES, "allOf"):
            before, after = list(old.get(key, [])), list(new.get(key, []))
            for schema in old.get(key, []):
                match = next((other for other in after if self.same(schema, other)), None)
                if match is not None:
                    before.remove(schema)
                    after.remove(match)
            if len(before) == len(after):
                for pair in zip(before, after, strict=True):
                    self.compare(*pair, place)
                continue
            # One more alternative accepts more; the first one, or one more condition, accepts less.
            more = key in ALTERNATIVES and key in old and key in new
            text = f"{key}: {len(before)} gone, {len(after)} new"
            self.add(place, text, widens=bool(after if more else before), narrows=bool(before if more else after))

    def rest(self, old: dict, new: dict, place: str) -> None:
        """Compare every other keyword: a new one accepts less, a changed one cannot be judged."""
        for key in sorted((set(old) | set(new)) - COMPARED - ANNOTATIONS):
            before, after = old.get(key), new.get(key)
            # A default says what a missing value means; only another one changes that.
            if before == after or key.startswith("x-") or (key == "default" and None in (before, after)):
                continue
            if isinstance(before, dict) and isinstance(after, dict) and self.same_nested(key, before, after):
                continue
            word = "is new" if before is None else "is gone" if after is None else "changed"
            self.add(place, f"{key} {word}", widens=before is not None, narrows=after is not None)

    def same_nested(self, key: str, before: dict, after: dict) -> bool:
        """Tell whether a keyword that holds one schema, or schemas by name, still says the same."""
        if key in {"dependentSchemas", "patternProperties"}:
            return set(before) == set(after) and all(self.same(before[name], after[name]) for name in before)
        return key != "dependentRequired" and self.same(before, after)
