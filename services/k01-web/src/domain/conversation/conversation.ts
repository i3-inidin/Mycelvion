// A conversation with the assistant: one question after the other (K05 LLD 2.6 and 3).

import type { Whereabouts } from "../access/whereabouts.ts";
import { Changing } from "../changing.ts";
import { type Trouble, troubleIn } from "../trouble.ts";
import type { Answer, Claim } from "./answer.ts";

/** What the assistant does at the moment. */
export type Step = "planning" | "retrieval" | "composition";

/** What comes while the assistant works on a question. The answer is the last one. */
export type Progress =
  | { readonly kind: "step"; readonly step: Step }
  | { readonly kind: "claim"; readonly claim: Claim }
  | { readonly kind: "answer"; readonly answer: Answer };

/** What K01 does for this part. Whatever does not work is a Trouble. */
export interface Assistant {
  /** Begins a conversation and returns its ID. */
  begin(signal: AbortSignal): Promise<string>;
  /** Asks a question in a conversation, and returns everything up to the answer. */
  ask(conversation: string, question: string, signal: AbortSignal): AsyncIterable<Progress>;
}

/** A question on which the assistant works. */
export interface OpenQuestion {
  readonly question: string;
  /** Undefined until the assistant has begun; waiting as long as the question is not sent. */
  readonly step: Step | "waiting" | undefined;
  /** What the assistant has checked so far. Only the answer counts; it can say something else. */
  readonly claims: readonly Claim[];
}

/** What there is to show. */
export interface ConversationState {
  /** The answers, oldest first. */
  readonly answers: readonly Answer[];
  /** The question in work. */
  readonly open?: OpenQuestion;
  /** Why the last question has no answer: the person has stopped it, or something did not work. */
  readonly ended?: "stopped" | Trouble;
}

/** A conversation of the person who is signed in. */
export class Conversation {
  /** What there is to show now. */
  readonly state = new Changing<ConversationState>({ answers: [] });
  readonly #assistant: Assistant;
  readonly #whereabouts: Whereabouts;
  #id: string | undefined;
  #work: AbortController | undefined;

  constructor(assistant: Assistant, whereabouts: Whereabouts) {
    this.#assistant = assistant;
    this.#whereabouts = whereabouts;
  }

  /**
   * Asks a question, unless another one is in work. Returns whether it is settled, so that nobody
   * has to ask it again. Without an answer, nothing is left of what had come before (I-03).
   */
  async ask(question: string): Promise<boolean> {
    if (this.#work !== undefined) {
      return false;
    }
    const work = new AbortController();
    this.#work = work;
    const { answers } = this.state.now();
    try {
      const answer = await this.#answered(question, work.signal);
      this.state.set({ answers: [...answers, answer] });
      return answer.outcome.kind !== "unavailable";
    } catch (thrown) {
      const isStopped = work.signal.aborted && thrown === work.signal.reason;
      this.state.set({ answers, ended: isStopped ? "stopped" : troubleIn(thrown) });
      return false;
    } finally {
      this.#work = undefined;
    }
  }

  /** Ends the question in work, if there is one. */
  stop(): void {
    this.#work?.abort();
  }

  /** Waits for the answer and shows meanwhile what is there. */
  async #answered(question: string, signal: AbortSignal): Promise<Answer> {
    const { answers } = this.state.now();
    let open: OpenQuestion = { question, step: undefined, claims: [] };
    this.state.set({ answers, open });
    await this.#holdBack(open, signal);
    if (this.#id === undefined) {
      this.#id = await this.#assistant.begin(signal);
      await this.#holdBack(open, signal);
    }
    for await (const progress of this.#assistant.ask(this.#id, question, signal)) {
      if (progress.kind === "answer") {
        return progress.answer;
      }
      open =
        progress.kind === "step"
          ? { ...open, step: progress.step }
          : { ...open, claims: [...open.claims, progress.claim] };
      this.state.set({ answers, open });
    }
    throw new Error("the assistant has ended without an answer");
  }

  /** Waits until it is known that a question would come to the area in which it belongs (I-15). */
  async #holdBack(open: OpenQuestion, signal: AbortSignal): Promise<void> {
    if (this.#whereabouts.isKnown()) {
      return;
    }
    const { answers } = this.state.now();
    this.state.set({ answers, open: { ...open, step: "waiting" } });
    await this.#whereabouts.whenKnown(signal);
    this.state.set({ answers, open });
  }
}
