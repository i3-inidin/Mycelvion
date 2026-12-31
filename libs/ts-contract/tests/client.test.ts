// Tests the client over the network with a server that answers rightly, wrongly or not at all.

import assert from "node:assert/strict";
import { once } from "node:events";
import { createServer, type IncomingMessage, type ServerResponse } from "node:http";
import type { AddressInfo } from "node:net";
import { test, type TestContext } from "node:test";
import { json } from "node:stream/consumers";

import { Client, Contract, Failure, type FailureKind, Fault } from "../src/index.ts";
import shelf from "./generated/test.shelf.v1.json" with { type: "json" };
import type { Operations } from "./generated/test.shelf.v1.ts";

type Listener = (request: IncomingMessage, response: ServerResponse) => unknown;

const LAMP = { id: "lamp", parts: [{ id: "bulb" }] };
const PROBLEM = {
  type: "urn:mycelvion:problem:conflict",
  title: "Conflict",
  status: 409,
  code: "k01.conflict.full",
  retryable: true,
};
const JSON_TYPE = { "Content-Type": "application/json; charset=utf-8", "Mycelvion-Run": "run-1" };
const STREAM = { "Content-Type": "text/event-stream", "Mycelvion-Run": "run-1" };

test("every value goes where the contract wants it", async (t) => {
  const seen: { request?: IncomingMessage; body?: unknown } = {};
  const client = await connect(t, async (request, response) => {
    seen.request = request;
    seen.body = await json(request);
    response.writeHead(201, JSON_TYPE).end(JSON.stringify(LAMP));
  });
  const input = { shelf: "a/b c", "Idempotency-Key": "key-1", body: LAMP };
  const answer = await client.call("addThing", input);
  assert.deepEqual(answer, { status: 201, body: LAMP, run: "run-1" });
  assert.equal(seen.request?.method, "POST");
  assert.equal(seen.request.url, "/shelves/a%2Fb%20c/things");
  assert.equal(seen.request.headers["idempotency-key"], "key-1");
  assert.equal(seen.request.headers["content-type"], "application/json");
  assert.equal(seen.request.headers["x-operation"], "addThing");
  assert.deepEqual(seen.body, LAMP);
});

test("what is not given is not sent", async (t) => {
  const seen: (string | undefined)[] = [];
  const client = await connect(t, (request, response) => {
    seen.push(request.url, request.headers["content-type"]);
    response.writeHead(200, JSON_TYPE).end("[]");
  });
  await client.call("listThings", { shelf: "a", limit: 5, old: false });
  await client.call("listThings", { shelf: "a" });
  assert.deepEqual(seen, [
    "/shelves/a/things?limit=5&old=false",
    undefined,
    "/shelves/a/things",
    undefined,
  ]);
});

test("a browser gets the address of a page, but not of one that the contract excludes", () => {
  const options = { base: "https://platform.example", timeout: 1, silence: 1 };
  const client = new Client<Operations>(Contract.load("test.shelf.v1", shelf), options);
  const address = client.address("listThings", { shelf: "a b", old: true });
  assert.equal(address, "https://platform.example/shelves/a%20b/things?old=true");
  assert.throws(() => client.address("listThings", { shelf: "a", limit: 0 }), Fault);
});

test("an answer without content, and one that is a text", async (t) => {
  const client = await connect(t, (request, response) => {
    if (request.url === "/label") {
      response.writeHead(200, { "Content-Type": "text/plain" }).end("Größe 3");
    } else {
      response.writeHead(202).end();
    }
  });
  const waits = await client.call("addThing", input({}));
  assert.deepEqual(waits, { status: 202, body: undefined, run: undefined });
  assert.equal((await client.call("label", {})).body, "Größe 3");
});

