// How an order gets to K14, also when an answer is lost on the way (K14 LLD 3.2).

import { Changing } from "../changing.ts";
import { type Trouble, troubleIn, type TroubleText } from "../trouble.ts";
import type { Halt } from "./halt.ts";
import type { Ordered } from "./halts.ts";
import type { Order } from "./order.ts";

/** After these nobody knows whether K14 has taken the order. */
const UNSURE: ReadonlySet<TroubleText> = new Set([
  "no_connection",
  "halts_unknown",
  "reload",
  "being_looked_at",
]);

/** How it stands with the order of the person. */
export type OrderState =
  | { readonly kind: "none" }
  | { readonly kind: "sending" }
  | {
      readonly kind: "failed";
      readonly trouble: Trouble;
      /** Whether nobody knows if the halt is in force all the same. */
      readonly isUncertain: boolean;
    }
  | ({ readonly kind: "done" } & Ordered);

/** What becomes of an order. */
export interface Ways {
  /** Sends an order. With the same key K14 takes it only once. */
  readonly send: (order: Order, key: string) => Promise<Ordered>;
  /** Learns of the halt that has come of it. */
  readonly take: (halt: Halt) => void;
}

/** What has gone out and has not worked yet. */
interface Sent {
  readonly content: string;
  readonly key: string;
  /**
   * Whether an answer was lost. It stays so when a repeat is refused: the refusal does not say what
   * became of the first one.
   */
  isUncertain: boolean;
}

/** The order of a person. It is sent again only when they want it. */
export class Ordering {
  /** How it stands. */
  readonly state = new Changing<OrderState>({ kind: "none" });
  readonly #ways: Ways;
  /** What was sent last and has not worked yet. */
  #sent: Sent | undefined;

  constructor(ways: Ways) {
    this.#ways = ways;
  }

  /**
   * Halts something. If the same order has been sent before without success, it goes out with the
   * same key: K14 can have taken it although the answer was lost.
   */
  async send(order: Order): Promise<void> {
    if (this.state.now().kind === "sending") {
      return;
    }
    this.state.set({ kind: "sending" });
    const content = JSON.stringify(order);
    if (this.#sent?.content !== content) {
      this.#sent = { content, key: crypto.randomUUID(), isUncertain: false };
    }
    const sent = this.#sent;
    try {
      const ordered = await this.#ways.send(order, sent.key);
      this.#sent = undefined;
      this.#ways.take(ordered.halt);
      this.state.set({ kind: "done", ...ordered });
    } catch (thrown) {
      const trouble = troubleIn(thrown);
      sent.isUncertain ||= UNSURE.has(trouble.text);
      this.state.set({ kind: "failed", trouble, isUncertain: sent.isUncertain });
    }
  }

  /** The person has read what has become of the order. */
  forget(): void {
    if (this.state.now().kind === "done") {
      this.state.set({ kind: "none" });
    }
  }
}
