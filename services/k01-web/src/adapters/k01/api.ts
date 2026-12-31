// The way to everything that people can do at K01 (contract k01.api.v1).

import { Client, Contract, type Options } from "@mycelvion/contract";

import contract from "./generated/k01.api.v1.json" with { type: "json" };
import type { Operations } from "./generated/k01.api.v1.ts";
import { LONGEST_SILENCE, LONGEST_WAIT } from "./times.ts";

/** Calls what people can do at K01. */
export type Api = Client<Operations>;

/** Returns the way to K01. The headers prove that a request comes from this application. */
export function apiAt(base: string, headers: NonNullable<Options["headers"]>): Api {
  return new Client<Operations>(Contract.load("k01.api.v1", contract), {
    base,
    timeout: LONGEST_WAIT,
    silence: LONGEST_SILENCE,
    headers,
  });
}
