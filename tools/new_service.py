#!/usr/bin/env python3
"""Creates a new Go service as a hull from the template in tools/templates/go-service (guideline 8.4).

The hull has its real contracts, identity, halts, evidence and events. Its operations answer that
they are not built yet; whoever builds the component adds handlers and never changes the frame.
Afterwards CI offers the generated contracts and go.sum as a patch.

Usage:
  tools/new_service.py k05-assistant --purpose "Answers questions from checked sources." \\
      --serves k05-assistant.openapi.yaml --publishes k05-events.asyncapi.yaml
Licence: AGPL-3.0-only
"""

import argparse
import json
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
CONTRACTS = ROOT / "contracts"
TEMPLATE = ROOT / "tools" / "templates" / "go-service"
# The library that needs every module a service gets through the libraries, in their pinned versions.
PINNED = ROOT / "libs" / "go-events"
IDENTIFIER = re.compile(r"^\s*x-mycelvion-contract:\s*\"?([a-z0-9.-]+)\"?\s*$", re.MULTILINE)
VERSION = re.compile(r"^\s*version:\s*\"?([0-9.]+)\"?\s*$", re.MULTILINE)


class Contract:
    """A contract file with the names the code of the unit uses for it."""

    def __init__(self, file: str) -> None:
        text = (CONTRACTS / file).read_text(encoding="utf-8")
        identifier, version = IDENTIFIER.search(text), VERSION.search(text)
        if identifier is None or version is None:
            sys.exit(f"{file} has no contract identifier or no version")
        self.file = file
        self.name = identifier.group(1)
        self.version = ".".join(version.group(1).split(".")[:2])
        parts = re.split(r"[.-]", self.name)[1:-1]
        self.exported = "".join(part.capitalize() for part in parts)
        self.embedded = self.exported[0].lower() + self.exported[1:] + "Text"

    def generated(self) -> str:
        """Return the path of the generated form inside src/api."""
        return f"generated/{self.name}.json"

    def embed(self) -> str:
        """Return the lines that embed the generated form."""
        return f"\t//go:embed {self.generated()}\n\t{self.embedded} []byte"

    def load(self, comment: str) -> str:
        """Return the lines that load the contract at the start."""
        return f"\t// {self.exported} {comment}\n\t{self.exported} = contract.MustLoad({self.embedded})"


def third_party() -> str:
    """Return the requirements on modules that are not ours, as the pinned library has them."""
    lines = (PINNED / "go.mod").read_text(encoding="utf-8").splitlines()
    pinned = re.compile(r"^\t\S+ v(?!0\.0\.0\b)")
    modules = [line.split("//")[0].strip() for line in lines if pinned.match(line)]
    return "\n".join(f"\t{module} // indirect" for module in sorted(modules))


def description(arguments: argparse.Namespace, serves: list[Contract], publishes: Contract | None) -> str:
    """Return the unit.json of a hull: it calls only the trust kernel (contract k18.unit.v1)."""
    calls = ["k02.identity.v1", "k13.evidence.v1"]
    content = {
        "unit": arguments.unit,
        "workload": arguments.workload or arguments.unit.split("-")[0],
        "provides": [each.name for each in serves],
        "calls": calls if arguments.no_halts else [*calls, "k14.halt.v1"],
    }
    if publishes:
        content["publishes"] = publishes.name
    return json.dumps(content, indent=2)


def substitutions(arguments: argparse.Namespace) -> dict[str, str]:
    """Return the text for every placeholder of the template."""
    unit = arguments.unit
    number = unit.split("-")[0]
    serves = [Contract(file) for file in arguments.serves]
    publishes = Contract(arguments.publishes) if arguments.publishes else None
    errors = Contract(f"{number}-errors.yaml")
    designs = [path.name for path in (ROOT / "docs" / "components").glob(f"{number.upper()}-*")]
    if len(designs) != 1:
        sys.exit(f"no single design directory for {number}")
    loaded = [each.load(f"is the contract {each.name}.") for each in serves]
    if publishes:
        loaded.append(publishes.load(f"is the contract {publishes.name}, whose events the unit publishes."))
    loaded.append(
        "\t// Catalogue has every error the component can return.\n"
        f'\tCatalogue = problem.MustLoad("{number}", {errors.embedded})'
    )
    known = [*serves, *([publishes] if publishes else []), errors]
    rows = [f"| `{each.name}` | {each.version} | provided |" for each in serves]
    if publishes:
        rows.append(f"| `{publishes.name}` | {publishes.version} | published |")
    return {
        "UNIT": unit,
        "NUMBER": number,
        "PREFIX": number.upper(),
        "WORKLOAD": arguments.workload or number,
        "DESIGN": designs[0],
        "PURPOSE": arguments.purpose,
        "SENTENCE": arguments.purpose[0].lower() + arguments.purpose[1:],
        "CONTRACT_ROWS": "\n".join(rows),
        "DESCRIPTION": description(arguments, serves, publishes),
        "THIRD_PARTY": third_party(),
        "EMBEDDED": "\n".join(each.embed() for each in known),
        "LOADED": "\n".join(loaded),
        "EVENTS": f"api.{publishes.exported}" if publishes else "nil",
        "GATE": "nil" if arguments.no_halts else f"kernel.Halts({str(arguments.actions).lower()})",
        "NO_HALTS": "\n\t\tNoHalts:   true," if arguments.no_halts else "",
        "PROVIDED": "".join(
            f"\n\t\tserver.Provided{{Contract: api.{each.exported}}}," for each in serves
        ),
        "CONTRACT_LIST": "\n".join(
            f"contracts/{each.file} -> src/api/{each.generated()}" for each in known
        ),
    }


def create(unit: str, values: dict[str, str]) -> None:
    """Write every file of the template with its placeholders replaced."""
    target = ROOT / "services" / unit
    if target.exists():
        sys.exit(f"{target.relative_to(ROOT)} exists already")
    for source in sorted(TEMPLATE.rglob("*.tmpl")):
        text = source.read_text(encoding="utf-8")
        for name, value in values.items():
            text = text.replace(f"@{name}@", value)
        path = target / source.relative_to(TEMPLATE).with_suffix("")
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text, encoding="utf-8", newline="\n")
        print(path.relative_to(ROOT).as_posix())
    (target / "go.sum").write_bytes((PINNED / "go.sum").read_bytes())


def main() -> None:
    """Read the arguments and create the unit."""
    parser = argparse.ArgumentParser(description="Create a Go service as a hull.")
    parser.add_argument("unit", help="<kNN>-<unit>, as in the design of the component")
    parser.add_argument("--purpose", required=True, help="one sentence, for README and code")
    parser.add_argument("--serves", nargs="+", required=True, help="OpenAPI files in contracts/")
    parser.add_argument("--publishes", help="AsyncAPI file of the events the unit publishes")
    parser.add_argument("--workload", help="name in certificates; default: the component's number")
    parser.add_argument("--no-halts", action="store_true", help="the design names no halts")
    parser.add_argument("--actions", action="store_true", help="takes part in actions (K11, K19, K20)")
    arguments = parser.parse_args()
    if not re.fullmatch(r"k[0-9]{2}(-[a-z0-9]+)+", arguments.unit):
        sys.exit("the name of a unit is <kNN>-<unit>, e.g. k13-checkpoint")
    create(arguments.unit, substitutions(arguments))


if __name__ == "__main__":
    main()
