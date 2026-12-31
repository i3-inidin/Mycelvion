// Tests what a person learns about halts, also when something does not work.

import assert from "node:assert/strict";
import { test, type TestContext } from "node:test";
import { setImmediate } from "node:timers/promises";

import { HaltBook } from "../src/domain/halts/book.ts";
import { groupOf, type Halt, type Rights } from "../src/domain/halts/halt.ts";
import type { Halts, Page } from "../src/domain/halts/halts.ts";
import type { TroubleText } from "../src/domain/trouble.ts";
import { troubleOf } from "./stand-in/sessions.ts";

const ME = "p-1";
const OTHER = "p-2";
const RIGHTS: Rights = { isDecided: true, order: ["installation"], release: ["installation"] };
const TEN_MINUTES = 600_000;

/** A K01 with the halts that a test wants. It gives two at once. */
class FakeHalts implements Halts {
  readonly calls: string[] = [];
  /** Calls that fail, by their name. */
  readonly failing = new Map<string, TroubleText>();
  halts: Halt[];
  /** How many times the halt is gone after which the list is to go on. */
  gone = 0;

  constructor(halts: Halt[]) {
    this.halts = halts;
  }

  rights(): Promise<Rights> {
    return this.#answer("rights", () => RIGHTS);
  }

  list(before?: string): Promise<Page | undefined> {
    if (before !== undefined && this.gone > 0) {
      this.gone -= 1;
      return this.#answer("gone", () => undefined);
    }
    const start = this.halts.findIndex(({ id }) => id === before) + 1;
    return this.#answer(before === undefined ? "list" : `list after ${before}`, () => ({
      halts: this.halts.slice(start, start + 2),
      isLast: start + 2 >= this.halts.length,
    }));
  }

  #answer<T>(call: string, answer: () => T): Promise<T> {
    this.calls.push(call);
    const text = this.failing.get(call);
    return text === undefined ? Promise.resolve(answer()) : Promise.reject(troubleOf(text));
  }
}

test("a look finds every halt, however many pages it takes", async () => {
  const { book, k01 } = bookWith([1, 2, 3, 4, 5].map((each) => haltWith(String(each))));
  await book.look();
  const { found, rights, missed, isLooking } = book.state.now();
  assert.deepEqual(
    found?.halts.map(({ id }) => id),
    ["1", "2", "3", "4", "5"],
  );
  assert.deepEqual([found?.isComplete, missed, isLooking], [true, undefined, false]);
  assert.equal(rights, RIGHTS);
  assert.deepEqual(k01.calls, ["rights", "list", "list after 2", "list after 4"]);
});

test("whoever may see no halts learns that, and not that there are none", async () => {
  const { book, k01 } = bookWith([haltWith("1")]);
  await book.look();
  k01.failing.set("rights", "not_allowed");
  await book.look();
  const { found, missed } = book.state.now();
  assert.equal(found, undefined);
  assert.equal(missed?.text, "not_allowed");
});

test("when nobody knows what is halted, the halts from before stay with their age", async () => {
  const { book, k01 } = bookWith([haltWith("1")]);
  await book.look();
  const before = book.state.now().found;
  k01.halts = [];
  k01.failing.set("list", "halts_unknown");
  await book.look();
  assert.equal(book.state.now().found, before);
  assert.equal(book.state.now().missed?.text, "halts_unknown");
  k01.failing.clear();
  await book.look();
  assert.deepEqual(book.state.now().found?.halts, []);
  assert.equal(book.state.now().missed, undefined);
});

test("a list of which a part is missing is not a complete one", async () => {
  const { book, k01 } = bookWith(["1", "2", "3"].map((each) => haltWith(each)));
  k01.failing.set("list after 2", "no_connection");
  await book.look();
  const { found, missed } = book.state.now();
  assert.deepEqual([found?.halts.length, found?.isComplete], [2, false]);
  assert.equal(missed?.text, "no_connection");
});

