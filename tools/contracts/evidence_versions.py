"""The rules for versions of evidence types (K13 LLD 2.2). Every function returns what breaks them.

An installation is updated and rolled back component by component, and entries stay for good. So the
catalogue of a release is compared with that of the release before, and with every version that any
release has written. released.py knows where those are.
"""

from pathlib import Path

from event_types import catalogue
from schemas import read

CATALOGUE = "k13-event-types.yaml"
# What explains a schema and changes nothing about the entries that fit it.
NOTES = ("description", "title", "$comment", "examples")

# A type and the number of its version.
Key = tuple[str, int]


def current(contracts: Path) -> dict[Key, dict]:
    """Return the versions that a release writes."""
    types = catalogue(contracts / CATALOGUE, read)
    return {(name, node["version"]): node for name, node in types.items() if "version" in node}


def following(contracts: Path) -> dict[Key, dict]:
    """Return the next versions, which K13 takes already."""
    types = catalogue(contracts / CATALOGUE, read)
    return {(name, node["next"]["version"]): node["next"] for name, node in types.items() if "next" in node}


def released(document: dict) -> dict[Key, dict]:
    """Return the versions that only earlier releases wrote."""
    return {(name, node["version"]): node for name, nodes in document["released"].items() for node in nodes}


def taken(contracts: Path, document: dict) -> dict[Key, dict]:
    """Return the versions that K13 of a release takes."""
    last = document.get("last", {}).get("release")
    before = {key: node for key, node in released(document).items() if node["until"] == last}
    return {**before, **following(contracts), **current(contracts)}


def form(node: dict) -> dict:
    """Return what a version allows, without what explains it."""

    def fields(nodes: dict) -> dict:
        return {name: {key: value for key, value in each.items() if key != "note"} for name, each in nodes.items()}

    return {
        "writers": sorted(node["writers"]),
        "exact": node.get("exact", False),
        "retention": node.get("retention", "standard"),
        "fields": fields(node["fields"]),
        "persons": fields(node["persons"]) if "persons" in node else None,
    }


def update_faults(old: Path, before: dict, new: Path, after: dict) -> list[str]:
    """Return why the units of two releases do not understand each other. Both documents name the released versions."""
    wrote, writes = current(old), current(new)
    knew, knows = taken(old, before), taken(new, after)
    result = []
    for (name, number), node in writes.items():
        is_first, known = node.get("k13_first", False), knew.get((name, number))
        if known is not None and form(known) != form(node):
            result.append(f"{name} version {number} is not what the last release has under this number")
        elif known is None and not is_first:
            result.append(f"{name} version {number}: K13 of the last release refuses it; make it the next version")
        elif is_first and (name, number) in wrote:
            result.append(f"{name} version {number}: the last release writes it already; take k13_first away")
    for (name, number), node in following(new).items():
        # The verifier of the last release has the old form for good and would call genuine entries not valid.
        if (name, number) in knew and form(knew[name, number]) != form(node):
            result.append(f"{name} version {number}: the last release has another next version with this number")
    for (name, number), node in wrote.items():
        known = knows.get((name, number))
        if (name, number) not in writes and (known is None or form(known) != form(node)):
            result.append(f"{name} version {number}: the last release writes it, and K13 of this one refuses it")
    return result


def number_faults(new: Path, document: dict) -> list[str]:
    """Return which types use a number again, or lose a writer whose entries are in the chain."""
    writes, later, before = current(new), following(new), released(document)
    result = []
    for (name, number), node in before.items():
        for present in (writes, later):
            if (name, number) in present and form(present[name, number]) != form(node):
                result.append(f"{name} version {number}: a release has used the number for something else")
    # An exact type is one whose entries somebody reads, and the readers know the writers of today.
    for earlier, versions in ((before, writes), ({**before, **writes}, later)):
        now = {name: node for (name, _), node in versions.items()}
        for (name, number), node in earlier.items():
            last = now.get(name, {})
            if last.get("exact") and not (node.get("exact") and set(node["writers"]) <= set(last["writers"])):
                result.append(f"{name}: readers refuse entries of version {number}; give the type a new name")
    return list(dict.fromkeys(result))


