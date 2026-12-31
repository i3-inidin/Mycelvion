// The questions that people have asked at the stand-in for K01. A test takes one after the other
// and says what K05 would say, at the moment at which it wants it.

import { once } from "node:events";
import type { ServerResponse } from "node:http";

import type { Answer, Claim, Progress } from "../../src/adapters/k01/generated/k01.api.v1.ts";

/** What a stream with an answer can hold. */
interface Events {
  readonly status: Progress;
  readonly claim: Claim;
  readonly done: Answer;
  readonly error: object;
}

/** A question that somebody has asked, and the way to them. */
export class Asked {
  /** The words of the person. */
  readonly question: string;
  readonly #response: ServerResponse;

  constructor(question: string, response: ServerResponse) {
    this.question = question;
    this.#response = response;
    response.writeHead(200, { "Content-Type": "text/event-stream" });
    response.flushHeaders();
  }

  /** Sends an event. */
  send<Name extends keyof Events>(name: Name, data: Events[Name]): void {
    this.#response.write(`event: ${name}\ndata: ${JSON.stringify(data)}\n\n`);
  }

  /** Sends what everybody waits for, and ends the stream. */
  finish<Name extends "done" | "error">(name: Name, data: Events[Name]): void {
    this.send(name, data);
    this.#response.end();
  }

  /** Waits until the person has gone. */
  async left(): Promise<void> {
    if (!this.#response.closed) {
      await once(this.#response, "close");
    }
  }
}

/** Where questions wait for a test. */
export class Desk {
  readonly #asked: Asked[] = [];
  readonly #waiting: ((asked: Asked) => void)[] = [];

  /** Takes a question from K01. */
  take({ question }: { readonly question: string }, response: ServerResponse): void {
    const asked = new Asked(question, response);
    const waiting = this.#waiting.shift();
    if (waiting === undefined) {
      this.#asked.push(asked);
    } else {
      waiting(asked);
    }
  }

  /** Returns the next question; waits if nobody has asked one yet. */
  next(): Promise<Asked> {
    const asked = this.#asked.shift();
    return asked === undefined
      ? new Promise((resolve) => this.#waiting.push(resolve))
      : Promise.resolve(asked);
  }
}
