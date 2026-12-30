"""Checks the alert rules of K15: what they rely on is measured, and every alert is explained and tested.

An alert on a name that nobody measures never fires, and nobody notices. So every measurement and every
label in a rule must come from contracts/k15-telemetry.yaml, in the form Prometheus gives it.
Licence: AGPL-3.0-only
"""

import json
import re
from collections.abc import Callable
from pathlib import Path

import yaml

UNIT = "services/k15-metrics"
# A measurement in a rule: of every component (mycelvion_k.._ready), of one, or made by a rule (mycelvion:...).
USED = re.compile(r"\bmycelvion(?:_k(?:\.\.|\d\d)_\w+|:[\w:]+)")
LABELS = re.compile(r"(\w+)\s*(?:=~|!~|!=|=)\s*[\"']|\b(?:by|on|ignoring|without)\s*\(([^)]*)\)")
# What Prometheus adds: the sender, its start, the range of a timer, and what it says about alerts.
KNOWN = {"__name__", "service_name", "instance", "job", "le", "dropped", "alertname", "alertstate", "level"}
SUFFIXES = {"timer": ("_bucket", "_count", "_sum"), "counter": ("_total",), "level": ("",)}
UNITS = {"s": "_seconds", "By": "_bytes"}
LEVELS = {"none", "warning", "page"}


def stored(measurement: dict) -> set[str]:
    """Return the names under which Prometheus keeps a measurement, without mycelvion_ and the component."""
    unit = "_ratio" if measurement["unit"] == "1" and measurement["form"] == "level" else ""
    name = re.sub(r"\W", "_", measurement["name"]) + UNITS.get(measurement["unit"], unit)
    return {name + suffix for suffix in SUFFIXES[measurement["form"]]}


def unknown(expression: str, contract: dict, made: set[str]) -> list[str]:
    """Return the measurements and labels of an expression that nobody reports."""
    common = set().union(*(stored(each) for each in contract["measurements"]))
    own = set().union(*(stored(each) for each in contract["own"]))
    found = []
    for name in USED.findall(expression):
        component, _, rest = name.removeprefix("mycelvion_").partition("_")
        if name not in made and rest not in common and f"{component}_{rest}" not in own:
            found.append(name)
    labels = KNOWN | {each["name"] for each in contract["names"] if each["place"] == "all"}
    for single, several in LABELS.findall(expression):
        found += [label for label in re.findall(r"\w+", single or several) if label not in labels]
    return found


def rules(root: Path) -> list[tuple[Path, dict]]:
    """Return all rules, each with the file it is in."""
    paths = sorted((root / UNIT / "files/alerts").glob("*.yaml"))
    return [(path, rule) for path in paths
            for group in yaml.safe_load(path.read_text(encoding="utf-8"))["groups"] for rule in group["rules"]]


def check(root: Path, fail: Callable[[Path, str], None]) -> None:
    """Check all rules and that each alert is once quiet and once firing in the tests."""
    contract = yaml.safe_load((root / "contracts/k15-telemetry.yaml").read_text(encoding="utf-8"))
    made = {rule["record"] for _, rule in rules(root) if "record" in rule}
    explained = (root / UNIT / "README.md").read_text(encoding="utf-8")
    quiet, firing = tested(root, fail)
    for path, rule in rules(root):
        name = rule.get("alert") or rule["record"]
        for each in unknown(rule["expr"], contract, made):
            fail(path, f"{name}: nobody reports {each}")
        if "record" in rule:
            continue
        level = rule.get("labels", {}).get("level")
        if level not in LEVELS or "summary" not in rule.get("annotations", {}):
            fail(path, f"{name} has no level or no summary")
        if f"| `{name}` | {level} |" not in explained:
            fail(path, f"{name} has no row with its level in {UNIT}/README.md")
        # An alert of the level none is always there.
        if name not in firing or (level != "none" and name not in quiet):
            fail(path, f"{name} needs a test in which it is quiet and one in which it fires")


def tested(root: Path, fail: Callable[[Path, str], None]) -> tuple[set[str], set[str]]:
    """Return the alerts that a test expects to be quiet, and those that one expects to fire."""
    quiet, firing = set(), set()
    checks = json.loads((root / UNIT / "unit.json").read_text(encoding="utf-8"))["program"]["checks"]
    for path in sorted((root / UNIT / "files/alerts/tests").glob("*.yaml")):
        if not any(argument.endswith(f"/alerts/tests/{path.name}") for command in checks for argument in command):
            fail(path, "is not among the checks in unit.json, so nobody runs it")
        for group in yaml.safe_load(path.read_text(encoding="utf-8"))["tests"]:
            for case in group.get("alert_rule_test", []):
                (firing if case.get("exp_alerts") else quiet).add(case["alertname"])
    return quiet, firing