test("an input that does not follow the contract is not sent", async (t) => {
  const client = await connect(t, () => {
    assert.fail("nothing should come here");
  });
  const wrong: readonly [object, RegExp][] = [
    [{ shelf: "..", limit: 5 }, /cannot stand in a path/],
    [{ shelf: "x".repeat(21) }, /shelf is longer than 20/],
    [{ shelf: "a", limit: 0 }, /limit is less than 1/],
    [{}, /listThings lacks shelf/],
  ];
  for (const [each, message] of wrong) {
    await assert.rejects(client.call("listThings", each as { shelf: string }), (error) => {
      return error instanceof Fault && message.test(error.message);
    });
  }
  await assert.rejects(client.call("addThing", input({ body: { id: "Lamp" } })), Fault);
  const without = { shelf: "a", "Idempotency-Key": "key-1" } as unknown as ReturnType<typeof input>;
  await assert.rejects(client.call("addThing", without), /addThing lacks its body/);
});

test("an error of the provider comes with its problem and its run", async (t) => {
  const client = await connect(t, (_, response) => {
    const type = { "Content-Type": "application/problem+json", "Retry-After": "3" };
    response.writeHead(409, { ...JSON_TYPE, ...type }).end(JSON.stringify(PROBLEM));
  });
  const failure = await failureOf(client.call("addThing", input({})), "refused");
  assert.deepEqual(failure.problem?.body, PROBLEM);
  assert.equal(failure.problem.retryAfter, 3000);
  assert.equal(failure.run, "run-1");
  assert.equal(failure.message, "addThing: refused: k01.conflict.full");
});

test("an answer that does not follow the contract is not used", async (t) => {
  const answers: Readonly<Record<string, Listener>> = {
    "a wrong value": (_, response) => response.writeHead(201, JSON_TYPE).end('{"id":"LAMP"}'),
    "no JSON": (_, response) => response.writeHead(201, JSON_TYPE).end("{"),
    "no text": (_, response) => response.writeHead(201, JSON_TYPE).end(Buffer.from([0xff, 0xfe])),
    "another status": (_, response) => response.writeHead(200, JSON_TYPE).end(JSON.stringify(LAMP)),
    "another type": (_, response) => response.writeHead(201, STREAM).end("data: 1\n\n"),
    "an error page": (_, response) => response.writeHead(502, JSON_TYPE).end("<html>"),
    "far too much": (_, response) => response.writeHead(201, JSON_TYPE).end("x".repeat(5 << 20)),
  };
  for (const [name, answer] of Object.entries(answers)) {
    const client = await connect(t, answer);
    const failure = await failureOf(client.call("addThing", input({})), "bad_answer", name);
    assert.equal(failure.run, "run-1", name);
    assert.equal(failure.problem, undefined, name);
  }
});

test("a provider that does not answer in time is unreachable", async (t) => {
  const never = await connect(t, () => undefined, { timeout: 50 });
  const late = await failureOf(never.call("label", {}), "unreachable");
  assert.match(late.message, /nothing came for 50 ms/);
  const broken = await connect(t, (_, response) => response.destroy());
  await failureOf(broken.call("label", {}), "unreachable");
  const cut = await connect(t, (_, response) => {
    response.writeHead(200, { ...JSON_TYPE, "Content-Length": 100 }).write("[");
    setTimeout(() => response.destroy(), 20);
  });
  await failureOf(cut.call("listThings", { shelf: "a" }), "unreachable");
});

test("a caller that ends a call gets its own reason", async (t) => {
  const reason = new Error("nobody waits any more");
  const controller = new AbortController();
  const client = await connect(t, () => {
    controller.abort(reason);
  });
  await assert.rejects(client.call("label", {}, controller.signal), reason);
  await assert.rejects(client.call("label", {}, controller.signal), reason);
});

test("events come one by one, and leaving the loop ends the request", async (t) => {
  const closed = Promise.withResolvers<undefined>();
  const client = await connect(t, (request, response) => {
    assert.match(request.headers.accept ?? "", /^text\/event-stream/);
    response.once("close", () => {
      closed.resolve(undefined);
    });
    response.writeHead(200, STREAM);
    response.write(`: hello\n\n${event("added", LAMP)}${event("newer", { colour: "red" })}`);
    response.write(event("done", { things: 1 }));
  });
  const seen: unknown[] = [];
  for await (const each of client.stream("watchShelf", { shelf: "a" })) {
    seen.push(each.name === "done" ? each.data.things : each.data.id);
    if (each.name === "done") {
      break;
    }
  }
  assert.deepEqual(seen, ["lamp", 1]);
  await closed.promise;
});

