"""Tests what the comparison of two schemas finds and what it means."""

import unittest

from differences import Comparison

TEXT = {"type": "string"}
OPEN = {"type": "object", "required": ["id"], "properties": {"id": TEXT, "size": {"type": "integer"}}}
CLOSED = {**OPEN, "additionalProperties": False}


def with_field(schema: dict, name: str, field: dict, *, required: bool = False) -> dict:
    """Return an object schema with one more field."""
    names = [*schema["required"], name] if required else schema["required"]
    return {**schema, "required": names, "properties": {**schema["properties"], name: field}}


def differences(old: object, new: object, definitions: tuple[dict, dict] = ({}, {}), shared: str = "") -> list[tuple]:
    """Return place, "wider" or "narrower" and text of every difference."""
    comparison = Comparison(*definitions, shared)
    comparison.compare(old, new, "")
    words = {(True, False): "wider", (False, True): "narrower", (True, True): "both"}
    return [(each.place, words[each.widens, each.narrows], each.text) for each in comparison.found]


class Fields(unittest.TestCase):
    """Fields of objects."""

    def test_a_new_optional_field_of_an_open_object_breaks_nobody(self) -> None:
        self.assertEqual(differences(OPEN, with_field(OPEN, "note", TEXT)), [])

    def test_a_reader_with_a_closed_object_refuses_a_new_field(self) -> None:
        found = differences(CLOSED, with_field(CLOSED, "note", TEXT))
        self.assertEqual(found, [(".note", "wider", "is accepted now")])

    def test_a_new_required_field_accepts_less(self) -> None:
        found = differences(OPEN, with_field(OPEN, "note", TEXT, required=True))
        self.assertEqual(found, [(".note", "narrower", "is required now")])

    def test_a_field_that_is_gone_is_found_in_open_and_closed_objects(self) -> None:
        without = {**OPEN, "properties": {"id": TEXT}}
        self.assertEqual(differences(OPEN, without), [(".size", "wider", "is no longer described")])
        found = differences(CLOSED, {**without, "additionalProperties": False})
        self.assertEqual(found, [(".size", "narrower", "is no longer accepted")])

    def test_an_optional_field_that_was_required_may_be_missing(self) -> None:
        found = differences(OPEN, {**OPEN, "required": []})
        self.assertEqual(found, [(".id", "wider", "is no longer required")])

    def test_closing_an_object_accepts_less(self) -> None:
        self.assertEqual(differences(OPEN, CLOSED), [(".*", "narrower", "is no longer accepted")])


class Values(unittest.TestCase):
    """Types, values, limits and texts."""

    def test_values_that_come_and_go(self) -> None:
        found = differences({"enum": ["a", "b"]}, {"enum": ["b", "c"]})
        self.assertEqual(found, [("", "wider", 'value "c" is new'), ("", "narrower", 'value "a" is gone')])

    def test_a_type_beside_a_list_of_values_says_nothing_new(self) -> None:
        self.assertEqual(differences({"enum": ["a"]}, {"type": "string", "const": "a"}), [])

    def test_null_as_another_type_accepts_more(self) -> None:
        found = differences(TEXT, {"type": ["string", "null"]})
        self.assertEqual(found, [("", "wider", "type accepted now: null")])

    def test_limits_in_both_directions(self) -> None:
        cases = [
            ({"maxLength": 5}, {"maxLength": 9}, "wider"),
            ({"maxLength": 9}, {"maxLength": 5}, "narrower"),
            ({"minimum": 1}, {"minimum": 0}, "wider"),
            ({"minimum": 0}, {"minimum": 1}, "narrower"),
            ({}, {"maxItems": 5}, "narrower"),
            ({"minItems": 1}, {}, "wider"),
        ]
        for old, new, expected in cases:
            with self.subTest(old=old, new=new):
                self.assertEqual([word for _, word, _ in differences(old, new)], [expected])

    def test_another_pattern_cannot_be_judged(self) -> None:
        found = differences({"pattern": "^a$"}, {"pattern": "^b$"})
        self.assertEqual(found, [("", "both", "pattern changed")])

    def test_explanations_are_no_difference(self) -> None:
        new = {**TEXT, "description": "Other words", "examples": ["x"], "x-note": 1, "default": "x"}
        self.assertEqual(differences({**TEXT, "description": "Words"}, new), [])

    def test_another_default_changes_what_a_missing_value_means(self) -> None:
        found = differences({**TEXT, "default": "x"}, {**TEXT, "default": "y"})
        self.assertEqual(found, [("", "both", "default changed")])


