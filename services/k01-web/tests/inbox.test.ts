// Tests what a person can do with their messages, and what stays when something does not work.

import assert from "node:assert/strict";
import { test } from "node:test";

import {
  type CountState,
  Inbox,
  type InboxState,
  type Part,
  type Post,
} from "../src/domain/messages/inbox.ts";
import { canBeSeen, type Content, type Message } from "../src/domain/messages/message.ts";
import { Trouble } from "../src/domain/trouble.ts";

type Failure = NonNullable<Extract<InboxState, { readonly kind: "there" }>["failed"]>;

const TROUBLE = new Trouble("paused", "run-1", new Error("refused"));

/** A K01 that has as many messages as a test wants, and gives two at once. */
class FakePost implements Post {
  readonly calls: string[] = [];
  /** How many calls work before one does not. */
  works = Number.POSITIVE_INFINITY;
  messages: readonly Message[];

  constructor(messages: readonly Message[]) {
    this.messages = messages;
  }

  read(before?: string): Promise<Part> {
    const start = this.messages.findIndex(({ id }) => id === before) + 1;
    return this.#answer(`read ${before ?? "the newest"}`, {
      messages: this.messages.slice(start, start + 2),
      unseen: this.messages.filter(({ isSeen }) => !isSeen).length,
      elsewhere: [],
      isLast: start + 2 >= this.messages.length,
    });
  }

  noteSeen(messages: readonly string[]): Promise<void> {
    return this.#answer(`${String(messages.length)} seen`, undefined);
  }

  #answer<T>(call: string, answer: T): Promise<T> {
    this.calls.push(call);
    this.works -= 1;
    return this.works < 0 ? Promise.reject(TROUBLE) : Promise.resolve(answer);
  }
}

test("messages that could not be read are something else than none at all", async () => {
  const post = new FakePost([]);
  const inbox = new Inbox(post);
  assert.deepEqual(inbox.state.now(), { kind: "looking" });
  post.works = 0;
  await inbox.look();
  assert.deepEqual(inbox.state.now(), { kind: "failed", trouble: TROUBLE });
  post.works = 1;
  await inbox.look();
  assert.deepEqual(partOf(inbox).messages, []);
  post.works = 0;
  await inbox.look();
  assert.deepEqual(inbox.state.now(), { kind: "failed", trouble: TROUBLE });
});

test("older messages come after the others, and a failure takes none away", async () => {
  const post = new FakePost([1, 2, 3].map((each) => message(each)));
  const inbox = new Inbox(post);
  await inbox.look();
  assert.deepEqual([idsOf(inbox), partOf(inbox).isLast], [["1", "2"], false]);
  post.works = 0;
  await inbox.lookFurther();
  assert.deepEqual(failureOf(inbox), { wish: { kind: "older" }, trouble: TROUBLE });
  assert.deepEqual(idsOf(inbox), ["1", "2"]);
  post.works = 1;
  await inbox.lookFurther();
  assert.equal(failureOf(inbox), undefined);
  assert.deepEqual([idsOf(inbox), partOf(inbox).isLast], [["1", "2", "3"], true]);
  assert.deepEqual(post.calls, ["read the newest", "read 2", "read 2"]);
});

test("a message is seen only when K01 has noted it", async () => {
  const post = new FakePost([message(1), message(2)]);
  const inbox = new Inbox(post);
  await inbox.look();
  post.works = 0;
  await inbox.see([message(1)]);
  assert.deepEqual(failureOf(inbox), {
    wish: { kind: "seen", messages: ["1"] },
    trouble: TROUBLE,
  });
  assert.deepEqual([seenOf(inbox), partOf(inbox).unseen], [[], 2]);
  post.works = 1;
  const work = inbox.see([message(1)]);
  assert.deepEqual([seenOf(inbox), partOf(inbox).unseen], [[], 2]);
  await work;
  assert.deepEqual([seenOf(inbox), partOf(inbox).unseen], [["1"], 1]);
  assert.equal(failureOf(inbox), undefined);
});

test("nobody can have seen a message of which a part is missing", async () => {
  const broken = message(1, { kind: "incomplete", about: "task" });
  assert.equal(canBeSeen(broken), false);
  assert.equal(canBeSeen({ ...message(2), isSeen: true }), false);
  const post = new FakePost([broken]);
  const inbox = new Inbox(post);
  await inbox.look();
  await inbox.see([broken]);
  assert.deepEqual(post.calls, ["read the newest"]);
  assert.equal(partOf(inbox).unseen, 1);
});

