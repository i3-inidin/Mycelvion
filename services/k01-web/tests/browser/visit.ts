// Opens the application in a real browser, together with a K01 of its own for every test.

import assert from "node:assert/strict";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { env } from "node:process";
import { after, type TestContext } from "node:test";
import { fileURLToPath } from "node:url";

import { type Browser, chromium, type Page } from "playwright-core";

import { buildInto } from "../../build/build.ts";
import { K01 } from "../stand-in/k01.ts";

/** Milliseconds for everything that the browser has to do. */
const LONGEST_WAIT = 10_000;

const files = await mkdtemp(join(tmpdir(), "k01-web-"));
await buildInto(files, "1.2.3");
const browser = await startBrowser();
after(async () => {
  await browser.close();
  await rm(files, { recursive: true });
});

/** What playwright-core says about the browsers that it can drive. */
interface Wanted {
  readonly browsers: readonly { readonly name: string; readonly browserVersion: string }[];
}

/** One person in front of a browser. */
export interface Visit {
  readonly k01: K01;
  readonly page: Page;
  /** What went wrong in the browser. A test that wants a fault takes it out of here. */
  readonly faults: string[];
}

/** What a test wants to be different from the usual visit. */
export interface Wishes {
  /** The page that the person opens. */
  readonly path?: string;
  /** The language of their browser. */
  readonly locale?: string;
  /** Prepares the browser and K01 before the person opens the page. */
  readonly before?: (visit: Visit) => Promise<void> | void;
}

/** Opens a page of the application. At the end of the test, nothing may have gone wrong unseen. */
export async function visit(t: TestContext, wishes: Wishes = {}): Promise<Visit> {
  const { path = "/", locale = "en-GB", before } = wishes;
  const k01 = await K01.start(files);
  const context = await browser.newContext({ baseURL: k01.address, locale });
  context.setDefaultTimeout(LONGEST_WAIT);
  const page = await context.newPage();
  const faults: string[] = [];
  t.after(async () => {
    await context.close();
    k01.stop();
    assert.deepEqual([...faults, ...k01.faults], []);
  });
  page.on("pageerror", (error) => faults.push(error.message));
  page.on("console", (message) => {
    // The browser also reports every answer with an error, which is nothing wrong in the page.
    if (message.type() === "error" && !message.text().startsWith("Failed to load resource")) {
      faults.push(message.text());
    }
  });
  page.on("request", (request) => {
    if (!["localhost", "127.0.0.1"].includes(new URL(request.url()).hostname)) {
      faults.push(`the page asks for ${request.url()}`);
    }
  });
  const opened = { k01, page, faults };
  await before?.(opened);
  await page.goto(path);
  return opened;
}

/** Opens a page of the application and signs in. */
export async function visitSignedIn(t: TestContext, wishes: Wishes = {}): Promise<Visit> {
  const opened = await visit(t, wishes);
  await goOnAtIdm(opened.page);
  return opened;
}

/** Signs in at the person's organisation, to which the application has led them. */
export async function goOnAtIdm(page: Page): Promise<void> {
  await page.getByRole("link", { name: "Go on" }).click();
}

/** Starts the browser. Without it the tests fail, because nothing else can say what they would. */
async function startBrowser(): Promise<Browser> {
  const executablePath = env["TEST_BROWSER"];
  if (executablePath === undefined) {
    throw new Error("TEST_BROWSER does not name the browser for these tests");
  }
  const started = await chromium.launch({ executablePath });
  const directory = dirname(fileURLToPath(import.meta.resolve("playwright-core")));
  const wanted = await readFile(join(directory, "browsers.json"), "utf8");
  const { browsers } = JSON.parse(wanted) as Wanted;
  const version = browsers.find(({ name }) => name === "chromium-headless-shell")?.browserVersion;
  assert.equal(started.version(), version, "playwright-core belongs to another version of Chrome");
  return started;
}
