// The assistant as K01 offers it (contract k01.api.v1): questions, and what comes of them.

import type { Assistant, Progress } from "../../domain/conversation/conversation.ts";
import { answerOf, claimOf } from "./answers.ts";
import type { Api } from "./api.ts";
import { answered, explained } from "./failures.ts";

/** The assistant as K01 offers it. */
export class K01Assistant implements Assistant {
  readonly #api: Api;
  readonly #language: string | undefined;

  /**
   * The language is the one that the person works in; it counts for the answer when a question does
   * not show its own.
   */
  constructor(api: Api, language: string | undefined) {
    this.#api = api;
    this.#language = language;
  }

  /** Begins a conversation and returns its ID. */
  async begin(signal: AbortSignal): Promise<string> {
    const body = this.#language === undefined ? {} : { language: this.#language };
    const answer = await answered(this.#api.call("startConversation", { body }, signal));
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
      for await (const event of this.#api.stream("ask", input, signal)) {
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
