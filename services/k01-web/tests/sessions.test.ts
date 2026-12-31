// Tests what the application keeps of a session while answers come in another order than questions.

import assert from "node:assert/strict";
import { test, type TestContext } from "node:test";

import { Contract } from "@mycelvion/contract";

import contract from "../src/adapters/k01/generated/k01.web.v1.json" with { type: "json" };
import { K01Sessions } from "../src/adapters/k01/sessions.ts";

const SIGN_OUT = Contract.load("k01.web.v1", contract).operation("signOut");
const FIRST = "first-".padEnd(43, "x");
const SECOND = "second-".padEnd(43, "x");

test("a late answer brings no proof back that the application has forgotten", async (t) => {
  const { answers, sessions } = begin(t);
  const early = sessions.current();
  answers.shift()?.(answerWith(FIRST));
  await early;
  assert.equal(proofOf(sessions), FIRST);
  const late = sessions.goOn();
  sessions.forget();
  answers.shift()?.(answerWith(FIRST));
  await late;
  assert.throws(() => proofOf(sessions), /signOut needs a session/);
  const next = sessions.current();
  answers.shift()?.(answerWith(SECOND));
  await next;
  assert.equal(proofOf(sessions), SECOND);
});

test("a page ends the session that it had, not the one of a late answer", async (t) => {
  const { answers, sessions } = begin(t);
  const early = sessions.current();
  answers.shift()?.(answerWith(FIRST));
  await early;
  const late = sessions.glance();
  sessions.hold();
  answers.shift()?.(Response.json({ session: sessionWith(SECOND), messages: { unseen: 0 } }));
  await late;
  assert.equal(proofOf(sessions), FIRST);
});

test("the proof is the one of the last question, whatever answer comes last", async (t) => {
  const { answers, sessions } = begin(t);
  const work = [sessions.current(), sessions.current()];
  const [first, second] = answers;
  second?.(answerWith(SECOND));
  await work[1];
  first?.(answerWith(FIRST));
  await work[0];
  assert.equal(proofOf(sessions), SECOND);
});

/** What a test has of a K01 that answers when the test wants. */
interface Begun {
  /** Answers the questions that are open, in their order. */
  readonly answers: ((response: Response) => void)[];
  readonly sessions: K01Sessions;
}

function begin(t: TestContext): Begun {
  const answers: Begun["answers"] = [];
  t.mock.method(
    globalThis,
    "fetch",
    () =>
      new Promise<Response>((resolve) => {
        answers.push(resolve);
      }),
  );
  return { answers, sessions: new K01Sessions("http://localhost") };
}

function proofOf(sessions: K01Sessions): string | undefined {
  return sessions.proof(SIGN_OUT)["Mycelvion-CSRF"];
}

function answerWith(csrf: string): Response {
  return Response.json(sessionWith(csrf));
}

function sessionWith(csrf: string): object {
  return {
    person: `p-${"0".repeat(26)}`,
    area: "estonia",
    areas: ["estonia"],
    signed_in: "2026-12-31T10:00:00.000Z",
    unused_until: "2026-12-31T10:30:00.000Z",
    ends: "2026-12-31T18:00:00.000Z",
    now: "2026-12-31T10:00:00.000Z",
    csrf,
  };
}
