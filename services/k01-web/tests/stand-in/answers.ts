// The forms in which the stand-in for K01 answers.

import type { ServerResponse } from "node:http";

import { Catalogue } from "@mycelvion/problem";

import errors from "../../src/adapters/k01/generated/k01.errors.v1.json" with { type: "json" };

const CATALOGUE = Catalogue.load("k01", errors);

/** Leads the browser to another address. */
export function lead(response: ServerResponse, address: string): void {
  response.writeHead(303, { Location: address }).end();
}

/** Answers with JSON. */
export function say(response: ServerResponse, body: object): void {
  response.setHeader("Content-Type", "application/json");
  response.end(JSON.stringify(body));
}

/** Returns an error of the catalogue. */
export function problem(code: string): { readonly status: number } {
  return CATALOGUE.create(code).body;
}

/** Answers with an error of the catalogue, or ends the connection. */
export function refuse(response: ServerResponse, code: string | undefined): void {
  if (code === undefined) {
    response.destroy();
    return;
  }
  const body = problem(code);
  response.setHeader("Content-Type", "application/problem+json");
  response.writeHead(body.status).end(JSON.stringify(body));
}
