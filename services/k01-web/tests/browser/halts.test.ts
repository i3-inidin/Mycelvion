// What a person sees of the halts, and how they confirm and end them.

import assert from "node:assert/strict";
import { test, type TestContext } from "node:test";

import type { Locator, Page } from "playwright-core";

import { haltWith, inTime } from "../stand-in/brake.ts";
import type { K01 } from "../stand-in/k01.ts";
import { assertAccessible } from "./accessibility.ts";
import { alert, focusOn, heading } from "./sight.ts";
import { type Visit, visitSignedIn, type Wishes } from "./visit.ts";

const MINUTE = 60_000;
const ME = `p-${"0".repeat(26)}`;
const OTHER = `p-${"2".repeat(26)}`;
const AGENT = `The agent a-${"1".repeat(26)}`;
const ALL = "The whole installation";
const WHY = "The mail server is clean again.";

test("a person sees every halt with its state, its reason and who is behind it", async (t) => {
  const { page } = await open(t, (k01) => {
    k01.brake.halts = [
      haltWith(1, { scope: "system", reason: { code: "evidence_missing" }, authors: ["s-k14"] }),
      haltWith(2, { follow_ups: [{ component: "k19" }] }),
      haltWith(3, { scope: "area", target: "estonia", state: "observation", authors: ["s-k21"] }),
      haltWith(4, { scope: "installation", state: "pending", confirm_until: inTime(5 * MINUTE) }),
      haltWith(5, { state: "lapsed", released: inTime(-MINUTE) }),
    ];
  });
  await page.getByText(/^As of /).waitFor();
  assert.equal(await page.title(), "Halts · Mycelvion");
  const headings = await page.getByRole("heading").allInnerTexts();
  assert.deepEqual(headings, [
    "Halts",
    "Waiting for a second person",
    ALL,
    "In force",
    "A halt by the platform itself",
    AGENT,
    "Under observation",
    "The area estonia",
  ]);
  await holds(entry(page, ALL), ["Stops nothing yet.", "A second person can confirm it until"]);
  await holds(entry(page, AGENT), [
    "Everything is stopped.",
    "Reason: an incident",
    "It writes to customers.",
    OTHER,
    "Action tokens revoked: not confirmed yet",
  ]);
  const system = entry(page, "A halt by the platform itself");
  await holds(system, ["The halt ends by itself", "the platform itself"]);
  assert.equal(await system.getByRole("button").count(), 0);
  await holds(entry(page, "The area estonia"), ["Actions stay stopped", "a rule of the platform"]);
  await page.getByText("Halts that are over: 1").click();
  await page.getByText("This halt has never been in force").waitFor();
  await assertAccessible(page);
});

test("a second person confirms a halt of the installation", async (t) => {
  const { page } = await open(t, (k01) => {
    k01.brake.halts = [
      haltWith(1, { scope: "installation", state: "pending", confirm_until: inTime(MINUTE) }),
    ];
  });
  await page.getByRole("button", { name: "Confirm this halt" }).press("Enter");
  await page.getByText("You have confirmed the halt. It is in force.").waitFor();
  await focusOn(page, ALL);
  await holds(entry(page, ALL), ["Everything is stopped.", "Confirmed by: you"]);
});

test("whoever has ordered a halt cannot confirm it", async (t) => {
  const { page } = await open(t, (k01) => {
    const waits = { state: "pending", confirm_until: inTime(MINUTE), authors: [ME] } as const;
    k01.brake.halts = [haltWith(1, { scope: "installation", ...waits })];
  });
  await page.getByText("Somebody else has to confirm it until").waitFor();
  assert.equal(await page.getByRole("button", { name: "Confirm this halt" }).count(), 0);
});

