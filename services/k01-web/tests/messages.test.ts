// Tests what the application makes of the messages that K01 sends.

import assert from "node:assert/strict";
import { test } from "node:test";

import type { Message as Sent } from "../src/adapters/k01/generated/k01.api.v1.ts";
import { messageOf } from "../src/adapters/k01/post.ts";
import type { Content } from "../src/domain/messages/message.ts";

const ABOUT = "019b7000-0000-7000-8000-000000000031";
/** What every message has. */
const ALWAYS = {
  id: "019b7000-0000-7000-8000-000000000030",
  time: "2026-12-30T08:00:00.000Z",
  seen: false,
} as const;
const TEXT = { subject: "New rules", text: "They hold from Monday.", language: "en" };

test("everything that K01 says about a message reaches the person", () => {
  const sent: Sent = { ...ALWAYS, ...TEXT, kind: "message", area: "estonia", workflow: "news" };
  assert.deepEqual(messageOf({ ...sent, link: "https://intranet.example/rules", about: ABOUT }), {
    id: ALWAYS.id,
    time: new Date(ALWAYS.time),
    area: "estonia",
    workflow: "news",
    isSeen: false,
    content: {
      kind: "message",
      ...TEXT,
      address: "https://intranet.example/rules",
      hasTask: true,
    },
  });
  const { area, workflow, isSeen } = messageOf({ ...ALWAYS, ...TEXT, kind: "message", seen: true });
  assert.deepEqual([area, workflow, isSeen], [undefined, undefined, true]);
});

test("every kind of message says what it is about", () => {
  const cases: readonly (readonly [Partial<Sent> & Pick<Sent, "kind">, Content])[] = [
    [
      { ...TEXT, kind: "message" },
      { kind: "message", ...TEXT, address: undefined, hasTask: false },
    ],
    [
      { kind: "task", title: "Check the invoice", about: ABOUT },
      { kind: "task", title: "Check the invoice" },
    ],
    [
      { kind: "incident", severity: "high", about: ABOUT },
      { kind: "incident", severity: "high", incident: ABOUT },
    ],
    [
      { kind: "data_request", outcome: "rejected", about: ABOUT },
      { kind: "data_request", outcome: "rejected", request: ABOUT },
    ],
  ];
  for (const [sent, content] of cases) {
    assert.deepEqual(messageOf({ ...ALWAYS, ...sent }).content, content);
  }
});

test("a message of which a part is missing does not pass for a whole one", () => {
  const cases: readonly (Partial<Sent> & Pick<Sent, "kind">)[] = [
    { kind: "message" },
    { kind: "message", subject: "New rules", language: "en" },
    { kind: "message", text: "They hold from Monday.", language: "en" },
    { kind: "task", about: ABOUT },
    { kind: "incident", about: ABOUT },
    { kind: "data_request", about: ABOUT },
  ];
  for (const sent of cases) {
    const { content } = messageOf({ ...ALWAYS, ...sent });
    assert.deepEqual(content, { kind: "incomplete", about: sent.kind });
  }
});
