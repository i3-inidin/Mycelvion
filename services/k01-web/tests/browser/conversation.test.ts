// What a person sees and does with questions and their answers.

import assert from "node:assert/strict";
import { test, type TestContext } from "node:test";

import type { Locator } from "playwright-core";

import type { Answer, Citation, Claim } from "../../src/adapters/k01/generated/k01.api.v1.ts";
import type { Asked } from "../stand-in/desk.ts";
import { problem } from "../stand-in/answers.ts";
import { RUN } from "../stand-in/k01.ts";
import { assertAccessible } from "./accessibility.ts";
import { alert, heading } from "./sight.ts";
import { type Visit, visitSignedIn, type Wishes } from "./visit.ts";

const QUESTION = "When does the framework contract end?";
const CONTRACT: Citation = {
  passage: "019b7000-0000-7000-8000-000000000010",
  status: "authoritative",
  title: "Framework contract 2024",
  link: "https://files.example/contracts/2024",
  quote: "This contract runs until 31 March 2027.",
  modified: "2024-04-02T10:00:00.000Z",
};
const NOTE: Citation = {
  passage: "019b7000-0000-7000-8000-000000000011",
  status: "reviewed",
  title: "Note of the purchasing department",
  valid_until: "2027-12-31T12:00:00.000Z",
};
const CLAIM: Claim = {
  text: "It ends in March 2027.",
  citations: [CONTRACT, NOTE],
  status: "reviewed",
};
const ALWAYS = {
  id: "019b7000-0000-7000-8000-000000000020",
  made_by_ai: true,
  question: QUESTION,
  evidence: { sequence: 4711, hash: `sha256:${"f".repeat(64)}` },
} as const;
const ANSWER: Answer = { ...ALWAYS, outcome: "answered", status: "reviewed", claims: [CLAIM] };

test("a person asks and reads the answer with its sources", async (t) => {
  const { asked, field, page } = await ask(t);
  assert.equal(asked.question, QUESTION);
  await page.getByText("Your question is on its way.").waitFor();
  await heading(page, QUESTION).waitFor();
  asked.send("status", { step: "retrieval" });
  await page.getByText("The assistant is searching the sources that you may read.").waitFor();
  asked.send("status", { step: "composition" });
  asked.send("claim", CLAIM);
  await page.getByText(CLAIM.text).waitFor();
  await page.getByText("Only the complete answer counts.").waitFor();
  await assertAccessible(page);
  asked.finish("done", ANSWER);
  await page.getByText("The answer is complete.").waitFor();
  for (const text of [
    "This answer was made by an AI.",
    "The answer also rests on statements that people have reviewed.",
    "Authoritative · last changed on Apr 2, 2024",
    "Reviewed · valid until Dec 31, 2027",
    "Proof: entry 4711 in the evidence chain",
  ]) {
    assert.ok(await page.getByText(text).isVisible(), text);
  }
  const original = page.getByRole("link", { name: "Framework contract 2024" });
  assert.equal(await original.getAttribute("href"), "https://files.example/contracts/2024");
  assert.equal(await original.getAttribute("target"), "_blank");
  await page.getByText("What it says").click();
  await page.getByText("This contract runs until 31 March 2027.").waitFor();
  await assertAccessible(page);
  await page.getByRole("link", { name: "Source 2" }).click();
  assert.match(await page.locator(":target").innerText(), /^Note of the purchasing department/);
  assert.equal(await field.inputValue(), "");
});

test("further questions belong to the same conversation, also with the keyboard", async (t) => {
  const { asked, field, k01, page } = await ask(t);
  asked.finish("done", ANSWER);
  await page.getByText("The answer is complete.").waitFor();
  assert.ok(await hasFocus(field));
  await page.keyboard.type("Who has signed it?");
  await page.keyboard.press("Shift+Enter");
  await page.keyboard.type(`I need the names, not the departments. ${"Please! ".repeat(20)}`);
  await page.keyboard.press("Enter");
  const next = await k01.desk.next();
  assert.match(next.question, /^Who has signed it\?\nI need the names/);
  next.finish("done", {
    ...ALWAYS,
    question: next.question,
    outcome: "abstained",
    abstention: "no_evidence",
  });
  await page.getByText("There is no answer to this question.").waitFor();
  await page.getByText("Nothing was found about this in the sources that you may read.").waitFor();
  await heading(page, QUESTION).waitFor();
  await page.getByText("The whole question").click();
  await page.getByText("not the departments. Please! Please!").last().waitFor();
  assert.ok(await hasFocus(page.getByText("The whole question")));
  assert.equal(k01.called.filter((id) => id === "startConversation").length, 1);
});

test("sources that contradict each other are shown, but only the web can be opened", async (t) => {
  const { asked, page } = await ask(t);
  const strange = { ...NOTE, link: "javascript:alert(1)" };
  asked.finish("done", {
    ...ALWAYS,
    outcome: "abstained",
    abstention: "contradictory",
    conflicting: [CONTRACT, strange],
    withheld_contradictions: 1,
  });
  await heading(page, "Sources that contradict each other").waitFor();
  await page.getByText("javascript:alert(1)").waitFor();
  await page.getByText("because they cannot be checked at the moment: 1.").waitFor();
  assert.equal(await page.getByRole("link", { name: "Framework contract 2024" }).count(), 1);
  assert.equal(await page.getByRole("link", { name: "Note of the purchasing" }).count(), 0);
  await assertAccessible(page);
});

