// Tests what a person learns about halts, also when something does not work.

import assert from "node:assert/strict";
import { test, type TestContext } from "node:test";
import { setImmediate } from "node:timers/promises";

import { HaltBook } from "../src/domain/halts/book.ts";
import {
  canConfirm,
  canRelease,
  groupOf,
  type Halt,
  hasSpoken,
  type Rights,
} from "../src/domain/halts/halt.ts";
import type { Halts, Ordered, Page } from "../src/domain/halts/halts.ts";
import type { Order } from "../src/domain/halts/order.ts";
import { consentOf } from "../src/domain/halts/release.ts";
import type { TroubleText } from "../src/domain/trouble.ts";
import { troubleOf } from "./stand-in/sessions.ts";

const ME = "p-1";
const OTHER = "p-2";
const RIGHTS: Rights = { isDecided: true, order: ["installation"], release: ["installation"] };
const CONSENT = { justification: "The cause is gone.", minutes: undefined };
const TEN_MINUTES = 600_000;
const RETURN = { cause: "halt", halt: "2", dimension: undefined, subject: undefined } as const;
const ORDER: Order = {
  scope: "installation",
  target: undefined,
  effect: "stop",
  reason: "incident",
  text: undefined,
  review: undefined,
};

/** A K01 with the halts that a test wants. It gives two at once. */
class FakeHalts implements Halts {
  readonly calls: string[] = [];
  /** The keys of all orders. */
  readonly keys: string[] = [];
  /** Calls that fail, by their name. */
  readonly failing = new Map<string, TroubleText>();
  /** What happens when somebody confirms a halt or agrees to its end, also if the call fails. */
  change: ((halt: Halt) => Halt) | undefined;
  halts: Halt[];
  /** How many times the halt is gone after which the list is to go on. */
  gone = 0;
  /** How many times the book has told that something has changed. */
  changes = 0;
  /** What the person learns when K01 refuses something. */
  refusal: TroubleText = "not_allowed";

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

  read(halt: string): Promise<Halt> {
    return this.#answer("read", () => this.#find(halt));
  }

  order({ scope, effect }: Order, key: string): Promise<Ordered> {
    this.keys.push(key);
    const halt = haltWith("new", { scope, effect, authors: [ME] });
    return this.#answer("order", () => ({ halt, check: "found" }));
  }

  confirm({ id, revision }: Halt): Promise<Halt> {
    this.#go(id);
    return this.#answer(`confirm ${id} ${String(revision)}`, () => this.#find(id));
  }

  release({ id, revision }: Halt): Promise<Halt> {
    this.#go(id);
    return this.#answer(`release ${id} ${String(revision)}`, () => this.#find(id));
  }

  #go(id: string): void {
    const { change } = this;
    if (change !== undefined) {
      this.halts = this.halts.map((each) => (each.id === id ? change(each) : each));
    }
  }

  #find(id: string): Halt {
    const halt = this.halts.find((each) => each.id === id);
    assert.ok(halt);
    return halt;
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
  assert.deepEqual([found.isComplete, missed, isLooking], [true, undefined, false]);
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
  assert.ok(canRelease(haltWith("1"), { person: ME, rights }));
});

test("a consent counts although its answer was lost", async () => {
  const { book, k01 } = bookWith([haltWith("1")]);
  await book.look();
  k01.failing.set("release 1 1", "no_connection");
  k01.change = (halt) => ({ ...halt, state: "observation", release: releaseBy(ME) });
  await book.release(haltWith("1"), CONSENT);
  const { failure, found, open, success } = book.state.now();
  assert.deepEqual([failure, open], [undefined, undefined]);
  assert.equal(success?.halt.state, "observation");
  assert.equal(found?.halts[0]?.state, "observation");
});

test("the page says whether something is uncertain or has not happened", async () => {
  const { book, k01 } = bookWith([haltWith("1")]);
  await book.look();
  k01.failing.set("release 1 1", "no_connection");
  await book.release(haltWith("1"), CONSENT);
  assert.equal(book.state.now().failure?.known, "not_done");
  k01.failing.set("read", "no_connection");
  await book.release(haltWith("1"), CONSENT);
  assert.equal(book.state.now().failure?.known, "nothing");
  k01.failing.set("release 1 1", "undecided");
  k01.calls.length = 0;
  await book.release(haltWith("1"), CONSENT);
  assert.equal(book.state.now().failure?.known, "not_done");
  assert.deepEqual(k01.calls, ["release 1 1"]);
  await book.look();
  assert.equal(book.state.now().failure, undefined);
});

