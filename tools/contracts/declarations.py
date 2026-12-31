#!/usr/bin/env python3
"""Checks what every contract says about itself.

1. It has an identifier <component>.<interface>.v<major> of its own and a version (interface
   catalogue 2).
2. It names its consumers. The catalogue of evidence types names the writers of every type instead;
   Cedar has no place for them, there only the interface catalogue names them.
3. Every operation says how its callers prove who they are, in one of the forms of ADR-0038. At the
   outer edge callers have no certificate of K22; there an operation only has to say something. A
   single operation of another contract can be at the outer edge, too.
4. What is for everybody (x-mycelvion-public) asks nobody for a proof.

Usage: tools/contracts/declarations.py   Exit code 1 if anything is missing. Licence: AGPL-3.0-only
"""

import re
import sys
from collections.abc import Iterator

from declared import COMMON, Contract, contracts, declared, is_contract
from generate import METHODS, PUBLIC, ROOT
from schemas import SchemaCollector

IDENTIFIER = re.compile(r"(k\d{2}|errors)\.[a-z0-9]+(-[a-z0-9]+)*\.v[1-9]\d*")
FORMS = {
    "a person or an agent": [{"mtls", "accessToken"}],
    "a component": [{"mtls"}],
    "either": [{"mtls"}, {"mtls", "accessToken"}],
    "everybody": [],
}
# Browsers and programs of the organisation's people and its identity provider call these (ADR-0004), or
# websites, external agents and partners (ADR-0027, ADR-0031), or the operator provides them.
OUTER_EDGE = {
    "k01.api.v1", "k01.web.v1", "k02.scim.v1",
    "k01.external.v1", "k01.verification.v1", "k01.app-confirm.v1",
}
# Single operations at the outer edge: a source tells its connector that something has changed (K09 LLD).
OUTER_OPERATIONS = {("k09.connector.v1", "receiveNotification")}


def operations(contract: Contract) -> Iterator[tuple[str, list[dict] | None, bool]]:
    """Return every operation, what it says about its callers or None, and whether it is for everybody."""
    collector = SchemaCollector(contract.path.parent)
    default = contract.document.get("security")
    for url, reference in contract.document.get("paths", {}).items():
        _, item = collector.follow(contract.path, reference)
        for method in METHODS:
            if method in item:
                node = item[method]
                name = node.get("operationId", f"{method} {url}")
                yield name, node.get("security", default), bool(node.get(PUBLIC))


def problems(contract: Contract) -> Iterator[str]:
    """Return what one contract does not say or says wrongly."""
    if not IDENTIFIER.fullmatch(contract.identifier):
        yield f"has no identifier of the form <component>.<interface>.v<major>: {contract.identifier or 'none'}"
    if not contract.version:
        yield "names no version"
    types = contract.document.get("types", {}) if "retention_classes" in contract.document else {}
    named = all(entry.get("writers") for entry in types.values()) if types else contract.consumers
    if not named and contract.path.suffix != ".cedarschema":
        yield "names no consumers (x-mycelvion-consumers)"
    for name, security, public in operations(contract):
        if security is None:
            yield f"{name}: does not say how a caller proves who it is"
        elif public and security:
            yield f"{name}: is for everybody ({PUBLIC}) and asks for a proof"
        elif contract.identifier in OUTER_EDGE or (contract.identifier, name) in OUTER_OPERATIONS:
            continue
        elif [set(form) for form in security] not in FORMS.values():
            yield f"{name}: its callers are none of ADR-0038: {', '.join(FORMS)}"


def main() -> int:
    """Check every contract and return the exit code."""
    directory = ROOT / "contracts"
    found = [declared(path) for path in sorted(directory.iterdir()) if path.is_file() and is_contract(path)]
    lines = []
    if len(contracts(directory)) != len(found):
        names = [each.identifier for each in found]
        lines += [f"contracts/: {name} exists twice" for name in sorted(set(names)) if names.count(name) > 1]
    for contract in found:
        if contract.path.name != COMMON:
            lines += [f"contracts/{contract.path.name}: {problem}" for problem in problems(contract)]
    print("\n".join(lines) if lines else f"{len(found)} contracts say what they must")
    return 1 if lines else 0


if __name__ == "__main__":
    sys.exit(main())
