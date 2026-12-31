// The session of this browser at K01 (contract k01.web.v1). The browser itself keeps the cookie,
// and no script can read it (K01 LLD part 4, 3).

import { Client, Contract, type Operation } from "@mycelvion/contract";

import type { End, Glance, Session, Sessions } from "../../domain/access/access.ts";
import { answered } from "./failures.ts";
import contract from "./generated/k01.web.v1.json" with { type: "json" };
import type { Operations, Session as Sent } from "./generated/k01.web.v1.ts";
import { LONGEST_SILENCE, LONGEST_WAIT } from "./times.ts";

const PROOF = "Mycelvion-CSRF";

/** The session of this browser at K01. */
export class K01Sessions implements Sessions {
  readonly #client: Client<Operations>;
  #proof: string | undefined;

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
    const asked = Date.now();
    const { body } = await answered(this.#client.call("getSession", {}));
    return this.#take(body, asked);
  }

  /** Looks at the session in between. It does not live longer because of that. */
  async glance(): Promise<Glance> {
    const asked = Date.now();
    const { body } = await answered(this.#client.call("glanceAtSession", {}));
    const { unseen, elsewhere = [] } = body.messages;
    return { session: this.#take(body.session, asked), count: { unseen, elsewhere } };
  }

  /** Goes on with the session, because the person wants to. */
  async goOn(): Promise<Session> {
    const asked = Date.now();
    const { body } = await answered(this.#client.call("continueSession", {}));
    return this.#take(body, asked);
  }

  /** Ends the session. */
  async end(): Promise<void> {
    await answered(this.#client.call("signOut", {}));
  }

  /** Forgets what is left of a session that has ended. */
  forget(): void {
    this.#proof = undefined;
  }

  /** Returns the address at which a sign-in begins that ends at a page of this application. */
  signInAddress(page: string): string {
    return this.#client.address("signIn", { return_to: page });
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

  /** Keeps the proof of a session, and returns the session as the domain knows it. */
  #take(sent: Sent, asked: number): Session {
    this.#proof = sent.csrf;
    const { person, area, areas } = sent;
    return { person, area, areas, end: endOf(sent, asked) };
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