test("a person learns what is missing, what differs and what is remembered", async (t) => {
  const { asked, page } = await ask(t, { locale: "de-DE" });
  asked.finish("done", {
    ...ANSWER,
    completeness: "partial",
    missing_source_types: ["imap", "carrier-pigeon"],
    differing: [{ ...NOTE, status: "proposal" }],
    memory: "applied",
    remembered: [{ state: "stored", text: "in Stichpunkten" }, { state: "unclear" }],
    removed_claims: 2,
    withheld_claims: 1,
    removed_contradictions: 3,
  });
  await page.getByText("Die Antwort ist vollständig.").waitFor();
  await heading(page, "Quellen, die etwas anderes sagen").waitFor();
  for (const text of [
    "Einige Quellen haben nicht geantwortet. Es kann also etwas fehlen: E-Mail, carrier-pigeon.",
    "weil ihre Quelle gelöscht wurde oder nicht mehr gilt: 2.",
    "weil sich ihre Quelle zurzeit nicht prüfen lässt: 1.",
    "weil sie gelöscht wurden oder nicht mehr gelten: 3.",
    "Die Form der Antwort richtet sich nach dem, was sich der Assistent über Sie merken soll.",
    "Der Assistent merkt sich ab jetzt: „in Stichpunkten“",
    "Es wurde nichts gespeichert.",
    "Vorschlag · gültig bis 31.12.2027",
  ]) {
    assert.ok(await page.getByText(text).isVisible(), text);
  }
  await assertAccessible(page);
});

test("after an error nothing of the answer is left, and the question is back", async (t) => {
  const { asked, field, k01, page } = await ask(t);
  asked.send("claim", CLAIM);
  await page.getByText(CLAIM.text).waitFor();
  asked.finish("error", problem("halted.provider"));
  assert.match(await alert(page), new RegExp(`The platform is paused.*: ${RUN}$`, "s"));
  assert.equal(await page.getByText(CLAIM.text).count(), 0);
  assert.equal(await field.inputValue(), QUESTION);
  await assertAccessible(page);
  await page.getByRole("button", { name: "Ask" }).click();
  (await k01.desk.next()).finish("done", ANSWER);
  await page.getByText("The answer is complete.").waitFor();
  assert.equal(await page.getByRole("alert").count(), 0);
});

test("whoever gets no answer because a part does not work can ask again", async (t) => {
  const { asked, field, page } = await ask(t);
  asked.finish("done", { ...ALWAYS, outcome: "unavailable", unavailable: "model" });
  await page.getByText("The AI cannot be reached at the moment.").waitFor();
  assert.equal(await field.inputValue(), QUESTION);
});

test("a person can stop a question", async (t) => {
  const { asked, field, page } = await ask(t);
  asked.send("claim", CLAIM);
  await page.getByText(CLAIM.text).waitFor();
  await page.getByRole("button", { name: "Stop" }).click();
  await asked.left();
  await page.getByText("You have stopped the question.").waitFor();
  assert.equal(await page.getByText(CLAIM.text).count(), 0);
  assert.equal(await field.inputValue(), QUESTION);
  assert.ok(await hasFocus(field));
});

test("what cannot be asked is not sent, and the person learns why", async (t) => {
  const { k01, page } = await visitSignedIn(t);
  await page.getByRole("button", { name: "Ask" }).click();
  assert.equal(await alert(page), "Please write a question first.");
  const field = page.getByLabel("Your question");
  assert.ok(await hasFocus(field));
  await assertAccessible(page);
  await field.fill("x".repeat(8001));
  assert.equal(await page.getByRole("alert").count(), 0);
  await field.press("Enter");
  assert.match(await alert(page), /it has 8,001 characters, and 8,000 are possible/);
  assert.equal((await field.inputValue()).length, 8001);
  assert.ok(!k01.called.includes("startConversation"));
});

test("whoever signs out takes nothing along and leaves nothing behind", async (t) => {
  const { asked, page } = await ask(t);
  asked.send("claim", CLAIM);
  await page.getByText(CLAIM.text).waitFor();
  await page.getByRole("button", { name: "Sign out" }).click();
  await asked.left();
  await heading(page, "You have signed out").waitFor();
  assert.equal(await page.getByText(CLAIM.text).count(), 0);
  assert.equal(await page.getByText(QUESTION).count(), 0);
});

/** Signs in and asks a question. */
async function ask(
  t: TestContext,
  wishes: Wishes = {},
): Promise<Visit & { readonly asked: Asked; readonly field: Locator }> {
  const visit = await visitSignedIn(t, wishes);
  const field = visit.page.getByRole("textbox");
  await field.fill(QUESTION);
  await field.press("Enter");
  return { ...visit, asked: await visit.k01.desk.next(), field };
}

function hasFocus(element: Locator): Promise<boolean> {
  return element.evaluate((each) => each === document.activeElement);
}
