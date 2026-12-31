// The halts as K01 has them from K14 (contract k01.api.v1).

import type { Halt, Release, Return, Rights } from "../../domain/halts/halt.ts";
import type { Halts, Ordered, Page } from "../../domain/halts/halts.ts";
import type { Order } from "../../domain/halts/order.ts";
import type { Consent } from "../../domain/halts/release.ts";
import { Trouble } from "../../domain/trouble.ts";
import type { Api } from "./api.ts";
import { answered, isMissing } from "./failures.ts";
import type { Halt as Sent, HaltOrder, HaltView } from "./generated/k01.api.v1.ts";

/** How many halts come at once: as many as the contract allows. */
const LIMIT = 200;

/** Returns a time of K01 by the clock of this device. */
type Clock = (time: string) => Date;

/** The halts as K01 has them from K14. */
export class K01Halts implements Halts {
  readonly #api: Api;

  constructor(api: Api) {
    this.#api = api;
  }

  /** Returns what the person may do. */
  async rights(): Promise<Rights> {
    const { body } = await answered(this.#api.call("listHaltScopes", {}));
    const { decided, order, release } = body.scopes;
    return { isDecided: decided, order, release };
  }

  /**
   * Returns the newest halts that the person may see, or those that follow one of them. If that one
   * is gone, there is no page.
   */
  async list(before?: string): Promise<Page | undefined> {
    const asked = Date.now();
    const input = { limit: LIMIT, ...(before !== undefined && { before }) };
    try {
      const { body } = await answered(this.#api.call("listHalts", input));
      const clock = clockOf(body.now, asked);
      return {
        halts: body.halts.map((halt) => haltOf(halt, clock)),
        isLast: body.halts.length < LIMIT,
      };
    } catch (thrown) {
      if (before !== undefined && thrown instanceof Trouble && isMissing(thrown)) {
        return undefined;
      }
      throw thrown;
    }
  }

  /** Returns one halt as it is now. */
  async read(halt: string): Promise<Halt> {
    const asked = Date.now();
    const { body } = await answered(this.#api.call("getHalt", { halt }));
    return viewed(body, asked);
  }

  /** Halts something. The same order with the same key is taken only once. */
  async order(order: Order, key: string): Promise<Ordered> {
    const asked = Date.now();
    const input = { "Idempotency-Key": key, body: sentOf(order) };
    const { body } = await answered(this.#api.call("orderHalt", input));
    return { halt: viewed(body, asked), check: body.target_check ?? "not_checked" };
  }

  /** Confirms a halt of the installation as the second person, as they have seen it. */
  async confirm({ id: halt, revision }: Halt): Promise<Halt> {
    const asked = Date.now();
    const { body } = await answered(this.#api.call("confirmHalt", { halt, body: { revision } }));
    return viewed(body, asked);
  }

  /** Agrees that a halt ends, as the person has seen it. */
  async release({ id: halt, revision }: Halt, consent: Consent): Promise<Halt> {
    const asked = Date.now();
    const { justification, minutes } = consent;
    const sent = {
      revision,
      justification,
      ...(minutes !== undefined && { observation_minutes: minutes }),
    };
    const { body } = await answered(this.#api.call("releaseHalt", { halt, body: sent }));
    return viewed(body, asked);
  }
}

/** Returns an order as K01 takes it. Which scope has a target, the domain has made sure of. */
export function sentOf({ scope, target, effect, reason, text, review }: Order): HaltOrder {
  return {
    scope,
    ...(target !== undefined && { target }),
    effect,
    reason: { code: reason, ...(text !== undefined && { text }) },
    ...(review !== undefined && { review_ref: review }),
  } as HaltOrder;
}

/** Returns the halt of an answer. */
function viewed({ now, halt }: HaltView, asked: number): Halt {
  return haltOf(halt, clockOf(now, asked));
}

/**
 * Returns what makes times of K01 into times of this device. Its clock can be wrong, and then a
 * person would see that ten minutes are over that are not. A time that is still to come never
 * looks later than it is, because the answer needed a moment.
 */
export function clockOf(now: string, asked: number): Clock {
  const shift = asked - Date.parse(now);
  return (time) => new Date(Date.parse(time) + shift);
}

/** Returns a halt as the domain knows it. */
export function haltOf(sent: Sent, clock: Clock): Halt {
  const { id, revision, scope, target, effect, reason, state, authors } = sent;
  const { release, returned, follow_ups = [] } = sent;
  const at = (time: string | undefined) => (time === undefined ? undefined : clock(time));
  return {
    id,
    revision,
    scope,
    target,
    effect,
    reason: reason.code,
    text: reason.text,
    review: sent.review_ref,
    state,
    authors,
    created: clock(sent.created),
    since: at(sent.since),
    returned: returned && returnOf(returned),
    confirmUntil: at(sent.confirm_until),
    observationUntil: at(sent.observation_until),
    ended: at(sent.released),
    release: release && releaseOf(release, clock),
    followUps: follow_ups.map(({ component, done }) => ({ component, done: at(done) })),
  };
}

function returnOf({ cause, halt, dimension, subject }: NonNullable<Sent["returned"]>): Return {
  return { cause, halt, dimension, subject };
}

function releaseOf(sent: NonNullable<Sent["release"]>, clock: Clock): Release {
  const { approvals, confirm_until, observation_minutes } = sent;
  return {
    approvals: approvals.map(({ author, justification, approved }) => ({
      author,
      justification,
      time: clock(approved),
    })),
    until: confirm_until === undefined ? undefined : clock(confirm_until),
    minutes: observation_minutes,
  };
}
