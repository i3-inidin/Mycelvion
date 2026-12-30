// Tests how problems are read from answers and events, and that nothing else passes for one.

import assert from "node:assert/strict";
import { test } from "node:test";

import { Catalogue, decodeProblem, NotAProblem, readProblem } from "../src/index.ts";

const SENT = Catalogue.shared("k05").create("unavailable.overloaded", { cause: "1000 waiting" });

test("a problem comes back as it was sent, without its cause", async () => {
  const received = await readProblem(answer(JSON.stringify(SENT), { "Retry-After": "2" }));
  assert.deepEqual(received.body, SENT.body);
  assert.equal(received.retryAfter, 2000);
  assert.equal(received.cause, undefined);
  assert.ok(received.hasReason("unavailable.overloaded"));
  assert.ok(!received.hasReason("overloaded"));
});

test("a field that is newer than this library does no harm", () => {
  const received = decodeProblem(JSON.stringify({ ...SENT.body, colour: "red" }));
  assert.equal(received.body.code, "k05.unavailable.overloaded");
  assert.deepEqual(received.first(), { code: "k05.unavailable.overloaded" });
});

test("an answer that is no problem is an error of its own", async () => {
  const answers = {
    "another media type": answer(JSON.stringify(SENT), { "Content-Type": "application/json" }),
    "no media type": { status: 429, headers: new Headers(), text: () => Promise.resolve("") },
    "no JSON": answer("<html>Bad gateway</html>"),
    "another status": answer(JSON.stringify({ ...SENT.body, status: 200 })),
    "no object": answer("null"),
  };
  for (const [name, each] of Object.entries(answers)) {
    await assert.rejects(readProblem(each), NotAProblem, name);
  }
});

test("a field that does not follow the contract is named", () => {
  const faults = {
    code: "panic",
    title: 7,
    status: "429",
    retryable: undefined,
    class: "unknown",
    detail: null,
    evidence: { sequence: -1, hash: "sha256:00" },
    origin: { code: "k13.halted.log", evidence: { sequence: 1, hash: "md5:00" } },
    hops: [{ component: "k13", operation: "writeEntry" }],
  };
  for (const [field, value] of Object.entries(faults)) {
    const message = JSON.stringify({ ...SENT.body, [field]: value });
    assert.throws(() => decodeProblem(message), new RegExp(`field ${field} `), field);
  }
});

/** Returns an answer with the status of SENT. */
function answer(body: string, headers: Record<string, string> = {}): Response {
  return new Response(body, {
    status: SENT.body.status,
    headers: { "Content-Type": "application/problem+json; charset=utf-8", ...headers },
  });
}
