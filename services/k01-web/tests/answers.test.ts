// Tests what the application makes of the answers that K01 sends.

import assert from "node:assert/strict";
import { test } from "node:test";

import { answerOf, claimOf } from "../src/adapters/k01/answers.ts";
import type { Answer, Citation } from "../src/adapters/k01/generated/k01.api.v1.ts";
import { canBeOpened } from "../src/domain/address.ts";
import { sourcesOf } from "../src/domain/conversation/answer.ts";
import { Trouble } from "../src/domain/trouble.ts";

/** The host of the application. */
const HOST = "mycelvion.example";
const FULL: Citation = {
  passage: "019b7000-0000-7000-8000-000000000010",
  status: "reviewed",
  title: "Framework contract",
  link: "https://files.example/contract",
  quote: "The contract runs until 31 March.",
  modified: "2026-03-01T10:00:00.000Z",
  valid_until: "2027-03-31T00:00:00.000Z",
};
const BARE: Citation = { passage: "019b7000-0000-7000-8000-000000000011", status: "proposal" };
/** What every answer has. */
const ALWAYS = {
  id: "019b7000-0000-7000-8000-000000000020",
  made_by_ai: true,
  question: "When does the contract end?",
  evidence: { sequence: 42, hash: `sha256:${"f".repeat(64)}` },
} as const;
const SENT: Answer = {
  ...ALWAYS,
  outcome: "answered",
  claims: [{ text: "In March.", citations: [FULL], status: "reviewed" }],
  status: "reviewed",
};

test("everything that K01 says about a source reaches the person", () => {
  assert.deepEqual(claimOf({ text: "In March.", citations: [FULL, BARE], status: "proposal" }), {
    text: "In March.",
    sources: [
      {
        passage: FULL.passage,
        status: "reviewed",
        title: "Framework contract",
        address: "https://files.example/contract",
        quote: "The contract runs until 31 March.",
        modified: new Date("2026-03-01T10:00:00.000Z"),
        validUntil: new Date("2027-03-31T00:00:00.000Z"),
      },
      {
        passage: BARE.passage,
        status: "proposal",
        title: undefined,
        address: undefined,
        quote: undefined,
        modified: undefined,
        validUntil: undefined,
      },
    ],
  });
});

test("an answer has its proof and everything that a person has to know about it", () => {
  const answer = answerOf({
    ...SENT,
    completeness: "partial",
    missing_source_types: ["imap"],
    memory: "unavailable",
    remembered: [{ state: "stored", text: "in bullet points" }, { state: "unclear" }],
    differing: [BARE],
    removed_claims: 2,
    withheld_claims: 1,
    removed_contradictions: 4,
    withheld_contradictions: 3,
  });
  assert.equal(answer.evidence, 42);
  assert.deepEqual(answer.silent, ["imap"]);
  assert.equal(answer.memory, "unavailable");
  assert.deepEqual(answer.remembered, [
    { state: "stored", text: "in bullet points" },
    { state: "unclear" },
  ]);
  assert.deepEqual([answer.removedContradictions, answer.withheldContradictions], [4, 3]);
  const { outcome } = answer;
  assert.ok(outcome.kind === "answered");
  assert.deepEqual([outcome.status, outcome.removed, outcome.withheld], ["reviewed", 2, 1]);
  assert.deepEqual(
    outcome.differing.map(({ passage }) => passage),
    [BARE.passage],
  );
  assert.deepEqual(answerOf({ ...SENT, completeness: "partial" }).silent, []);
  assert.equal(answerOf({ ...SENT, completeness: "complete" }).silent, undefined);
});

test("no answer has its reason", () => {
  const abstained = { ...ALWAYS, outcome: "abstained", abstention: "no_evidence" } as const;
  assert.deepEqual(answerOf(abstained).outcome, {
    kind: "abstained",
    reason: "no_evidence",
    conflicting: [],
  });
  const unavailable = { ...ALWAYS, outcome: "unavailable", unavailable: "model" } as const;
  assert.deepEqual(answerOf(unavailable).outcome, { kind: "unavailable", missing: "model" });
});

test("an answer that leaves out what counts is not shown as one", () => {
  const cases: readonly Partial<Answer>[] = [
    { claims: [] },
    { outcome: "abstained" },
    { outcome: "unavailable" },
    { remembered: [{ state: "stored" }] },
  ];
  for (const each of cases) {
    assert.throws(
      () => answerOf({ ...SENT, ...each }),
      (error: unknown) => error instanceof Trouble && error.text === "reload",
    );
  }
});

test("a source has one number, however often an answer names it", () => {
  const claims = [
    { text: "One.", citations: [BARE], status: "proposal" } as const,
    { text: "Two.", citations: [FULL, BARE, FULL], status: "proposal" } as const,
  ];
  const sources = sourcesOf(claims.map(claimOf));
  assert.deepEqual(
    sources.map(({ passage }) => passage),
    [BARE.passage, FULL.passage],
  );
});

test("only addresses of the web become links", () => {
  assert.ok(canBeOpened("https://files.example/contract", HOST));
  assert.ok(canBeOpened("HTTP://files.example", HOST));
  for (const address of ["javascript:alert(1)", " https://a", "file:///etc", "data:text/html,x"]) {
    assert.equal(canBeOpened(address, HOST), false, address);
  }
});

test("an address of others never becomes a link to the sign-in of this application", () => {
  for (const path of [
    "/sign-in",
    "/sign-in?connection=partners",
    "/sign-in/",
    "//sign-in",
    "/%73ign-in",
    "/messages/../sign-in",
    "\\sign-in",
  ]) {
    assert.equal(canBeOpened(`https://${HOST}${path}`, HOST), false, path);
  }
  assert.equal(canBeOpened(`https://somebody@${HOST.toUpperCase()}:443/sign-in`, HOST), false);
  assert.ok(canBeOpened(`https://${HOST}/messages`, HOST));
  assert.ok(canBeOpened(`https://${HOST}/sign-in-help`, HOST));
  assert.ok(canBeOpened("https://files.example/sign-in", HOST));
});