test("a stream lives as long as it gives a sign of life", async (t) => {
  const client = await connect(
    t,
    (_, response) => {
      response.writeHead(200, STREAM);
      const signs = setInterval(() => response.write(": keep-alive\n\n"), 20);
      setTimeout(() => {
        clearInterval(signs);
        response.write(event("added", LAMP));
      }, 1500);
    },
    { silence: 1000 },
  );
  const events = client.stream("watchShelf", { shelf: "a" });
  assert.deepEqual((await events.next()).value, { name: "added", data: LAMP });
  const failure = await failureOf(events.next(), "unreachable");
  assert.match(failure.message, /nothing came for 1000 ms/);
});

test("a stream that does not end as the contract says is an error", async (t) => {
  const ends: readonly [string, FailureKind, RegExp][] = [
    [event("error", PROBLEM), "refused", /k01\.conflict\.full/],
    [event("error", { code: "full" }), "bad_answer", /field/],
    [event("done", { things: "one" }), "bad_answer", /the event done\/things is not of the type/],
    ["event: done\ndata: {\n\n", "bad_answer", /no JSON/],
    ["event: done\n", "unreachable", /the stream has ended/],
  ];
  for (const [text, kind, message] of ends) {
    const client = await connect(t, (_, response) => {
      response.writeHead(200, STREAM).end(event("added", LAMP) + text);
    });
    const events = client.stream("watchShelf", { shelf: "a" });
    assert.deepEqual((await events.next()).value, { name: "added", data: LAMP });
    const failure = await failureOf(events.next(), kind, text);
    assert.match(failure.message, message);
    assert.equal(failure.run, "run-1");
  }
  const whole = await connect(t, (_, response) => {
    response.writeHead(200, JSON_TYPE).end(JSON.stringify(LAMP));
  });
  await failureOf(whole.stream("watchShelf", { shelf: "a" }).next(), "bad_answer");
});

test("only its own contract can be loaded", () => {
  assert.throws(() => Contract.load("k01.web.v1", shelf), /not the operations of k01\.web\.v1/);
  assert.throws(() => Contract.load("test.shelf.v1", null), TypeError);
  const contract = Contract.load("test.shelf.v1", shelf);
  assert.equal(contract.version, "0.1.0");
  assert.throws(() => contract.operation("paint"), /no operation paint/);
  assert.throws(() => {
    contract.check("Paint", 1, "the paint");
  }, /no schema Paint/);
});

/** Starts a server that gives one answer, and returns a client for it. */
async function connect(
  t: TestContext,
  answer: Listener,
  limits: { readonly timeout?: number; readonly silence?: number } = {},
): Promise<Client<Operations>> {
  const server = createServer((request, response) => {
    void answer(request, response);
  }).listen(0, "127.0.0.1");
  t.after(() => {
    server.closeAllConnections();
    server.close();
  });
  await once(server, "listening");
  const { port } = server.address() as AddressInfo;
  return new Client<Operations>(Contract.load("test.shelf.v1", shelf), {
    base: `http://127.0.0.1:${String(port)}`,
    timeout: 10_000,
    silence: 10_000,
    headers: ({ id }) => ({ "X-Operation": id }),
    ...limits,
  });
}

/** Returns the input of addThing with some parts changed. */
function input(changed: { readonly body?: Operations["addThing"]["input"]["body"] }) {
  return { shelf: "a", "Idempotency-Key": "key-1", body: LAMP, ...changed };
}

/** Returns an event as it is sent. */
function event(name: string, data: unknown): string {
  return `event: ${name}\ndata: ${JSON.stringify(data)}\n\n`;
}

/** Waits for a call to fail, and makes sure that it does so in the right way. */
async function failureOf(
  call: Promise<unknown>,
  kind: FailureKind,
  message?: string,
): Promise<Failure> {
  const error = await call.then(
    () => undefined,
    (thrown: unknown) => thrown,
  );
  assert.ok(error instanceof Failure, `${message ?? kind}: ${String(error)}`);
  assert.equal(error.kind, kind, message);
  return error;
}
