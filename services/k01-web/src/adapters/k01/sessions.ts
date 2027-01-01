// The session of this browser at K01 (contract k01.web.v1). The browser itself keeps the cookie,
// and no script can read it (K01 LLD part 4, 3).

import { Client, Contract, type Operation } from "@mycelvion/contract";

import type { End, Glance, Session, Sessions } from "../../domain/access/access.ts";
import type { Standstill } from "../../domain/access/standstill.ts";
import { troubleIn } from "../../domain/trouble.ts";
import { answered, keepsSession } from "./failures.ts";
import contract from "./generated/k01.web.v1.json" with { type: "json" };
import type { Operations, Session as Sent } from "./generated/k01.web.v1.ts";
import { clockOf, LONGEST_SILENCE, LONGEST_WAIT } from "./times.ts";

const PROOF = "Mycelvion-CSRF";

/** A question for the session: which one it was, and when. */
interface Question {
  readonly number: number;
  readonly time: number;
}

/** The session of this browser at K01. */
export class K01Sessions implements Sessions {
  readonly #client: Client<Operations>;
  #proof: string | undefined;
  /** How many times the application has asked for a session so far. */
  #questions = 0;
  /** The question that has brought the proof, or the last one before the end of the session. */
  #proven = 0;

  constructor(base: string) {
    this.#client = new Client<Operations>(Contract.load("k01.web.v1", contract), {
      base,
      timeout: LONGEST_WAIT,
      silence: LONGEST_SILENCE,
      headers: this.proof,
    });
  }

  /** Returns the session of this browser. */
  async current(): Promise<Session> {
    const asked = this.#ask();
    const { body } = await answered(this.#client.call("getSession", {}));
    return this.#take(body, asked);
  }

  /** Looks at the session in between. It does not live longer because of that. */
  async glance(): Promise<Glance> {
    const asked = this.#ask();
    const { body } = await answered(this.#client.call("glanceAtSession", {}));
    const { unseen, elsewhere = [] } = body.messages;
    return { session: this.#take(body.session, asked), count: { unseen, elsewhere } };
  }

  /** Goes on with the session, because the person wants to. */
  async goOn(): Promise<Session> {
    const asked = this.#ask();
    const { body } = await answered(this.#client.call("continueSession", {}));
    return this.#take(body, asked);
  }

  /** Goes on with the session in another area of the person. */
  async choose(area: string): Promise<Session> {
    const asked = this.#ask();
    const { body } = await answered(this.#client.call("chooseArea", { body: { area } }));
    return this.#take(body, asked);
  }

  /** Ends the session. */
  async end(): Promise<void> {
    await answered(this.#client.call("signOut", {}));
  }

  /** Ends the session if its time is over. Returns whether there is none any more. */
  async endIfOver(): Promise<boolean> {
    try {
      await answered(this.#client.call("signOut", { only_if_over: true }));
      return true;
    } catch (thrown) {
      const trouble = troubleIn(thrown);
      if (trouble.text === "sign_in") {
        return true;
      }
      if (keepsSession(trouble)) {
        return false;
      }
      throw trouble;
    }
  }

  /** Keeps the proof as it is: an answer that still comes may be about another session. */
  hold(): void {
    this.#proven = this.#questions;
  }

  /** Forgets what is left of a session that has ended. */
  forget(): void {
    this.#proof = undefined;
    this.hold();
  }

  /** Returns the address at which a sign-in begins that ends at a page of this application. */
  signInAddress(page: string, connection: string | undefined): string {
    const named = connection !== undefined && { connection };
    return this.#client.address("signIn", { return_to: page, ...named });
  }

  /** Returns the header with which K01 knows that a request comes from this application. */
  readonly proof = (operation: Operation): Readonly<Record<string, string>> => {
    if (!operation.security.some((way) => way.includes("csrf"))) {
      return {};
    }
    if (this.#proof === undefined) {
      throw new Error(`${operation.id} needs a session`);
    }
    return { [PROOF]: this.#proof };
  };

  #ask(): Question {
    this.#questions += 1;
    return { number: this.#questions, time: Date.now() };
  }

  /**
   * Keeps the proof of a session, and returns the session as the domain knows it. An answer that
   * comes after that to a later question, or after the end, brings no proof back.
   */
  #take(sent: Sent, { number, time }: Question): Session {
    if (number > this.#proven) {
      this.#proof = sent.csrf;
      this.#proven = number;
    }
    const { person, area, areas, connection } = sent;
    const named = connection !== undefined && { connection };
    const halted = haltedIn(sent, time);
    return { person, area, areas, ...named, halted, end: endOf(sent, time) };
  }
}

/**
 * Returns when a session ends. The clock of this device can be wrong, so only the time counts that
 * is left by the clock of K01, from the moment of the question on.
 */
export function endOf(sent: Pick<Sent, "now" | "unused_until" | "ends">, asked: number): End {
  const end = Date.parse(sent.unused_until);
  return {
    at: new Date(asked + end - Date.parse(sent.now)),
    isFinal: end >= Date.parse(sent.ends),
  };
}

/** Returns what stands still for the person. */
export function haltedIn(sent: Pick<Sent, "now" | "halted">, asked: number): Standstill[] {
  const clock = clockOf(sent.now, asked);
  return sent.halted.map(({ scope, area, effect, since }) => ({
    scope,
    area,
    effect,
    since: since === undefined ? undefined : clock(since),
  }));
}