test("of many messages, those are seen that K01 has noted before a failure", async () => {
  const many = Array.from({ length: 450 }, (_, index) => message(index));
  const post = new FakePost(many);
  post.read = () => Promise.resolve({ messages: many, unseen: 450, elsewhere: [], isLast: true });
  const inbox = new Inbox(post);
  await inbox.look();
  post.works = 2;
  await inbox.see(many);
  assert.deepEqual(post.calls, ["200 seen", "200 seen", "50 seen"]);
  assert.deepEqual([seenOf(inbox).length, partOf(inbox).unseen], [400, 50]);
  assert.equal(failureOf(inbox)?.trouble, TROUBLE);
});

test("one thing is done after the other", async () => {
  const post = new FakePost([message(1), message(2), message(3)]);
  const inbox = new Inbox(post);
  await Promise.all([inbox.look(), inbox.look(), inbox.lookFurther()]);
  assert.deepEqual(post.calls, ["read the newest"]);
  await Promise.all([inbox.see([message(1)]), inbox.look()]);
  assert.deepEqual(post.calls, ["read the newest", "1 seen"]);
  assert.deepEqual(seenOf(inbox), ["1"]);
});

test("a look in between changes the number and no message", async () => {
  const post = new FakePost([message(1)]);
  const inbox = new Inbox(post);
  inbox.hear(undefined, new Date());
  assert.deepEqual(inbox.count.now(), { kind: "failed" });
  await inbox.look();
  const known = countOf(inbox);
  assert.deepEqual([known.count, known.isOld], [{ unseen: 1, elsewhere: [] }, false]);
  const later = new Date(known.asOf.getTime() + 60_000);
  const count = { unseen: 3, elsewhere: [{ area: "latvia", unseen: 1 }] };
  inbox.hear(count, later);
  assert.deepEqual(inbox.count.now(), { kind: "there", count, asOf: later, isOld: false });
  assert.deepEqual([idsOf(inbox), partOf(inbox).unseen], [["1"], 1]);
  await inbox.lookFurther();
  assert.equal(partOf(inbox).unseen, 1);
});

test("a count that nobody could renew keeps its age", async () => {
  const post = new FakePost([message(1), message(2)]);
  const inbox = new Inbox(post);
  await inbox.look();
  const { asOf, count } = countOf(inbox);
  inbox.hear(undefined, new Date(asOf.getTime() + 60_000));
  assert.deepEqual(inbox.count.now(), { kind: "there", count, asOf, isOld: true });
  post.works = 0;
  await inbox.look();
  assert.deepEqual(inbox.count.now(), { kind: "there", count, asOf, isOld: true });
  post.works = 1;
  await inbox.look();
  assert.equal(countOf(inbox).isOld, false);
});

test("what the person has just seen is not new again because of an earlier look", async () => {
  const inbox = new Inbox(new FakePost([message(1), message(2)]));
  await inbox.look();
  const asked = new Date(Date.now() - 1);
  await inbox.see([message(1)]);
  inbox.hear({ unseen: 2, elsewhere: [] }, asked);
  assert.equal(countOf(inbox).count.unseen, 1);
});

test("messages that a look has counted as seen already are not taken off twice", async (t) => {
  t.mock.timers.enable({ apis: ["Date"] });
  const post = new FakePost([message(1), message(2), message(3)]);
  const inbox = new Inbox(post);
  await inbox.look();
  t.mock.timers.tick(1);
  const work = inbox.see([message(1)]);
  t.mock.timers.tick(1);
  // K01 has noted the message, and this answer comes before the one that says so.
  inbox.hear({ unseen: 2, elsewhere: [] }, new Date());
  await work;
  assert.equal(countOf(inbox).count.unseen, 2);
});

test("a fault of the program is none of the texts for people", async () => {
  const fault = new TypeError("no such thing");
  const post = new FakePost([]);
  post.read = () => Promise.reject(fault);
  await assert.rejects(new Inbox(post).look(), fault);
});

function message(
  number: number,
  content: Content = { kind: "task", title: "Check the invoice" },
): Message {
  const time = new Date(0);
  return { id: String(number), time, area: undefined, workflow: undefined, isSeen: false, content };
}

function partOf(inbox: Inbox): Part {
  const state = inbox.state.now();
  assert.ok(state.kind === "there");
  return state.part;
}

function countOf(inbox: Inbox): Extract<CountState, { readonly kind: "there" }> {
  const state = inbox.count.now();
  assert.ok(state.kind === "there");
  return state;
}

function failureOf(inbox: Inbox): Failure | undefined {
  const state = inbox.state.now();
  assert.ok(state.kind === "there");
  return state.failed;
}

function idsOf(inbox: Inbox): readonly string[] {
  return partOf(inbox).messages.map(({ id }) => id);
}

function seenOf(inbox: Inbox): readonly string[] {
  return partOf(inbox)
    .messages.filter(({ isSeen }) => isSeen)
    .map(({ id }) => id);
}
