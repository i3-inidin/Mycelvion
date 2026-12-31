// Tests of the error catalogue and of the chain back to the origin of an error (ADR-0042).

import assert from "node:assert/strict";
import { test } from "node:test";

import {
  ALERTS,
  Catalogue,
  PERSON_MESSAGES,
  type Problem,
  PROBLEM_CLASSES,
  REACTIONS,
} from "../src/index.ts";
import contract from "./generated/errors.catalogue.v1.json" with { type: "json" };

const EVIDENCE = { sequence: 7, hash: `sha256:${"0123456789abcdef".repeat(4)}` };

test("a new problem takes status, title and retry from the catalogue", () => {
  const cause = new Error("connect ECONNREFUSED");
  const created = Catalogue.shared("k01").create("halted.provider", { cause });
  assert.deepEqual(created.body, {
    type: "urn:mycelvion:problem:halted",
    title: "Halted",
    status: 503,
    code: "k01.halted.provider",
    class: "halted",
    retryable: true,
  });
  assert.match(created.message, /ECONNREFUSED/);
  assert.equal(created.cause, cause);
});

test("a code that is not in the catalogue never leaves the component", () => {
  const created = Catalogue.shared("k01").create("halted.made_up", { cause: "the reason" });
  assert.equal(created.body.code, "k01.internal.unexpected");
  assert.match(created.message, /halted\.made_up/);
  assert.equal((created.cause as Error).cause, "the reason");
});

test("the origin stays over several hops", () => {
  const first = Catalogue.shared("k18").create("halted.keys", { evidence: EVIDENCE });
  const second = pass("k13", "halted.keys", "k18", "wrapKey", first);
  const third = pass("k01", "unavailable.provider", "k13", "writeEntry", second);
  assert.deepEqual(third.body.origin, { code: "k18.halted.keys", evidence: EVIDENCE });
  assert.deepEqual(third.body.hops, [
    { component: "k18", operation: "wrapKey", code: "k18.halted.keys" },
    { component: "k13", operation: "writeEntry", code: "k13.halted.keys" },
  ]);
  assert.equal(third.cause, second);
});

test("a chain has an end when components call in a circle", () => {
  let current = Catalogue.shared("k05").create("unavailable.provider");
  for (let round = 0; round < 40; round += 1) {
    current = pass("k05", "unavailable.provider", "k05", "loop", current);
  }
  assert.equal(current.body.hops?.length, 16);
  assert.equal(current.first().code, "k05.unavailable.provider");
});

test("an own problem stays as it is, and every other error is hidden", () => {
  const catalogue = Catalogue.shared("k01");
  const own = catalogue.create("invalid.request", { detail: "name" });
  assert.equal(catalogue.from(own), own);
  assert.equal(own.message, "k01.invalid.request: name");
  const foreign = Catalogue.shared("k05").create("halted.evidence");
  for (const thrown of [foreign, new TypeError("undefined is not a function"), "oops"]) {
    const hidden = catalogue.from(thrown);
    assert.equal(hidden.body.code, "k01.internal.unexpected");
    assert.equal(hidden.cause, thrown);
    assert.equal(hidden.body.detail, undefined);
  }
});

test("a code is found with and without the number of the component", () => {
  const catalogue = Catalogue.shared("k01");
  assert.equal(catalogue.entry("k01.halted.halt")?.person_message, "paused");
  assert.equal(catalogue.entry("halted.halt")?.reaction, "halt");
  assert.equal(catalogue.entry("k05.halted.halt"), undefined);
  assert.equal(catalogue.entry("halted.made_up"), undefined);
});

test("a wait of the catalogue goes into the problem, and a given one before it", () => {
  const catalogue = Catalogue.shared("k01");
  assert.equal(catalogue.create("unavailable.overloaded").retryAfter, 1000);
  assert.equal(catalogue.create("unavailable.overloaded", { retryAfter: 5000 }).retryAfter, 5000);
  assert.equal(catalogue.create("halted.halt").retryAfter, undefined);
});

test("a catalogue that is broken or belongs to another component is refused", () => {
  const unexpected = Catalogue.shared("k01").entry("internal.unexpected");
  const generated = { contract: "k01.errors.v1", errors: [unexpected] };
  assert.equal(Catalogue.load("k01", generated).entries().length, 1);
  assert.throws(() => Catalogue.load("k05", generated), /not the error catalogue k05/);
  assert.throws(() => Catalogue.load("k01", null), /not the error catalogue k01/);
  assert.throws(() => Catalogue.load("k01", { ...generated, errors: [] }), /shared reasons/);
  const faulty = { ...generated, errors: [{ ...unexpected, reaction: "carry_on" }] };
  assert.throws(() => Catalogue.load("k01", faulty), /field reaction/);
});

test("the contract knows the same reactions, messages, alerts and classes", () => {
  const { "error-catalogue.Entry": entry, "error-catalogue.Reaction": reaction } =
    contract.schemas.$defs;
  assert.deepEqual([...REACTIONS], reaction.enum);
  assert.deepEqual([...PERSON_MESSAGES], entry.properties.person_message.enum);
  assert.deepEqual([...ALERTS], entry.properties.alert.enum);
  assert.ok(entry.properties.code.pattern.startsWith(`^(${PROBLEM_CLASSES.join("|")})`));
});

test("whoever reads that somebody is looking at it is told the truth", () => {
  for (const entry of Catalogue.shared("k01").entries()) {
    if (entry.person_message === "being_looked_at") {
      assert.notEqual(entry.alert, "none", entry.code);
    }
  }
});

/** Returns the problem with which a component ends its call after a provider has failed. */
function pass(
  component: string,
  code: string,
  provider: string,
  operation: string,
  problem: Problem,
): Problem {
  return Catalogue.shared(component).create(code, {
    received: { component: provider, operation, problem },
  });
}