test("one person ends a halt, and learns that actions stay stopped", async (t) => {
  const { page } = await open(t, (k01) => {
    k01.brake.halts = [haltWith(1)];
  });
  await page.getByRole("button", { name: "End this halt" }).press("Enter");
  await page.getByText("After its end the halt is under observation for a while.").waitFor();
  await page.getByRole("button", { name: "Agree that it ends" }).click();
  assert.match(await alert(page), /at least 10 characters/);
  await assertAccessible(page);
  await page.getByLabel("Why can it end?").fill(WHY);
  await page.getByLabel("Minutes of observation").fill("0");
  await page.getByRole("button", { name: "Agree that it ends" }).click();
  await page.getByText("a whole number from 1 to 1,440").waitFor();
  await page.getByLabel("Minutes of observation").fill("30");
  await page.getByLabel("Minutes of observation").press("Enter");
  await page.getByText("The halt has been lifted and is now under observation.").waitFor();
  await focusOn(page, AGENT);
  await holds(entry(page, AGENT), ["Actions stay stopped", WHY, "Minutes of observation: 30"]);
});

test("the installation goes on only after two people have agreed", async (t) => {
  const { k01, page } = await open(t, (k01) => {
    k01.brake.halts = [haltWith(1, { scope: "installation" })];
  });
  await agree(page);
  await page.getByText("It stays in force until a second person agrees too.").waitFor();
  await holds(entry(page, ALL), ["Everything is stopped.", "Somebody else has to agree until"]);
  assert.equal(await page.getByRole("button", { name: "End this halt" }).count(), 0);
  k01.person = OTHER;
  await page.reload();
  await holds(entry(page, ALL), ["A second person can agree until", WHY]);
  await agree(page);
  await page.getByText("The halt has been lifted and is now under observation.").waitFor();
});

test("a consent that has arrived counts although its answer was lost", async (t) => {
  const { k01, page } = await open(t, (k01) => {
    k01.brake.halts = [haltWith(1)];
  });
  k01.brake.losesAnswers = true;
  await agree(page);
  await page.getByText("The halt has been lifted and is now under observation.").waitFor();
  assert.equal(await page.getByRole("alert").count(), 0);
});

test("a halt that cannot end now stays, and so does what the person has written", async (t) => {
  const { k01, page } = await open(t, (k01) => {
    k01.brake.halts = [haltWith(1)];
  });
  k01.failing.set("releaseHalt", "halted.keys");
  await agree(page);
  await page.getByText("Nothing has come of it.").waitFor();
  await holds(entry(page, AGENT), ["Everything is stopped."]);
  assert.equal(await page.getByLabel("Why can it end?").inputValue(), WHY);
  k01.failing.set("releaseHalt", undefined);
  k01.failing.set("getHalt", "halted.halt_state");
  await page.getByRole("button", { name: "Agree that it ends" }).click();
  await page.getByText("It is not certain how it stands with this halt now.").waitFor();
  await assertAccessible(page);
});

test("nobody ends a halt that has come back since they have read it", async (t) => {
  const { k01, page } = await open(t, (k01) => {
    k01.brake.halts = [haltWith(1)];
  });
  const back = { since: inTime(0), returned: { cause: "anomaly", dimension: "tool" } } as const;
  await page.getByRole("button", { name: "End this halt" }).click();
  await page.getByLabel("Why can it end?").fill(WHY);
  k01.brake.halts = [
    haltWith(1, { revision: 3, ...back, returned: { ...back.returned, subject: "mn-crm" } }),
  ];
  await page.getByRole("button", { name: "Agree that it ends" }).click();
  assert.match(await alert(page), /This halt has changed meanwhile/);
  await focusOn(page, AGENT);
  await holds(entry(page, AGENT), [
    "Everything is stopped.",
    "has come back, because the platform had found an anomaly.",
    "Came into force again",
    "Where the anomaly was: The tool mn-crm",
    "Nothing has come of it.",
  ]);
  // The form is closed: whoever still wants it decides anew, about this halt.
  assert.equal(await page.getByLabel("Why can it end?").count(), 0);
  await assertAccessible(page);
  await agree(page);
  await page.getByText("The halt has been lifted and is now under observation.").waitFor();
});

