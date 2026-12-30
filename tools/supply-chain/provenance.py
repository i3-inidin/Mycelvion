#!/usr/bin/env python3
"""Writes down where the images come from, as SLSA provenance v1 (K18 LLD 5.2).

Every statement names the digest of an image, the commit, the workflow run and the base images. It
is not signed: the signature belongs to a release and its key is never in CI.
Usage: tools/supply-chain/provenance.py <directory with the metadata of build.sh> <directory>
Licence: AGPL-3.0-only
"""

import json
import os
import sys
from collections.abc import Mapping
from pathlib import Path


def statement(name: str, metadata: dict, run: Mapping[str, str]) -> dict:
    """Return the statement for one image from the metadata of its build and the workflow run."""
    repository = f"{run['GITHUB_SERVER_URL']}/{run['GITHUB_REPOSITORY']}"
    workflow, _, ref = run["GITHUB_WORKFLOW_REF"].partition("@")
    path = workflow.removeprefix(f"{run['GITHUB_REPOSITORY']}/")
    source = {"uri": f"git+{repository}@{ref}", "digest": {"gitCommit": run["GITHUB_SHA"]}}
    algorithm, _, digest = metadata["containerimage.digest"].partition(":")
    return {
        "_type": "https://in-toto.io/Statement/v1",
        "subject": [{"name": f"mycelvion/{name}", "digest": {algorithm: digest}}],
        "predicateType": "https://slsa.dev/provenance/v1",
        "predicate": {
            "buildDefinition": {
                "buildType": "https://actions.github.io/buildtypes/workflow/v1",
                "externalParameters": {"workflow": {"repository": repository, "ref": ref, "path": path}},
                "internalParameters": {"github": {"event_name": run["GITHUB_EVENT_NAME"]}},
                "resolvedDependencies": [source, *metadata["buildx.build.provenance"]["materials"]],
            },
            "runDetails": {
                "builder": {"id": f"{repository}/{path}@{ref}"},
                "metadata": {
                    "invocationId": f"{repository}/actions/runs/{run['GITHUB_RUN_ID']}"
                    f"/attempts/{run['GITHUB_RUN_ATTEMPT']}"
                },
            },
        },
    }


def main() -> None:
    """Write one statement per image."""
    source, target = (Path(argument) for argument in sys.argv[1:])
    target.mkdir(parents=True, exist_ok=True)
    for file in sorted(source.glob("*.json")):
        written = statement(file.stem, json.loads(file.read_text(encoding="utf-8")), os.environ)
        (target / f"{file.stem}.provenance.json").write_text(json.dumps(written, indent=2) + "\n", encoding="utf-8")
        print(f"{file.stem}: {written['subject'][0]['digest']}")


if __name__ == "__main__":
    main()
