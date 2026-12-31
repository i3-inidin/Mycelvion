// Tests how a stream becomes events, wherever the network cuts it.

import assert from "node:assert/strict";
import { test } from "node:test";

import { messagesOf } from "../src/events.ts";
import { Fault } from "../src/index.ts";

const STREAM = [
  ": hello\r\n\r\nevent: note\r\ndata: first\r\n\r\n", // lines may end in either way
  "event: forgotten\n\n", // without data there is no event, and its name is not that of the next
  'id: 7\ndata:{\ndata: "text": "a\u2028b"}\nretry\n\n',
  "event: note\ndata: cut off\n",
].join("");

test("the events are the same wherever the parts end", async () => {
  for (let size = 1; size <= STREAM.length; size += 1) {
    assert.deepEqual(await eventsIn(STREAM, size), [
      { name: "note", data: "first" },
      { name: "", data: '{\n"text": "a\u2028b"}' },
    ]);
  }
});

test("an event has a limit, with and without lines", async () => {
  const million = "x".repeat(1024 * 1024);
  for (const text of [`data: ${million}\n`.repeat(5), `data: ${million.repeat(5)}`]) {
    await assert.rejects(eventsIn(text, million.length), Fault);
  }
});

/** Returns the events in a text that comes in parts of the same size. */
async function eventsIn(text: string, size: number): Promise<object[]> {
  const events = [];
  for await (const event of messagesOf(partsOf(text, size))) {
    events.push(event);
  }
  return events;
}

/** Returns a text in parts of the same size. */
async function* partsOf(text: string, size: number): AsyncGenerator<string> {
  for (let start = 0; start < text.length; start += size) {
    yield await Promise.resolve(text.slice(start, start + size));
  }
}
