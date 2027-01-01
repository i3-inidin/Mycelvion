// Tests what the application makes of the halts that K01 sends.

import assert from "node:assert/strict";
import { test } from "node:test";

import { apiAt } from "../src/adapters/k01/api.ts";
import { haltOf, K01Halts } from "../src/adapters/k01/halts.ts";
import { haltedIn } from "../src/adapters/k01/sessions.ts";
import { clockOf } from "../src/adapters/k01/times.ts";
import { problem } from "./stand-in/answers.ts";
import { haltWith } from "./stand-in/brake.ts";

const NOW = "2026-12-31T08:00:00.000Z";
const LATER = "2026-12-31T08:10:00.000Z";

test("times of K01 become times of this device, whose clock can be wrong", () => {
  const clock = clockOf(NOW, 1_000);
  assert.deepEqual(clock(LATER), new Date(601_000));
});

test("a person learns how far a halt reaches, and since when if somebody knows it", () => {
  const since = NOW;
  const halted = [
    { scope: "area", area: "estonia", effect: "read_only", since },
    { scope: "unknown", effect: "stop" },
  ] as const;
  assert.deepEqual(haltedIn({ now: LATER, halted }, Date.parse(LATER)), [
    { scope: "area", area: "estonia", effect: "read_only", since: new Date(NOW) },
    { scope: "unknown", area: undefined, effect: "stop", since: undefined },
  ]);
});

test("everything that K01 says about a halt reaches the person", () => {
  const clock = clockOf(NOW, Date.parse(NOW));
  const sent = haltWith(1, {
    review_ref: "R-7",
    state: "observation",
    created: NOW,
    revision: 4,
    since: LATER,
    returned: { cause: "anomaly", dimension: "tool", subject: "mn-crm" },
    observation_until: LATER,
    release: {
      approvals: [{ author: "p-1", justification: "The cause is gone.", approved: NOW }],
      observation_minutes: 10,
    },
    follow_ups: [{ component: "k19", done: LATER }, { component: "k11" }],
  });
  const { id, target, authors } = sent;
  assert.deepEqual(haltOf(sent, clock), {
    id,
    revision: 4,
    scope: "agent",
    target,
    effect: "stop",
    reason: "incident",
    text: "It writes to customers.",
    review: "R-7",
    state: "observation",
    authors,
    created: new Date(NOW),
    since: new Date(LATER),
    returned: { cause: "anomaly", halt: undefined, dimension: "tool", subject: "mn-crm" },
    confirmUntil: undefined,
    observationUntil: new Date(LATER),
    ended: undefined,
    release: {
      approvals: [{ author: "p-1", justification: "The cause is gone.", time: new Date(NOW) }],
      until: undefined,
      minutes: 10,
    },
    followUps: [
      { component: "k19", done: new Date(LATER) },
      { component: "k11", done: undefined },
    ],
  });
});

test("a halt that waits says until when", () => {
  const clock = clockOf(NOW, Date.parse(NOW));
  const pending = haltOf(haltWith(1, { state: "pending", confirm_until: LATER }), clock);
  assert.deepEqual([pending.confirmUntil, pending.release], [new Date(LATER), undefined]);
  const over = haltOf(haltWith(1, { state: "lapsed", released: LATER }), clock);
  assert.deepEqual([over.ended, over.followUps], [new Date(LATER), []]);
});

test("a list that cannot go on because a halt is gone is no mistake of the person", async (t) => {
  const body = problem("invalid.not_found");
  const headers = { "Content-Type": "application/problem+json" };
  t.mock.method(globalThis, "fetch", () =>
    Promise.resolve(Response.json(body, { status: body.status, headers })),
  );
  const origin = { proof: () => ({}), area: () => "estonia" };
  const api = apiAt("http://localhost", origin, () => undefined);
  const halts = new K01Halts(api);
  assert.equal(await halts.list(haltWith(1).id), undefined);
  await assert.rejects(halts.list());
});