test("a consent is for the halt on the page, and a newer one is only shown", async () => {
  const { book, k01 } = bookWith([haltWith("1")]);
  await book.look();
  const back: Halt = haltWith("1", { revision: 3, returned: RETURN });
  k01.halts = [back];
  k01.calls.length = 0;
  k01.failing.set("release 1 1", "halt_changed");
  await book.release(haltWith("1"), CONSENT);
  assert.deepEqual(k01.calls, ["release 1 1", "read"]);
  const { failure, found } = book.state.now();
  assert.equal(failure?.known, "not_done");
  assert.deepEqual(found?.halts, [back]);
  await book.release(back, CONSENT);
  assert.equal(k01.calls.at(-1), "release 1 3");
});

test("nobody knows what has become of a consent when the halt has come back", async () => {
  const { book, k01 } = bookWith([haltWith("1")]);
  await book.look();
  k01.halts = [haltWith("1", { revision: 3, returned: RETURN })];
  k01.failing.set("release 1 1", "no_connection");
  await book.release(haltWith("1"), CONSENT);
  assert.equal(book.state.now().failure?.known, "changed_since");
});

test("what somebody else has done is not taken for the person's own", async () => {
  const { book, k01 } = bookWith([pending("1", OTHER)]);
  await book.look();
  k01.failing.set("confirm 1 1", "halt_changed");
  k01.change = (halt) => ({ ...halt, state: "active", authors: [OTHER, "p-3"] });
  await book.confirm(pending("1", OTHER));
  const { failure, found, success } = book.state.now();
  assert.deepEqual([failure?.trouble.text, success], ["halt_changed", undefined]);
  assert.equal(found?.halts[0]?.state, "active");
});

