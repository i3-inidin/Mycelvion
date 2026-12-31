"""Tests for guide.py. Run: PYTHONPATH=tools/contracts python3 -m unittest discover -s tools/contracts/tests"""

import tempfile
import unittest
from pathlib import Path

import guide

TEXT = """# Guide

## 1. Prerequisites

| ID | Prerequisite |
|---|---|
| R-01 | Machines |
| R-02 | A key store |

## 2. Steps

### 2.1 The order

| Step | Who | What | It has worked when | Item |
|---|---|---|---|---|
| 1 | C | Set up the key store | It is unsealed | R-02 |
| 2 | C | Start | All are ready | R-02, `chain` |
| 3 | C | The readiness check | It says so | – |

### 2.2 Roles

| When | Roles |
|---|---|
| Always | `auditors` |

## 3. Readiness check

| Check | Pass when |
|---|---|
| R-01 to R-02 | They are there |
| `chain` | It takes entries |
"""
PROGRAM = """const (
	Units    ID = "R-01"
	KeyStore ID = "R-02"
	Chain    ID = "chain"
)

var guide = []entry{
	{Units, nil, "Machines", "", notYet},
	{KeyStore, []int{1, 2}, "The key store", "", notYet},
	{Chain, []int{2}, "The chain", "", notYet},
}
"""


class GuideTest(unittest.TestCase):
    """What the check says about a guide and a program."""

    def problems(self, text: str = TEXT, program: str = PROGRAM) -> list[str]:
        """Return what the check finds."""
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            for path, content in ((guide.GUIDE, text), (guide.PROGRAM, program)):
                (root / path).parent.mkdir(parents=True)
                (root / path).write_text(content, encoding="utf-8")
            found: list[str] = []
            guide.check(root, lambda path, message: found.append(f"{path.name}: {message}"))
            return found

    def test_the_same_items_and_steps_are_fine(self) -> None:
        self.assertEqual(self.problems(), [])

    def test_every_step_names_an_item(self) -> None:
        self.assertIn("step 1", self.problems(TEXT.replace("| It is unsealed | R-02 |", "| It is unsealed | – |"))[0])
        self.assertIn("step 2", self.problems(TEXT.replace("R-02, `chain` |", "R-02, `chain`, R-03 |"))[0])

    def test_the_program_knows_every_item(self) -> None:
        less = PROGRAM.replace('\t{Chain, []int{2}, "The chain", "", notYet},\n', "")
        self.assertEqual(self.problems(program=less), ["guide.go: the item chain is missing"])
        self.assertEqual(self.problems(TEXT.replace("| R-01 to R-02 | They are there |\n", "")
                                       .replace("| R-01 | Machines |\n", "")),
                         ["installation.md: the item R-01 is missing"])

    def test_the_steps_are_those_of_the_guide(self) -> None:
        other = PROGRAM.replace("[]int{1, 2}", "[]int{1}")
        self.assertEqual(self.problems(program=other),
                         ["guide.go: R-02 belongs to the steps [1, 2] of the guide, not [1]"])


if __name__ == "__main__":
    unittest.main()