test("the list begins anew when the halt is gone after which it was to go on", async () => {
  const { book, k01 } = bookWith(["1", "2", "3"].map((each) => haltWith(each)));
  k01.gone = 1;
  await book.look();
  assert.deepEqual([book.state.now().found?.halts.length, book.state.now().missed], [3, undefined]);
  assert.deepEqual(k01.calls, ["rights", "list", "gone", "list", "list after 2"]);
  k01.gone = 2;
  await book.look();
  const { found, missed } = book.state.now();
  assert.deepEqual([found?.halts.length, found?.isComplete], [2, false]);
  assert.equal(missed?.text, "try_again_later");
});

test("without an answer about the rights the page still shows the halts", async () => {
  const { book, k01 } = bookWith([haltWith("1")]);
  k01.failing.set("rights", "try_again_later");
  await book.look();
  const { found, rights, missed } = book.state.now();
  assert.deepEqual([found?.halts.length, rights, missed], [1, undefined, undefined]);
});

test("the page looks again by itself only when the time for a second person is over", async (t) => {
  t.mock.timers.enable({ apis: ["setTimeout", "Date"], now: 0 });
  const waiting = { ...releaseBy(OTHER), until: new Date(TEN_MINUTES) };
  const { book, k01 } = bookWith([haltWith("1", { release: waiting })]);
  book.open();
  await setImmediate();
  k01.halts = [haltWith("1")];
  k01.calls.length = 0;
  await pass(t, TEN_MINUTES);
  assert.deepEqual(k01.calls, []);
  await pass(t, 2_000);
  assert.deepEqual(k01.calls, ["rights", "list"]);
  assert.deepEqual(book.state.now().lapsed, ["1"]);
  await pass(t, TEN_MINUTES);
  assert.equal(k01.calls.length, 2);
});

test("a page that nobody sees does not look", async (t) => {
  t.mock.timers.enable({ apis: ["setTimeout", "Date"], now: 0 });
  const { book, k01 } = bookWith([pending("1", OTHER)]);
  book.open();
  await setImmediate();
  book.close();
  k01.calls.length = 0;
  await pass(t, 2 * TEN_MINUTES);
  assert.deepEqual(k01.calls, []);
});

test("what waits for a second person comes before everything else", () => {
  const until = new Date();
  assert.equal(groupOf(pending("1", ME)), "waiting");
  assert.equal(groupOf(haltWith("1", { release: { ...releaseBy(ME), until } })), "waiting");
  assert.equal(groupOf(haltWith("1")), "in_force");
  assert.equal(groupOf(haltWith("1", { state: "observation" })), "observation");
  assert.equal(groupOf(haltWith("1", { state: "lapsed" })), "over");
});

/** Returns the book of a person over a K01 with some halts. */
function bookWith(halts: Halt[]): { readonly book: HaltBook; readonly k01: FakeHalts } {
  const k01 = new FakeHalts(halts);
  return { book: new HaltBook(k01, ME), k01 };
}

/** Returns a halt of the installation that is in force. */
function haltWith(id: string, changes: Partial<Halt> = {}): Halt {
  return {
    id,
    scope: "installation",
    target: undefined,
    effect: "stop",
    reason: "incident",
    text: undefined,
    review: undefined,
    state: "active",
    authors: [OTHER],
    created: new Date(0),
    confirmUntil: undefined,
    observationUntil: undefined,
    ended: undefined,
    release: undefined,
    followUps: [],
    ...changes,
  };
}

/** Returns a halt that waits for a second person. */
function pending(id: string, author: string): Halt {
  const confirmUntil = new Date(TEN_MINUTES);
  return haltWith(id, { state: "pending", authors: [author], confirmUntil });
}

/** Returns the end of a halt to which one person has agreed. */
function releaseBy(author: string): NonNullable<Halt["release"]> {
  const approvals = [{ author, justification: "The cause is gone.", time: new Date(0) }];
  return { approvals, until: undefined, minutes: 60 };
}

/** Lets time pass, and every answer come. */
async function pass(t: TestContext, milliseconds: number): Promise<void> {
  t.mock.timers.tick(milliseconds);
  for (let turn = 0; turn < 5; turn += 1) {
    await setImmediate();
  }
}
