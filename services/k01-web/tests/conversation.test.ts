// Tests how questions and answers follow each other.

import assert from "node:assert/strict";
import { test } from "node:test";

import type { Answer, Claim, Outcome } from "../src/domain/conversation/answer.ts";
import {
  type Assistant,
  Conversation,
  type ConversationState,
  type Progress,
} from "../src/domain/conversation/conversation.ts";
import { Trouble } from "../src/domain/trouble.ts";

const PLANNING: Progress = { kind: "step", step: "planning" };
const COMPOSITION: Progress = { kind: "step", step: "composition" };
const CLAIM: Claim = { text: "The contract runs until March.", sources: [] };
const ANSWERED: Outcome = {
  kind: "answered",
  claims: [CLAIM],
  status: "reviewed",
  differing: [],
  removed: 0,
  withheld: 0,
};

/** What happens to a question: something comes, it fails, or somebody else does something. */
type Act = Progress | Error | (() => void);

/** An assistant that does what a test has written down for each question, one after the other. */
class FakeAssistant implements Assistant {
  /** The conversation and the text of every question. */
  readonly asked: [string, string][] = [];
  readonly #script: (readonly Act[])[];
  #begun = 0;

  constructor(...script: (readonly Act[])[]) {
    this.#script = script;
  }

  begin(): Promise<string> {
    this.#begun += 1;
    return Promise.resolve(`conversation-${String(this.#begun)}`);
  }

  async *ask(conversation: string, question: string, signal: AbortSignal) {
    this.asked.push([conversation, question]);
    for (const act of this.#script.shift() ?? []) {
      await Promise.resolve();
      signal.throwIfAborted();
      if (act instanceof Error) {
        throw act;
      }
      if (typeof act === "function") {
        act();
      } else {
        yield act;
      }
    }
    signal.throwIfAborted();
  }
}

test("a person sees how an answer comes about, and then the answer", async () => {
  const answer = answerTo("When does it end?", ANSWERED);
  const conversation = new Conversation(
    new FakeAssistant([PLANNING, COMPOSITION, { kind: "claim", claim: CLAIM }, done(answer)]),
  );
  const seen: ConversationState[] = [];
  conversation.state.follow(() => {
    seen.push(conversation.state.now());
  });
  assert.equal(await conversation.ask("When does it end?"), true);
  assert.deepEqual(
    seen.map(({ open }) => [open?.question, open?.step, open?.claims.length]),
    [
      ["When does it end?", undefined, 0],
      ["When does it end?", "planning", 0],
      ["When does it end?", "composition", 0],
      ["When does it end?", "composition", 1],
      [undefined, undefined, undefined],
    ],
  );
  assert.deepEqual(conversation.state.now(), { answers: [answer] });
});

test("further questions belong to the same conversation", async () => {
  const first = answerTo("What?", ANSWERED);
  const nothing: Outcome = { kind: "abstained", reason: "no_evidence", conflicting: [] };
  const second = answerTo("And why?", nothing);
  const assistant = new FakeAssistant([done(first)], [done(second)]);
  const conversation = new Conversation(assistant);
  await conversation.ask("What?");
  assert.equal(await conversation.ask("And why?"), true);
  assert.deepEqual(conversation.state.now(), { answers: [first, second] });
  assert.deepEqual(assistant.asked, [
    ["conversation-1", "What?"],
    ["conversation-1", "And why?"],
  ]);
});

test("without an answer nothing is left of what had come before", async () => {
  const trouble = new Trouble("paused", "run-1", new Error("halted"));
  const before = answerTo("What?", ANSWERED);
  const conversation = new Conversation(
    new FakeAssistant([done(before)], [{ kind: "claim", claim: CLAIM }, trouble]),
  );
  await conversation.ask("What?");
  assert.equal(await conversation.ask("And why?"), false);
  assert.deepEqual(conversation.state.now(), { answers: [before], ended: trouble });
});

test("a question whose answer nobody could find out is not settled", async () => {
  const answer = answerTo("What?", { kind: "unavailable", missing: "model" });
  const conversation = new Conversation(new FakeAssistant([done(answer)]));
  assert.equal(await conversation.ask("What?"), false);
  assert.deepEqual(conversation.state.now(), { answers: [answer] });
});

test("a person can stop a question, and ask again", async () => {
  const answer = answerTo("What?", ANSWERED);
  const stop = (): void => {
    conversation.stop();
  };
  const conversation = new Conversation(
    new FakeAssistant([PLANNING, stop, COMPOSITION, done(answer)], [done(answer)]),
  );
  assert.equal(await conversation.ask("What?"), false);
  assert.deepEqual(conversation.state.now(), { answers: [], ended: "stopped" });
  assert.equal(await conversation.ask("What?"), true);
  stop();
  assert.deepEqual(conversation.state.now(), { answers: [answer] });
});

test("there is one question at a time", async () => {
  const assistant = new FakeAssistant([done(answerTo("What?", ANSWERED))]);
  const conversation = new Conversation(assistant);
  const settled = await Promise.all([conversation.ask("What?"), conversation.ask("What?")]);
  assert.deepEqual(settled, [true, false]);
  assert.equal(assistant.asked.length, 1);
});

test("a fault of the program is none of the texts for people", async () => {
  const fault = new TypeError("no such thing");
  const broken = new Conversation(new FakeAssistant([PLANNING, fault]));
  await assert.rejects(broken.ask("What?"), fault);
  const silent = new Conversation(new FakeAssistant([PLANNING]));
  await assert.rejects(silent.ask("What?"), /ended without an answer/);
});

function done(answer: Answer): Progress {
  return { kind: "answer", answer };
}

function answerTo(question: string, outcome: Outcome): Answer {
  return {
    id: `answer to ${question}`,
    question,
    outcome,
    removedContradictions: 0,
    withheldContradictions: 0,
    silent: undefined,
    memory: undefined,
    remembered: [],
    evidence: 7,
  };
}