def ended_faults(new: Path, document: dict) -> list[str]:
    """Return the types that are gone although readers act upon their entries: a reader stops at an unknown type."""
    present = {name for name, _ in current(new).keys() | following(new).keys()}
    # The version that was written last says whether somebody still read the type then.
    last = {name: node for (name, _), node in sorted(released(document).items())}
    return [
        f"{name} is gone, and somebody reads its entries; keep the type, also when nobody writes it any more"
        for name, node in last.items()
        if name not in present and node.get("exact")
    ]


def exception_faults(new: Path, old: Path | None = None) -> list[str]:
    """Return which types are written at once although readers of the last release would stop at their entries."""
    refused = "readers of the last release stop at it for good, so it cannot have k13_first; make it the next version"
    read_before = {name for (name, _), node in (current(old) if old else {}).items() if node.get("exact")}
    return [
        f"{name} version {number}: {refused}"
        for (name, number), node in current(new).items()
        if node.get("k13_first") and (node.get("exact") or name in read_before)
    ]


def kept_faults(earlier: dict, document: dict, new: Path) -> list[str]:
    """Return what the file of released versions had at an earlier commit and does not have any more."""
    versions, writes, result = released(document), current(new), []
    for (name, number), node in released(earlier).items():
        now, again = versions.get((name, number)), writes.get((name, number))
        if now is None and (again is None or form(again) != form(node)):
            result.append(f"{name} version {number} is gone from the file; its entries stay for good")
        elif now is not None and (form(now), now["until"]) != (form(node), node["until"]):
            result.append(f"{name} version {number} is not what the file had; nobody edits it")
    if "last" in earlier and "last" not in document:
        result.append("the file does not name the last release any more")
    return result


def plain(node: object, definitions: dict) -> object:
    """Return a schema with its references resolved and without what explains it."""
    if isinstance(node, list):
        return [plain(each, definitions) for each in node]
    if not isinstance(node, dict):
        return node
    if "$ref" in node:
        return plain(definitions[node["$ref"].removeprefix("#/$defs/")], definitions)
    # The names under "properties" are those of fields, and a field may have the name of a note.
    return {
        key: {name: plain(each, definitions) for name, each in value.items()}
        if key == "properties"
        else plain(value, definitions)
        for key, value in node.items()
        if key not in NOTES
    }


def schemas(documents: list[dict]) -> dict[Key, dict]:
    """Return the schemas of the fields of every version in generated documents, by the part of the entry."""
    result = {}
    for document in documents:
        definitions = document.get("schemas", {}).get("$defs", {})
        for each in (*document.get("types", []), *document.get("next", []), *document.get("released", [])):
            parts = {part: each[part] for part in ("fields", "persons") if each[part]}
            result[each["type"], each["version"]] = {
                part: plain(definitions[name], definitions)["properties"] for part, name in parts.items()
            }
    return result


def type_faults(before: list[dict], after: list[dict]) -> list[str]:
    """Return the fields whose type means something else than for the last release, from the generated documents."""
    old, new, result = schemas(before), schemas(after), []
    rule = "a field type never changes, a new meaning gets a new name"
    for (name, number), parts in old.items():
        if (name, number) not in new:
            continue  # other functions say whether it may be gone
        now = new[name, number]
        for part in sorted(parts.keys() | now.keys()):
            was, has = parts.get(part, {}), now.get(part, {})
            changed = sorted(each for each in was.keys() | has.keys() if was.get(each) != has.get(each))
            if changed:
                result.append(f"{name} version {number}: the schema of {', '.join(changed)} has changed; {rule}")
    return result
