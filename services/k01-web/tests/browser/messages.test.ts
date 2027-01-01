// What a person sees of their messages and does with them.

import assert from "node:assert/strict";
import { test, type TestContext } from "node:test";

import type { Locator, Page } from "playwright-core";

import type { Message } from "../../src/adapters/k01/generated/k01.api.v1.ts";
import type { K01 } from "../stand-in/k01.ts";
import { assertAccessible } from "./accessibility.ts";
import { alert, focusOn, heading, HOME, inFocus } from "./sight.ts";
import { type Visit, visitSignedIn, type Wishes } from "./visit.ts";

const MESSAGES = "/messages";
const ABOUT = "019b7000-0000-7000-8000-000000000031";
const RULES: Message = {
  ...frameOf(1),
  kind: "message",
  area: "estonia",
  workflow: "news",
  subject: "New travel rules",
  text: "They hold from Monday.\n<b>Please read them.</b>",
  language: "en",
  link: "https://intranet.example/travel/rules",
  about: ABOUT,
};
const TASK: Message = {
  ...frameOf(2),
  kind: "task",
  area: "estonia",
  workflow: "purchasing",
  title: "Check the invoice of the printer",
  about: ABOUT,
};
const INCIDENT: Message = { ...frameOf(3), kind: "incident", severity: "high", about: ABOUT };
const REQUEST: Message = {
  ...frameOf(4),
  kind: "data_request",
  outcome: "completed",
  about: ABOUT,
  seen: true,
};

test("a person reads what every kind of message says", async (t) => {
  const { page } = await open(t, (k01) => {
    k01.areas = ["estonia", "latvia"];
    k01.letterbox.messages = [RULES, TASK, INCIDENT, REQUEST];
    k01.letterbox.elsewhere = [{ area: "latvia", unseen: 2 }];
  });
  await page.getByText("New messages: 3").waitFor();
  await page.getByRole("link", { name: "Messages (new: 3, in other areas: 2)" }).waitFor();
  assert.equal(await page.title(), "Messages · Mycelvion");
  await holds(entry(page, "New travel rules"), [
    "New · Dec 30, 2026",
    "from the workflow news · Area: estonia",
    "They hold from Monday.\n<b>Please read them.</b>",
    "A task for you belongs to this message.",
  ]);
  const link = page.getByRole("link", { name: "https://intranet.example/travel/rules" });
  assert.equal(await link.getAttribute("href"), RULES.link);
  await holds(entry(page, "A task is waiting for you"), ["Check the invoice of the printer"]);
  await holds(entry(page, "There is an incident"), ["Severity: high", `Incident: ${ABOUT}`]);
  const request = entry(page, "Your request about your own data has ended");
  await holds(request, ["The request is completed", `Request: ${ABOUT}`]);
  assert.doesNotMatch(await request.innerText(), /New ·/);
  assert.equal(await request.getByRole("button").count(), 0);
  await page.getByText("latvia: 2").waitFor();
  await assertAccessible(page);
});

test("the address of a message never leads to the sign-in of the application itself", async (t) => {
  const { k01, page } = await open(t, (k01) => {
    k01.letterbox.messages = [{ ...RULES, link: `${k01.address}/sign-in?connection=partners` }];
  });
  const address = `${k01.address}/sign-in?connection=partners`;
  await entry(page, "New travel rules").getByText(address).waitFor();
  assert.equal(await page.getByRole("link", { name: address }).count(), 0);
});

test("a message is seen when the person says so and K01 has noted it", async (t) => {
  const { k01, page } = await open(t, (k01) => {
    k01.letterbox.messages = [RULES, TASK];
    k01.failing.set("seenMessages", "halted.provider");
  });
  const seen = entry(page, "New travel rules").getByRole("button", { name: "I have seen this" });
  await seen.click();
  assert.match(await alert(page), /The platform is paused/);
  await page.getByText("New messages: 2").waitFor();
  await holds(entry(page, "New travel rules"), ["New ·", "The platform is paused"]);
  await assertAccessible(page);
  k01.failing.clear();
  await seen.press("Enter");
  await page.getByText("New messages: 1").waitFor();
  assert.equal(await page.getByRole("alert").count(), 0);
  assert.equal(await seen.count(), 0);
  await focusOn(page, "New travel rules");
  assert.deepEqual(
    k01.letterbox.messages.map((each) => each.seen),
    [true, false],
  );
});

test("a person can have seen all messages at once", async (t) => {
  const { k01, page } = await open(t, (k01) => {
    k01.letterbox.messages = [RULES, TASK, INCIDENT];
  });
  const all = page.getByRole("button", { name: "I have seen all of these" });
  k01.failing.set("seenMessages", undefined);
  await all.click();
  assert.match(await alert(page), /The platform does not answer/);
  await page.getByText("New messages: 3").waitFor();
  k01.failing.clear();
  await all.click();
  await page.getByText("You have seen all messages.").waitFor();
  await page.getByRole("link", { name: "Messages", exact: true }).waitFor();
  await focusOn(page, "New travel rules");
});

test("messages that cannot be read never look like none", async (t) => {
  const { k01, page } = await open(t, (k01) => {
    k01.letterbox.messages = [TASK];
    k01.failing.set("myMessages", "unavailable.provider");
    k01.failing.set("glanceAtSession", "unavailable.provider");
  });
  assert.match(await alert(page), /This is not possible at the moment/);
  await page.getByRole("link", { name: "Messages (could not be read)" }).waitFor();
  assert.equal(await page.getByText("There are no messages for you here.").count(), 0);
  await assertAccessible(page);
  k01.failing.clear();
  await page.getByRole("button", { name: "Try again" }).click();
  await entry(page, "A task is waiting for you").waitFor();
  assert.equal(await inFocus(page), "Messages");
  assert.equal(await page.getByRole("alert").count(), 0);
});