test("a look does not take back what the person has done meanwhile", async () => {
  const { book, k01 } = bookWith([pending("1", OTHER)]);
  await book.look();
  const looking = book.look();
  const seen = pending("1", OTHER);
  k01.change = (halt) => ({ ...halt, state: "active", authors: [OTHER, ME] });
  await Promise.all([looking, book.confirm(seen), book.confirm(seen)]);
  assert.equal(book.state.now().found?.halts[0]?.state, "active");
  assert.equal(k01.calls.filter((call) => call === "confirm 1 1").length, 1);
  assert.equal(book.state.now().isLooking, false);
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

test("the same order goes out again with the same key until it has an answer", async () => {
  const { book, k01 } = bookWith([haltWith("1")]);
  await book.look();
  const { ordering } = book;
  k01.failing.set("order", "no_connection");
  await ordering.send(ORDER);
  assert.deepEqual(stateOf(book), ["failed", true]);
  k01.failing.set("order", "undecided");
  await ordering.send({ ...ORDER });
  // The refusal of the repeat says nothing about the first one, which can have arrived.
  assert.deepEqual(stateOf(book), ["failed", true]);
  await ordering.send({ ...ORDER, effect: "read_only" });
  assert.deepEqual(stateOf(book), ["failed", false]);
  k01.failing.clear();
  await ordering.send({ ...ORDER, effect: "read_only" });
  assert.deepEqual(stateOf(book), ["done", undefined]);
  await ordering.send({ ...ORDER, effect: "read_only" });
  const [first, second, third, fourth, fifth] = k01.keys;
  assert.equal(first, second);
  assert.equal(third, fourth);
  assert.equal(new Set([first, third, fifth]).size, 3);
  assert.deepEqual(
    book.state.now().found?.halts.map(({ id }) => id),
    ["new", "1"],
  );
  ordering.forget();
  assert.deepEqual(stateOf(book), ["none", undefined]);
  assert.equal(k01.changes, 2);
});

test("whoever is in another area by now learns that, and not that they have no right", async () => {
  const { book, k01 } = bookWith([haltWith("1")]);
  await book.look();
  k01.refusal = "other_area";
  k01.failing.set("order", "not_allowed").set("release 1 1", "not_allowed");
  await book.ordering.send(ORDER);
  const order = book.ordering.state.now();
  assert.ok(order.kind === "failed" && !order.isUncertain);
  assert.equal(order.trouble.text, "other_area");
  await book.release(haltWith("1"), CONSENT);
  assert.equal(book.state.now().failure?.trouble.text, "other_area");
});

test("a halt can be ordered when nobody can say what is halted", async () => {
  const { book, k01 } = bookWith([]);
  k01.failing.set("rights", "halts_unknown").set("list", "halts_unknown");
  await book.look();
  await Promise.all([book.ordering.send(ORDER), book.ordering.send(ORDER)]);
  assert.equal(k01.keys.length, 1);
  const { found, missed } = book.state.now();
  assert.deepEqual([found?.halts.length, found?.isComplete], [1, false]);
  assert.equal(missed?.text, "halts_unknown");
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

test("a halt offers only what can help", () => {
  const actor = { person: ME, rights: RIGHTS };
  assert.ok(canConfirm(pending("1", OTHER), actor));
  assert.ok(!canConfirm(pending("1", ME), actor));
  assert.ok(!canConfirm(pending("1", OTHER), { ...actor, rights: { ...RIGHTS, order: ["area"] } }));
  const active = haltWith("1");
  assert.ok(canRelease(active, actor));
  assert.ok(!canRelease({ ...active, scope: "area" }, actor));
  assert.ok(!canRelease({ ...active, scope: "system" }, { person: ME, rights: undefined }));
  assert.ok(!canRelease({ ...active, state: "observation" }, actor));
  const agreed = haltWith("1", { release: { ...releaseBy(ME), until: new Date() } });
  assert.ok(hasSpoken(agreed, ME) && !canRelease(agreed, actor));
  assert.ok(canRelease(agreed, { ...actor, person: OTHER }));
});

test("what waits for a second person comes before everything else", () => {
  const until = new Date();
  assert.equal(groupOf(pending("1", ME)), "waiting");
  assert.equal(groupOf(haltWith("1", { release: { ...releaseBy(ME), until } })), "waiting");
  assert.equal(groupOf(haltWith("1")), "in_force");
  assert.equal(groupOf(haltWith("1", { state: "observation" })), "observation");
  assert.equal(groupOf(haltWith("1", { state: "lapsed" })), "over");
});

test("a consent needs a justification and a time that can be", () => {
  const why = "The cause is gone.";
  assert.deepEqual(consentOf(` ${why}\n`, " "), {
    consent: { justification: why, minutes: undefined },
  });
  assert.deepEqual(consentOf(why, " 60 "), { consent: { justification: why, minutes: 60 } });
  assert.deepEqual(consentOf("too short", "0"), {
    faults: { justification: "too_short", minutes: "no_minutes" },
  });
  assert.deepEqual(consentOf("x".repeat(1001), ""), { faults: { justification: "too_long" } });
  for (const minutes of ["1441", "1.5", "-1", "soon"]) {
    assert.deepEqual(consentOf(why, minutes), { faults: { minutes: "no_minutes" } });
  }
});

/** Returns how it stands with the order of a person, and whether nobody knows it. */
function stateOf({ ordering }: HaltBook): [string, boolean | undefined] {
  const state = ordering.state.now();
  return [state.kind, state.kind === "failed" ? state.isUncertain : undefined];
}

/** Returns the book of a person over a K01 with some halts. */
function bookWith(halts: Halt[]): { readonly book: HaltBook; readonly k01: FakeHalts } {
  const k01 = new FakeHalts(halts);
  const book = new HaltBook(k01, ME, {
    changed: () => {
      k01.changes += 1;
    },
    explain: (trouble) =>
      Promise.resolve(trouble.text === "not_allowed" ? troubleOf(k01.refusal) : trouble),
  });
  return { book, k01 };
}

/** Returns a halt of the installation that is in force. */
function haltWith(id: string, changes: Partial<Halt> = {}): Halt {
  return {
    id,
    revision: 1,
    scope: "installation",
    target: undefined,
    effect: "stop",
    reason: "incident",
    text: undefined,
    review: undefined,
    state: "active",
    authors: [OTHER],
    created: new Date(0),
    since: undefined,
    returned: undefined,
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