test("whoever learns that somebody has agreed reads why before they agree too", async (t) => {
  const { k01, page } = await open(t, (k01) => {
    k01.brake.halts = [haltWith(1, { scope: "installation" })];
  });
  await page.getByRole("button", { name: "End this halt" }).click();
  await page.getByText("please look again first: somebody can have agreed meanwhile").waitFor();
  await page.getByLabel("Why can it end?").fill(WHY);
  const approvals = [{ author: OTHER, justification: "It was a drill.", approved: inTime(0) }];
  const release = { approvals, confirm_until: inTime(MINUTE), observation_minutes: 60 };
  k01.brake.halts = [haltWith(1, { scope: "installation", revision: 2, release })];
  await page.getByRole("button", { name: "Agree that it ends" }).click();
  assert.match(await alert(page), /This halt has changed meanwhile/);
  await holds(entry(page, ALL), ["A second person can agree until", OTHER, "It was a drill."]);
  assert.equal(await page.getByLabel("Why can it end?").count(), 0);
  await page.getByRole("button", { name: "End this halt" }).click();
  await page.getByText("Please read why before you agree too.").waitFor();
  await assertAccessible(page);
  k01.brake.halts = [haltWith(1, { scope: "installation", revision: 3 })];
  await page.getByLabel("Why can it end?").fill(WHY);
  await page.getByRole("button", { name: "Agree that it ends" }).click();
  await page.getByText("That no longer counts, so it takes two people anew.").waitFor();
});

test("no role, no halts and no knowledge never look alike", async (t) => {
  const { k01, page } = await open(t, () => undefined);
  await page.getByText("This does not say that nothing is halted.").waitFor();
  k01.brake.halts = [haltWith(1)];
  await page.getByRole("button", { name: "Look again" }).click();
  await heading(page, AGENT).waitFor();
  k01.failing.set("listHalts", "halted.halt_state");
  await page.getByRole("button", { name: "Look again" }).click();
  assert.match(await alert(page), /nobody can say what is halted/);
  await page.getByText(/^This is how it was at .* It can be different now\.$/).waitFor();
  await heading(page, AGENT).waitFor();
  k01.failing.set("listHaltScopes", "forbidden.denied");
  await page.getByRole("button", { name: "Try again" }).click();
  await page.getByText("Only people who may order or end halts see them here.").waitFor();
  assert.equal(await heading(page, AGENT).count(), 0);
  await assertAccessible(page);
});

test("nobody is asked to end a halt while nobody can decide about it", async (t) => {
  const { page } = await open(t, (k01) => {
    k01.brake.halts = [haltWith(1)];
    k01.brake.scopes = { decided: false, order: ["agent"], release: [] };
  });
  await page.getByText("Until it can, nobody can end a halt.").waitFor();
  assert.equal(await page.getByRole("button", { name: "End this halt" }).count(), 0);
});

test("the page opens in German too, and when nothing else works", async (t) => {
  const prepare = (k01: K01) => {
    k01.brake.halts = [haltWith(1, { reason: { code: "state_lost" } })];
    k01.failing.set("myMessages", "halted.halt");
  };
  const { page } = await open(t, prepare, { locale: "de-DE" });
  await holds(entry(page, `Der Agent a-${"1".repeat(26)}`), [
    "Alles ist angehalten.",
    "Bitte beenden Sie diesen Stopp erst, wenn das alles getan ist.",
  ]);
  await assertAccessible(page);
});

/** Opens the page with the halts. */
function open(t: TestContext, prepare: (k01: K01) => void, wishes: Wishes = {}): Promise<Visit> {
  return visitSignedIn(t, {
    ...wishes,
    path: "/halts",
    before: ({ k01 }) => {
      prepare(k01);
    },
  });
}

/** Agrees that the only halt ends. */
async function agree(page: Page): Promise<void> {
  await page.getByRole("button", { name: "End this halt" }).click();
  await page.getByLabel("Why can it end?").fill(WHY);
  await page.getByRole("button", { name: "Agree that it ends" }).click();
}

function entry(page: Page, name: string): Locator {
  return page.getByRole("article", { name });
}

/** Checks that something on the page says all of this. */
async function holds(place: Locator, texts: readonly string[]): Promise<void> {
  for (const text of texts) {
    await place.getByText(text).first().waitFor();
  }
}
