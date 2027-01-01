// The way to everything that people can do at K01 (contract k01.api.v1).

import { Client, Contract, type Options } from "@mycelvion/contract";

import contract from "./generated/k01.api.v1.json" with { type: "json" };
import type { Operations } from "./generated/k01.api.v1.ts";
import { LONGEST_SILENCE, LONGEST_WAIT } from "./times.ts";

/** The statuses with which K01 says that there is no session, and that something is halted. */
const NEWS: ReadonlySet<number> = new Set([401, 503]);

/** Calls what people can do at K01. */
export type Api = Client<Operations>;

/**
 * Returns the way to K01. The headers prove that a request comes from this application. The last
 * function is called when K01 knows of no session any more, or cannot do something because it may
 * be halted: the session then says more about it.
 */
export function apiAt(
  base: string,
  headers: NonNullable<Options["headers"]>,
  whenNews: () => void,
): Api {
  return new Client<Operations>(Contract.load("k01.api.v1", contract), {
    base,
    timeout: LONGEST_WAIT,
    silence: LONGEST_SILENCE,
    headers,
    send: async (request) => {
      const response = await fetch(request);
      if (NEWS.has(response.status)) {
        whenNews();
      }
      return response;
    },
  });
}
