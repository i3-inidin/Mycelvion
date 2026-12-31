"""Checks the dashboards of K15: they ask only the stores of K15, and only for what is measured.

What is measured has no person among its labels (contracts/k15-telemetry.yaml), so no panel has either.
Licence: AGPL-3.0-only
"""

import json
from collections.abc import Callable
from pathlib import Path

import yaml
from contracts import alert_rules

DIRECTORY = "services/k15-dashboards/files"


def check(root: Path, fail: Callable[[Path, str], None]) -> None:
    """Check every panel of every dashboard."""
    contract = yaml.safe_load((root / "contracts/k15-telemetry.yaml").read_text(encoding="utf-8"))
    stores = yaml.safe_load((root / DIRECTORY / "provisioning/datasources/stores.yaml").read_text(encoding="utf-8"))
    known = {store["uid"] for store in stores["datasources"]}
    made = {rule["record"] for _, rule in alert_rules.rules(root) if "record" in rule}
    for path in sorted((root / DIRECTORY / "dashboards").glob("*.json")):
        dashboard = json.loads(path.read_text(encoding="utf-8"))
        if dashboard["uid"] != path.stem or not dashboard.get("description"):
            fail(path, "the uid is not the name of the file, or the description is missing")
        for panel in dashboard["panels"]:
            store = panel["datasource"]["uid"]
            if store not in known or not panel.get("description"):
                fail(path, f"{panel['title']}: the store is unknown, or the description is missing")
            for target in panel["targets"] if store == "metrics" else []:
                for each in alert_rules.unknown(target["expr"], contract, made):
                    fail(path, f"{panel['title']}: nobody reports {each}")
