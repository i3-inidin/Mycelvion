// What a person sees of the halts.

import assert from "node:assert/strict";
import { test, type TestContext } from "node:test";

import type { Locator, Page } from "playwright-core";

import { haltWith, inTime } from "../stand-in/brake.ts";
import type { K01 } from "../stand-in/k01.ts";
import { assertAccessible } from "./accessibility.ts";
import { alert, heading } from "./sight.ts";
import { type Visit, visitSignedIn, type Wishes } from "./visit.ts";

const MINUTE = 60_000;
const OTHER = `p-${"2".repeat(26)}`;
const AGENT = `The agent a-${"1".repeat(26)}`;
const ALL = "The whole installation";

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
  await holds(entry(page, "A halt by the platform itself"), [
    "The halt ends by itself",
    "the platform itself",
  ]);
  await holds(entry(page, "The area estonia"), ["Actions stay stopped", "a rule of the platform"]);
  await page.getByText("Halts that are over: 1").click();
  await page.getByText("This halt has never been in force").waitFor();
  await assertAccessible(page);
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

test("a person learns when nobody can decide about halts", async (t) => {
  const { page } = await open(t, (k01) => {
    k01.brake.halts = [haltWith(1)];
    k01.brake.scopes = { decided: false, order: ["agent"], release: [] };
  });
  await page.getByText("Until it can, nobody can end a halt.").waitFor();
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

function entry(page: Page, name: string): Locator {
  return page.getByRole("article", { name });
}

/** Checks that something on the page says all of this. */
async function holds(place: Locator, texts: readonly string[]): Promise<void> {
  for (const text of texts) {
    await place.getByText(text).first().waitFor();
  }
}