test("K01 counts the messages also when they cannot be read", async (t) => {
  const { page } = await open(t, (k01) => {
    k01.letterbox.messages = [TASK];
    k01.failing.set("myMessages", "unavailable.provider");
  });
  assert.match(await alert(page), /This is not possible at the moment/);
  await page.getByRole("link", { name: "Messages (new: 1)" }).waitFor();
});

test("whoever has no messages learns that, also when some wait elsewhere", async (t) => {
  const { page } = await open(t, (k01) => {
    k01.letterbox.elsewhere = [{ area: "latvia", unseen: 1 }];
  });
  await page.getByText("There are no messages for you here.").waitFor();
  await heading(page, "Messages in other areas").waitFor();
  assert.equal(await page.getByText("There are no older messages.").count(), 0);
  await assertAccessible(page);
});

test("a message of which a part is missing says so and stays new", async (t) => {
  const { page } = await open(t, (k01) => {
    k01.letterbox.messages = [{ ...frameOf(5), kind: "task" }];
  });
  const task = entry(page, "A task is waiting for you");
  await holds(task, ["New ·", "A part of this message is missing", frameOf(5).id]);
  assert.equal(await task.getByRole("button").count(), 0);
  await page.getByText("New messages: 1").waitFor();
});

test("only addresses of the web can be opened, and all are shown in full", async (t) => {
  const { page } = await open(t, (k01) => {
    k01.letterbox.messages = [{ ...RULES, link: "javascript:alert(1)" }];
  });
  await holds(entry(page, "New travel rules"), ["javascript:alert(1)"]);
  assert.equal(await entry(page, "New travel rules").getByRole("link").count(), 0);
});

test("older messages come when the person asks for them", async (t) => {
  const { k01, page } = await open(t, (k01) => {
    k01.letterbox.messages = Array.from({ length: 60 }, (_, index) => ({
      ...TASK,
      ...frameOf(100 + index),
      seen: true,
      title: `Invoice ${String(index + 1)}`,
    }));
  });
  await page.getByText("Invoice 50", { exact: true }).waitFor();
  assert.equal(await page.getByText("Invoice 51", { exact: true }).count(), 0);
  const older = page.getByRole("button", { name: "Show older messages" });
  k01.failing.set("myMessages", "halted.provider");
  await older.click();
  assert.match(await alert(page), /The platform is paused/);
  k01.failing.clear();
  await older.click();
  await page.getByText("Invoice 60", { exact: true }).waitFor();
  assert.equal(await page.getByRole("article").count(), 60);
  await focusOn(page, "There are no older messages.");
});

test("the conversation waits while a person reads their messages", async (t) => {
  const { k01, page } = await visitSignedIn(t, {
    before: ({ k01 }) => {
      k01.letterbox.messages = [TASK];
    },
  });
  const field = page.getByLabel("Your question");
  await field.fill("When does the contract end?");
  await page.getByRole("link", { name: "Messages (new: 1)" }).press("Enter");
  await entry(page, "A task is waiting for you").waitFor();
  await focusOn(page, "Messages");
  assert.equal(new URL(page.url()).pathname, MESSAGES);
  assert.equal(await field.isVisible(), false);
  await page.goBack();
  await heading(page, HOME).waitFor();
  assert.equal(await page.title(), "Mycelvion");
  assert.equal(await field.inputValue(), "When does the contract end?");
  await page.goForward();
  await page.getByRole("link", { name: "Questions" }).click();
  await focusOn(page, HOME);
  assert.equal(await field.inputValue(), "When does the contract end?");
  assert.equal(k01.called.filter((id) => id === "getSession").length, 2);
});

test("a person reads messages in their own language, if there is one", async (t) => {
  const { k01, page } = await open(
    t,
    (k01) => {
      const german = { subject: "Neue Reiseregeln", text: "Sie gelten ab Montag.", language: "de" };
      k01.letterbox.messages = [{ ...RULES, ...german }, INCIDENT];
    },
    { locale: "de-AT" },
  );
  const rules = entry(page, "Neue Reiseregeln");
  await holds(rules, ["Neu · 30.12.2026", "aus dem Ablauf news"]);
  assert.equal(await rules.getByText("Sie gelten").getAttribute("lang"), "de");
  await holds(entry(page, "Es gibt einen Vorfall"), ["Schwere: hoch"]);
  assert.deepEqual(new Set(k01.letterbox.languages), new Set(["de"]));
  await assertAccessible(page);
});

/** Signs in and opens the messages. */
function open(t: TestContext, prepare: (k01: K01) => void, wishes: Wishes = {}): Promise<Visit> {
  return visitSignedIn(t, {
    ...wishes,
    path: MESSAGES,
    before: ({ k01 }) => {
      prepare(k01);
    },
  });
}

/** Returns the message with a heading. */
function entry(page: Page, name: string): Locator {
  return page.getByRole("article", { name, exact: true });
}

/** Fails if a part of the page does not say everything that it has to. */
async function holds(part: Locator, texts: readonly string[]): Promise<void> {
  const said = await part.innerText();
  for (const text of texts) {
    assert.ok(said.includes(text), `"${text}" is not in: ${said}`);
  }
}

/** Returns what every message has, with an ID of its own. */
function frameOf(number: number): Pick<Message, "id" | "time" | "seen"> {
  const id = `019b7000-0000-7000-8000-${String(number).padStart(12, "0")}`;
  return { id, time: "2026-12-30T12:00:00.000Z", seen: false };
}
