// The assistant as K01 offers it (contract k01.api.v1): questions, and what comes of them.

import { Client, Contract, type Options } from "@mycelvion/contract";

import type { Assistant, Progress } from "../../domain/conversation/conversation.ts";
import { answerOf, claimOf } from "./answers.ts";
import { answered, explained } from "./failures.ts";
import contract from "./generated/k01.api.v1.json" with { type: "json" };
import type { Operations } from "./generated/k01.api.v1.ts";
import { LONGEST_SILENCE, LONGEST_WAIT } from "./times.ts";

/** The assistant as K01 offers it. */
export class K01Assistant implements Assistant {
  readonly #client: Client<Operations>;
  readonly #language: string | undefined;

  /**
   * The headers prove that a request comes from this application. The language is the one that the
   * person works in; it counts for the answer when a question does not show its own.
   */
  constructor(
    base: string,
    headers: NonNullable<Options["headers"]>,
    language: string | undefined,
  ) {
    this.#client = new Client<Operations>(Contract.load("k01.api.v1", contract), {
      base,
      timeout: LONGEST_WAIT,
      silence: LONGEST_SILENCE,
      headers,
    });
    this.#language = language;
  }

  /** Begins a conversation and returns its ID. */
  async begin(signal: AbortSignal): Promise<string> {
    const body = this.#language === undefined ? {} : { language: this.#language };
    const answer = await answered(this.#client.call("startConversation", { body }, signal));
    return answer.body.id;
  }

  /** Asks a question in a conversation, and returns everything up to the answer. */
  async *ask(
    conversation: string,
    question: string,
    signal: AbortSignal,
  ): AsyncGenerator<Progress, void> {
    const input = { conversation, body: { question, stream: true } };
    try {
      for await (const event of this.#client.stream("ask", input, signal)) {
        switch (event.name) {
          case "status":
            yield { kind: "step", step: event.data.step };
            break;
          case "claim":
            yield { kind: "claim", claim: claimOf(event.data) };
            break;
          case "done":
            yield { kind: "answer", answer: answerOf(event.data) };
            return;
        }
      }
    } catch (thrown) {
      throw explained(thrown);
    }
  }
}
