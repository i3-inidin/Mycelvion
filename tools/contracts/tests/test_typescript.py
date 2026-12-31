"""Tests of the types for TypeScript (typescript.py): what the shapes of our contracts become."""

import unittest

from typescript import module

ID = {"type": "string", "pattern": "^[a-z]+$", "description": "Name of a thing"}
THING = {
    "type": "object",
    "required": ["id", "made-of"],
    "properties": {
        "id": {"$ref": "#/$defs/common.Id"},
        "made-of": {"type": "array", "items": {"$ref": "#/$defs/k01-things.Part"}},
        "state": {"type": "string", "enum": ["new", "old"], "description": "How it is */ now"},
        "size": {"type": ["integer", "null"]},
        "marks": {"type": "object", "additionalProperties": {"type": "boolean"}},
        "anything": {},
    },
}
DEFINITIONS = {
    "common.Id": ID,
    "k01-things.Thing": THING,
    "k01-things.Part": {
        "description": "One of two. " * 12,
        "oneOf": [{"$ref": "#/$defs/k01-things.Thing"}, {"type": "object", "properties": {"kind": {"const": 1}}}],
    },
    "k01-things.Kept": {
        "allOf": [
            {"$ref": "#/$defs/k01-things.Thing"},
            {"type": "object", "required": ["since"], "properties": {"since": {"type": "string"}}},
            {"if": {"required": ["size"]}, "then": {"required": ["marks"]}},
        ],
        "oneOf": [{"required": ["size"]}, {"required": ["state"]}],
    },
    "k01-other.Unused": {"type": "string"},
    "op.keep.request": {"$ref": "#/$defs/k01-things.Thing"},
    "op.keep.200": {"type": "array", "items": {"$ref": "#/$defs/k01-things.Kept"}},
    "op.keep.400": {"$ref": "#/$defs/k01-other.Unused"},
    "op.keep.parameter.shelf": {"$ref": "#/$defs/common.Id"},
    "op.keep.parameter.Idempotency-Key": {"type": "string"},
    "op.keep.event.kept": {"$ref": "#/$defs/k01-things.Thing"},
}
PARAMETERS = [
    {"name": "shelf", "in": "path", "required": True, "schema": "op.keep.parameter.shelf"},
    {"name": "Idempotency-Key", "in": "header", "required": False, "schema": "op.keep.parameter.Idempotency-Key"},
]
KEEP = {
    "id": "keep",
    "summary": "Keep a thing",
    "parameters": PARAMETERS,
    "request": {"required": True, "content": {"application/json": "op.keep.request"}},
    "responses": {
        "200": {"application/json": "op.keep.200"},
        "204": {},
        "400": {"application/problem+json": "op.keep.400"},
    },
    "events": {"kept": "op.keep.event.kept"},
}
STATE = {"id": "state", "summary": "", "parameters": [], "request": None, "responses": {"200": {"text/plain": "x"}}}
WANTED = """\
// @generated from contracts/k01-things.openapi.yaml
// The types of k01.things.v1, version 0.1.0.

/** What goes into every operation and what comes back. */
export interface Operations {
  /** Keep a thing */
  readonly keep: {
    readonly input: {
      readonly shelf: Id;
      readonly "Idempotency-Key"?: string;
      readonly body: Thing;
    };
    readonly answers: {
      readonly 200: ReadonlyArray<Kept>;
      readonly 204: undefined;
    };
    readonly events: {
      readonly kept: Thing;
    };
  };

  readonly state: {
    readonly input: {
      readonly [name: string]: never;
    };
    readonly answers: {
      readonly 200: string;
    };
  };
}

/** Name of a thing */
export type Id = string;

export type Kept = Thing & {
  readonly since: string;
};

/**
 * One of two. One of two. One of two. One of two. One of two. One of two. One of two. One of two.
 * One of two. One of two. One of two. One of two.
 */
export type Part = Thing | {
  readonly kind?: 1;
};

export interface Thing {
  readonly id: Id;
  readonly "made-of": ReadonlyArray<Part>;
  /** How it is *\\/ now */
  readonly state?: "new" | "old";
  readonly size?: number | null;
  readonly marks?: {
    readonly [name: string]: boolean;
  };
  readonly anything?: unknown;
}
"""


def document(definitions: dict, *operations: dict) -> dict:
    """Return what generate.py makes of a contract."""
    return {
        "$comment": "@generated from contracts/k01-things.openapi.yaml",
        "contract": "k01.things.v1",
        "version": "0.1.0",
        "operations": list(operations),
        "schemas": {"$defs": definitions},
    }


class TypesTest(unittest.TestCase):
    """Compares whole files, because every space of them ends up in the units."""

    maxDiff = None

    def test_types_follow_the_schemas(self) -> None:
        self.assertEqual(module(document(DEFINITIONS, KEEP, STATE)), WANTED)

    def test_two_types_with_one_name_get_that_of_their_file(self) -> None:
        """Otherwise one of them would silently stand for the other."""
        definitions = DEFINITIONS | {"k02-things.Id": {"type": "integer"}}
        self.assertIn("readonly id: CommonId;", module(document(definitions, KEEP)))

    def test_one_of_several_objects_is_no_interface(self) -> None:
        """TypeScript has no interface that is one object or another."""
        options = [{"type": "object", "properties": {"kind": {"const": kind}}} for kind in (1, 2)]
        written = module(document(DEFINITIONS | {"k01-things.Part": {"oneOf": options}}, KEEP))
        wanted = "export type Part = {\n  readonly kind?: 1;\n} | {\n  readonly kind?: 2;\n};\n"
        self.assertIn(wanted, written)

    def test_what_has_no_types_is_refused(self) -> None:
        with self.assertRaisesRegex(ValueError, "only for contracts with operations"):
            module({"contract": "k01.errors.v1", "errors": []})
        double = KEEP | {"parameters": [*PARAMETERS, PARAMETERS[0]]}
        with self.assertRaisesRegex(ValueError, "keep: two parameters have one name"):
            module(document(DEFINITIONS, double))


if __name__ == "__main__":
    unittest.main()