class Structure(unittest.TestCase):
    """References, lists and combinations."""

    def test_a_schema_that_moves_to_a_definition_stays_the_same(self) -> None:
        definitions = ({}, {"Id": TEXT})
        self.assertEqual(differences(TEXT, {"$ref": "#/$defs/Id"}, definitions), [])

    def test_a_keyword_beside_a_reference_applies_in_every_place(self) -> None:
        reference = {"$ref": "#/$defs/Id"}
        fields = [{"a": reference, "b": {**reference, "maxLength": size}} for size in (9, 5)]
        found = differences(*({"properties": each} for each in fields), ({"Id": TEXT}, {"Id": TEXT}))
        self.assertEqual(found, [(".b", "narrower", "maxLength 9 -> 5")])

    def test_conditions_that_apply_together_are_one_schema(self) -> None:
        extra = {"type": "object", "required": ["note"], "properties": {"note": TEXT}}
        parts = {"allOf": [{"$ref": "#/$defs/Entry"}, extra]}
        whole = with_field(OPEN, "note", TEXT, required=True)
        self.assertEqual(differences(parts, whole, ({"Entry": OPEN}, {})), [])
        self.assertEqual(differences(parts, OPEN, ({"Entry": OPEN}, {})), [
            (".note", "wider", "is no longer required"),
            (".note", "wider", "is no longer described"),
        ])  # fmt: skip

    def test_a_recursive_schema_ends_and_is_compared_once(self) -> None:
        def tree(value: dict) -> dict:
            children = {"type": "array", "items": {"$ref": "#/$defs/Tree"}}
            either = {"oneOf": [{"$ref": "#/$defs/Tree"}, {"type": "null"}]}
            return {"Tree": {"type": "object", "properties": {"v": value, "all": children, "next": either}}}

        reference = {"$ref": "#/$defs/Tree"}
        self.assertEqual(differences(reference, reference, (tree(TEXT), tree(TEXT))), [])
        found = differences(reference, reference, (tree(TEXT), tree({"type": "boolean"})))
        self.assertEqual([place for place, _, _ in found], [".v"])

    def test_shared_definitions_are_left_to_their_own_comparison(self) -> None:
        reference = {"$ref": "#/$defs/common.Id"}
        definitions = ({"common.Id": TEXT}, {"common.Id": {"type": "integer"}})
        self.assertEqual(differences(reference, reference, definitions, "common."), [])
        self.assertNotEqual(differences(reference, reference, definitions), [])

    def test_elements_of_a_list(self) -> None:
        found = differences({"items": TEXT}, {"items": {"type": "integer"}})
        self.assertEqual([(place, word) for place, word, _ in found], [("[]", "both")])

    def test_one_more_alternative_accepts_more_and_one_more_condition_less(self) -> None:
        one, two = [{"type": "string"}], [{"type": "integer"}, {"type": "string"}]
        self.assertEqual(differences({"oneOf": one}, {"oneOf": two}), [("", "wider", "oneOf: 0 gone, 1 new")])
        self.assertEqual(differences({}, {"anyOf": one}), [("", "narrower", "anyOf: 0 gone, 1 new")])
        closed = [{"properties": {name: TEXT}, "additionalProperties": False} for name in "abc"]
        found = differences({"allOf": closed}, {"allOf": closed[1:]})
        self.assertEqual(found, [("", "wider", "allOf: 1 gone, 0 new")])

    def test_a_changed_alternative_is_compared_in_place(self) -> None:
        old = {"oneOf": [OPEN, {"type": "null"}]}
        new = {"oneOf": [{"type": "null"}, with_field(OPEN, "note", TEXT, required=True)]}
        self.assertEqual(differences(old, new), [(".note", "narrower", "is required now")])

    def test_a_changed_condition_cannot_be_judged(self) -> None:
        old, new = {"if": {"required": ["a"]}}, {"if": {"required": ["b"]}}
        self.assertEqual(differences(old, old), [])
        self.assertEqual(differences(old, new), [("", "both", "if changed")])


if __name__ == "__main__":
    unittest.main()
