// Tests what can be asked.

import assert from "node:assert/strict";
import { test } from "node:test";

import { Contract } from "@mycelvion/contract";

import contract from "../src/adapters/k01/generated/k01.api.v1.json" with { type: "json" };
import { beginOf, faultIn, LONGEST_QUESTION } from "../src/domain/conversation/question.ts";

test("the application allows the same questions as the contract", () => {
  const api = Contract.load("k01.api.v1", contract);
  const schema = api.operation("ask").request?.content["application/json"] ?? "";
  const cases = {
    empty: ["", " \n\t"],
    too_long: ["x".repeat(LONGEST_QUESTION + 1), "🍄".repeat(LONGEST_QUESTION + 1)],
    none: ["?", "x".repeat(LONGEST_QUESTION), "🍄".repeat(LONGEST_QUESTION)],
  };
  for (const [fault, questions] of Object.entries(cases)) {
    for (const question of questions) {
      const check = (): void => {
        api.check(schema, { question }, "the question");
      };
      assert.equal(faultIn(question) ?? "none", fault);
      if (fault === "none") {
        assert.doesNotThrow(check);
      } else {
        assert.throws(check);
      }
    }
  }
});

test("only a long question needs a shorter heading", () => {
  assert.equal(beginOf("What?"), undefined);
  assert.equal(beginOf("x".repeat(150)), undefined);
  assert.equal(beginOf("🍄".repeat(151)), `${"🍄".repeat(150)}…`);
});
