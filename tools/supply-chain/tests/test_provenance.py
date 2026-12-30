"""Tests the statement about where an image comes from."""

import unittest

from provenance import statement

BASE = {"uri": "pkg:docker/base@1?digest=sha256:11", "digest": {"sha256": "11"}}
RUN = {
    "GITHUB_SERVER_URL": "https://github.com",
    "GITHUB_REPOSITORY": "owner/name",
    "GITHUB_WORKFLOW_REF": "owner/name/.github/workflows/supply-chain.yml@refs/heads/main",
    "GITHUB_SHA": "abc",
    "GITHUB_EVENT_NAME": "schedule",
    "GITHUB_RUN_ID": "7",
    "GITHUB_RUN_ATTEMPT": "2",
}


class Statement(unittest.TestCase):
    """The statement of one image."""

    def test_names_the_image_the_commit_the_bases_and_the_run(self) -> None:
        metadata = {"containerimage.digest": "sha256:22", "buildx.build.provenance": {"materials": [BASE]}}
        found = statement("k13-evidence", metadata, RUN)
        self.assertEqual(found["subject"], [{"name": "mycelvion/k13-evidence", "digest": {"sha256": "22"}}])
        source = {"uri": "git+https://github.com/owner/name@refs/heads/main", "digest": {"gitCommit": "abc"}}
        definition, details = (found["predicate"][part] for part in ("buildDefinition", "runDetails"))
        self.assertEqual(definition["resolvedDependencies"], [source, BASE])
        self.assertEqual(definition["externalParameters"]["workflow"]["path"], ".github/workflows/supply-chain.yml")
        workflow = "https://github.com/owner/name/.github/workflows/supply-chain.yml@refs/heads/main"
        self.assertEqual(details["builder"]["id"], workflow)
        self.assertEqual(details["metadata"]["invocationId"], "https://github.com/owner/name/actions/runs/7/attempts/2")


if __name__ == "__main__":
    unittest.main()
