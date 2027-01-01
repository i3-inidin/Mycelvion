// Tests what goes along with every request, and after which answers the application looks at the
// session.

import assert from "node:assert/strict";
import { test, type TestContext } from "node:test";

import { type Api, apiAt } from "../src/adapters/k01/api.ts";
import type { HaltOrder } from "../src/adapters/k01/generated/k01.api.v1.ts";
import { problem } from "./stand-in/answers.ts";

test("every request says for which area it is, also after the area has changed", async (t) => {
  const { api, sent, page } = begin(t, () => Response.json({ messages: [], unseen: 0 }));
  await api.call("myMessages", {});
  page.area = "latvia";
  await api.call("myMessages", {});
  assert.deepEqual(
    sent.map(({ headers }) => headers.get("Mycelvion-Area")),
    ["estonia", "latvia"],
  );
  assert.equal(page.news, 0);
});

test("a refusal because of the area leads to a look, and nothing is sent again", async (t) => {
  const { api, sent, page } = begin(t, () => refused("conflict.area"));
  await assert.rejects(api.call("myMessages", {}));
  assert.equal(page.news, 1);
  assert.equal(sent.length, 1);
});

test("a refused halt leads to no look, which could take away the page that says so", async (t) => {
  const { api, sent, page } = begin(t, () => refused("conflict.halt_limit"));
  const body = { scope: "area", target: "estonia", effect: "stop", reason: { code: "incident" } };
  const order = { "Idempotency-Key": "key-1", body: body as HaltOrder };
  await assert.rejects(api.call("orderHalt", order));
  assert.equal(sent[0]?.headers.has("Mycelvion-Area"), false);
  assert.equal(page.news, 0);
});

function refused(reason: string): Response {
  const body = problem(reason);
  const headers = { "Content-Type": "application/problem+json" };
  return Response.json(body, { status: body.status, headers });
}

/** What a test has of the way to K01. */
interface Begun {
  readonly api: Api;
  readonly sent: readonly Request[];
  /** The area that the page shows, and how often it was told to look at the session. */
  readonly page: { area: string; news: number };
}

function begin(t: TestContext, answer: () => Response): Begun {
  const sent: Request[] = [];
  t.mock.method(globalThis, "fetch", (request: Request) => {
    sent.push(request);
    return Promise.resolve(answer());
  });
  const page = { area: "estonia", news: 0 };
  const origin = { proof: () => ({}), area: () => page.area };
  const api = apiAt("http://localhost", origin, () => {
    page.news += 1;
  });
  return { api, sent, page };
}
