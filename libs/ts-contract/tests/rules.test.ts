// Tests every rule with values that have to pass it and with values that must not.

import assert from "node:assert/strict";
import { test } from "node:test";

import { Contract, Fault } from "../src/index.ts";
import { RULES } from "../src/rules.ts";

interface Case {
  readonly schema: object;
  readonly good: readonly unknown[];
  readonly bad: readonly unknown[];
}

const SHORT = { type: "string", maxLength: 3 };
const SIZED = { type: "object", required: ["size"] };

const CASES: Readonly<Record<string, Case>> = {
  type: {
    schema: { type: ["integer", "null"] },
    good: [1, -2, 0, null],
    bad: [1.5, "1", true, [], {}, undefined],
  },
  const: { schema: { const: { a: [1] } }, good: [{ a: [1] }], bad: [{ a: [2] }, { a: 1 }, 1] },
  enum: { schema: { enum: ["new", 7, null] }, good: ["new", 7, null], bad: ["old", "7", false] },
  minLength: { schema: { minLength: 2 }, good: ["ab", "🐙🐙", 1], bad: ["a", "🐙", ""] },
  maxLength: { schema: { maxLength: 2 }, good: ["ab", "🐙🐙", 123], bad: ["abc", "🐙🐙🐙"] },
  pattern: { schema: { pattern: "^\\p{Lu}[a-z]*$" }, good: ["Shelf", "Ä", 1], bad: ["shelf", ""] },
  format: {
    schema: { format: "date-time" },
    good: ["2026-12-31T23:59:59Z", "2026-12-31T23:59:59.5+01:00", 1],
    bad: ["2026-12-31", "2026-13-31T23:59:59Z", "2026-12-31T23:59:59"],
  },
  minimum: { schema: { minimum: 1 }, good: [1, 1.5, "0"], bad: [0, 0.9] },
  maximum: { schema: { maximum: 1 }, good: [1, -5, "2"], bad: [1.1, 2] },
  minItems: { schema: { minItems: 1 }, good: [[1], {}], bad: [[]] },
  maxItems: { schema: { maxItems: 1 }, good: [[], [1], "ab"], bad: [[1, 2]] },
  uniqueItems: {
    schema: { uniqueItems: true },
    good: [[], [1, "1", null, false], [{ a: 1 }, { a: 2 }, { b: 1 }]],
    bad: [
      [1, 2, 1],
      [
        { a: 1, b: [2] },
        { b: [2], a: 1 },
      ],
    ],
  },
  items: { schema: { items: SHORT }, good: [[], ["abc", ""], "abcd"], bad: [["abc", "abcd"], [1]] },
  minProperties: { schema: { minProperties: 1 }, good: [{ a: 1 }, []], bad: [{}] },
  maxProperties: { schema: { maxProperties: 1 }, good: [{}, { a: 1 }], bad: [{ a: 1, b: 2 }] },
  required: { schema: { required: ["a"] }, good: [{ a: null }, "a"], bad: [{}, { b: 1 }] },
  properties: {
    schema: { properties: { a: SHORT } },
    good: [{}, { a: "abc", b: 1 }, "abcd"],
    bad: [{ a: "abcd" }, { a: 1 }],
  },
  additionalProperties: {
    schema: { properties: { a: true }, additionalProperties: SHORT },
    good: [{ a: 1, b: "abc" }, {}],
    bad: [{ b: 1 }, { toString: 1 }],
  },
  propertyNames: { schema: { propertyNames: SHORT }, good: [{ abc: 1 }, []], bad: [{ abcd: 1 }] },
  dependentRequired: {
    schema: { dependentRequired: { a: ["b"] } },
    good: [{}, { b: 1 }, { a: 1, b: 1 }, []],
    bad: [{ a: 1 }],
  },
  allOf: { schema: { allOf: [SHORT, { minLength: 2 }] }, good: ["ab"], bad: ["a", "abcd"] },
  anyOf: { schema: { anyOf: [SHORT, SIZED] }, good: ["ab", { size: 1 }], bad: ["abcd", {}] },
  oneOf: { schema: { oneOf: [SHORT, { minLength: 2 }] }, good: ["a", "abcd"], bad: ["ab"] },
  not: { schema: { not: SHORT }, good: ["abcd", 1], bad: ["abc"] },
  if: {
    schema: { if: SIZED, then: { required: ["unit"] }, else: { maxProperties: 0 } },
    good: [{ size: 1, unit: "m" }, {}],
    bad: [{ size: 1 }, { unit: "m" }],
  },
};

for (const [keyword, { schema, good, bad }] of Object.entries(CASES)) {
  test(`the rule of ${keyword}`, () => {
    const contract = contractWith({ value: schema });
    for (const value of good) {
      contract.check("value", value, "the value");
    }
    for (const value of bad) {
      const wrong = () => {
        contract.check("value", value, "the value");
      };
      assert.throws(wrong, Fault, JSON.stringify(value));
    }
  });
}

test("every rule has its case", () => {
  assert.deepEqual(Object.keys(CASES).sort(), Object.keys(RULES).sort());
});

test("every format of the contracts is checked", () => {
  const formats = {
    date: ["2026-12-31", "31.12.2026"],
    duration: ["P1DT2H", "P"],
    email: ["a@example.org", "a at example.org"],
    uri: ["https://example.org/a", "/a"],
    "uri-reference": ["/a?b=c", "https://["],
  };
  for (const [format, [good, bad]] of Object.entries(formats)) {
    const contract = contractWith({ value: { format } });
    contract.check("value", good, "the value");
    assert.throws(
      () => {
        contract.check("value", bad, "the value");
      },
      new RegExp(`the value is no ${format}`),
    );
  }
});

test("a rule that nobody knows stops the program", () => {
  assert.throws(() => contractWith({ value: { multipleOf: 2 } }), /keyword multipleOf/);
  assert.throws(() => contractWith({ value: { format: "iban" } }), /format iban/);
  assert.throws(() => contractWith({ value: { allOf: {} } }), /lacks its list/);
});

test("keywords that only explain something need no rule", () => {
  const schema = { title: "a", description: "b", examples: [1], default: 1, "x-mycelvion-data": 1 };
  contractWith({ value: schema }).check("value", "anything", "the value");
});

test("a fault names the place and the rule, but not the value", () => {
  const tree = {
    type: "object",
    properties: { name: SHORT, children: { items: { $ref: "#/$defs/tree" } } },
    additionalProperties: false,
  };
  const contract = contractWith({ tree });
  contract.check("tree", { name: "a", children: [{ children: [] }] }, "the tree");
  const faults = {
    "/children/1/name is longer than 3": { children: [{}, { name: "four" }] },
    "/children/0/colour is not allowed": { children: [{ colour: "red" }] },
    " is not of the type object": "tree",
  };
  for (const [fault, value] of Object.entries(faults)) {
    assert.throws(
      () => {
        contract.check("tree", value, "the tree");
      },
      { name: "Fault", message: `test.shelf.v1: the tree${fault}` },
    );
  }
});

/** Returns a contract that has only schemas. */
function contractWith(schemas: object): Contract {
  const generated = { contract: "test.shelf.v1", operations: [], schemas: { $defs: schemas } };
  return Contract.load("test.shelf.v1", generated);
}
