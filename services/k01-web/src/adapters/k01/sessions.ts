// The session of this browser at K01 (contract k01.web.v1). The browser itself keeps the cookie,
// and no script can read it (K01 LLD part 4, 3).

import { Client, Contract, type Operation } from "@mycelvion/contract";

import type { Session, Sessions } from "../../domain/access/access.ts";
import { answered } from "./failures.ts";
import contract from "./generated/k01.web.v1.json" with { type: "json" };
import type { Operations } from "./generated/k01.web.v1.ts";

const PROOF = "Mycelvion-CSRF";
/** Milliseconds for an answer. K01 gives up earlier, so its own error comes first. */
const LONGEST_WAIT = 30_000;

/** The session of this browser at K01. */
export class K01Sessions implements Sessions {
  readonly #client: Client<Operations>;
  #proof: string | undefined;

  constructor(base: string) {
    this.#client = new Client<Operations>(Contract.load("k01.web.v1", contract), {
      base,
      timeout: LONGEST_WAIT,
      silence: LONGEST_WAIT,
      headers: this.proof,
    });
  }

  /** Returns the session of this browser. */
  async current(): Promise<Session> {
    const { body } = await answered(this.#client.call("getSession", {}));
    this.#proof = body.csrf;
    return { area: body.area, areas: body.areas };
  }

  /** Ends the session. */
  async end(): Promise<void> {
    await answered(this.#client.call("signOut", {}));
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
}
