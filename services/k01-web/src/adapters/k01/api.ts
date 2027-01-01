// The way to everything that people can do at K01 (contract k01.api.v1).

import { Client, Contract, type Operation, type Options } from "@mycelvion/contract";

import contract from "./generated/k01.api.v1.json" with { type: "json" };
import type { Operations } from "./generated/k01.api.v1.ts";
import { LONGEST_SILENCE, LONGEST_WAIT } from "./times.ts";

/** Says for which area a request is meant (K01 LLD part 4, 3.2). */
const AREA = "Mycelvion-Area";

/** The statuses with which K01 says that there is no session, and that something is halted. */
const NEWS: ReadonlySet<number> = new Set([401, 503]);

/** The status with which K01 says, among other things, that the session is in another area. */
const CONFLICT = 409;

/** Calls what people can do at K01. */
export type Api = Client<Operations>;

/** The page from which requests come. */
export interface Origin {
  /** Returns the headers that prove that a request comes from this application. */
  readonly proof: NonNullable<Options["headers"]>;
  /** Returns the area that the page shows. K01 takes no request for another one. */
  readonly area: () => string;
}

/**
 * Returns the way to K01. The last function is called when K01 has said something by which the
 * session may not be any more what the page shows.
 */
export function apiAt(base: string, { proof, area }: Origin, whenNews: () => void): Api {
  return new Client<Operations>(Contract.load("k01.api.v1", contract), {
    base,
    timeout: LONGEST_WAIT,
    silence: LONGEST_SILENCE,
    headers: (operation) => ({
      ...proof(operation),
      ...(hasArea(operation) && { [AREA]: area() }),
    }),
    send: async (request) => {
      const response = await fetch(request);
      if (NEWS.has(response.status) || isAboutArea(request, response)) {
        whenNews();
      }
      return response;
    },
  });
}

/**
 * Tells whether an answer can mean that the session is in another area by now. About a halt it never
 * does: a look would only take away the page that says why an order was refused.
 */
function isAboutArea({ headers }: Request, { status }: Response): boolean {
  return status === CONFLICT && headers.has(AREA);
}

/** Tells whether an operation is about something in an area. Those for halts work in every one. */
function hasArea({ parameters }: Operation): boolean {
  return parameters.some(({ name }) => name === AREA);
}
