// Tests what the application keeps of a session while answers come in another order than questions.

import assert from "node:assert/strict";
import { test, type TestContext } from "node:test";

import { Contract } from "@mycelvion/contract";

import contract from "../src/adapters/k01/generated/k01.web.v1.json" with { type: "json" };
import { K01Sessions } from "../src/adapters/k01/sessions.ts";
import { Trouble } from "../src/domain/trouble.ts";
import { problem } from "./stand-in/answers.ts";

const BASE = "http://localhost";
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

test("the application knows the connection that K01 names, and no other one", async (t) => {
  const { answers, sessions } = begin(t);
  const work = [sessions.current(), sessions.current()];
  answers.shift()?.(Response.json({ ...sessionWith(FIRST), connection: "partners" }));
  answers.shift()?.(answerWith(FIRST));
  const [named, unnamed] = await Promise.all(work);
  assert.equal(named?.connection, "partners");
  assert.ok(unnamed !== undefined && !("connection" in unnamed));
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

test("only a session whose time is over ends, and K01 says whether it is", async (t) => {
  const cases = [
    ["forbidden.signed_out", true],
    ["conflict.goes_on", false],
    ["forbidden.foreign_page", false],
  ] as const;
  for (const [code, isGone] of cases) {
    const { answers, asked, sessions } = begin(t);
    await enter(answers, sessions);
    const end = sessions.endIfOver();
    answers.shift()?.(refusalWith(code));
    assert.equal(await end, isGone, code);
    assert.deepEqual(asked.at(-1), ["DELETE", "/web/v1/session?only_if_over=true"]);
    t.mock.restoreAll();
  }
});

test("whatever else K01 says about the end does not confirm it", async (t) => {
  const { answers, sessions } = begin(t);
  await enter(answers, sessions);
  const end = sessions.endIfOver();
  answers.shift()?.(refusalWith("unavailable.provider"));
  await assert.rejects(end, Trouble);
});

/** What a test has of a K01 that answers when the test wants. */
interface Begun {
  /** Answers the questions that are open, in their order. */
  readonly answers: ((response: Response) => void)[];
  /** The method and the address of every request. */
  readonly asked: (readonly [string, string])[];
  readonly sessions: K01Sessions;
}

function begin(t: TestContext): Begun {
  const answers: Begun["answers"] = [];
  const asked: Begun["asked"][number][] = [];
  t.mock.method(globalThis, "fetch", ({ method, url }: Request) => {
    asked.push([method, url.replace(BASE, "")]);
    return new Promise<Response>((resolve) => {
      answers.push(resolve);
    });
  });
  return { answers, asked, sessions: new K01Sessions(BASE) };
}

/** Gets the session, and with it the proof for everything that changes something. */
async function enter(answers: Begun["answers"], sessions: K01Sessions): Promise<void> {
  const session = sessions.current();
  answers.shift()?.(answerWith(FIRST));
  await session;
}

/** Returns a refusal with an error of the catalogue. */
function refusalWith(code: string): Response {
  const body = problem(code);
  const headers = { "Content-Type": "application/problem+json" };
  return Response.json(body, { status: body.status, headers });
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
    halted: [],
    signed_in: "2026-12-31T10:00:00.000Z",
    unused_until: "2026-12-31T10:30:00.000Z",
    ends: "2026-12-31T18:00:00.000Z",
    now: "2026-12-31T10:00:00.000Z",
    csrf,
  };
}
