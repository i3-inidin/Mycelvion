"""Tests what a contract has to say about the callers of its operations."""

from declarations import problems
from declared import declared
from installation import TEXT, Installation, calls

FILE = "k13-evidence.openapi.yaml"
EVERYBODY = {"x-mycelvion-public": True}


class Declarations(Installation):
    """The rules of the interface catalogue, section 3."""

    def found(self, **operation: object) -> list[str]:
        """Return the problems of a contract with one operation."""
        place = self.write({FILE: calls(TEXT, TEXT, **operation)})
        return list(problems(declared(place / FILE)))

    def test_an_operation_names_one_of_the_known_proofs(self) -> None:
        self.assertEqual(self.found(security=[{"mtls": []}]), [])
        self.assertEqual(self.found(security=[]), [])
        self.assertIn("none of ADR-0038", self.found(security=[{"session": []}])[0])

    def test_what_is_for_everybody_asks_for_no_proof(self) -> None:
        self.assertEqual(self.found(security=[], **EVERYBODY), [])
        self.assertIn("is for everybody", self.found(security=[{"mtls": []}], **EVERYBODY)[0])
