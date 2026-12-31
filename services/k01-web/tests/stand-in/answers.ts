// The forms in which the stand-in for K01 answers.

import type { ServerResponse } from "node:http";

import { Catalogue } from "@mycelvion/problem";

import errors from "../../src/adapters/k01/generated/k01.errors.v1.json" with { type: "json" };

const CATALOGUE = Catalogue.load("k01", errors);

/** The headers that K01 gives to every answer at the outer door. */
export const PROTECTION = {
  "Content-Security-Policy": [
    "default-src 'self'",
    "base-uri 'none'",
    "form-action 'self'",
    "frame-ancestors 'none'",
    "object-src 'none'",
  ].join("; "),
  "Cross-Origin-Opener-Policy": "same-origin",
  "Cross-Origin-Resource-Policy": "same-origin",
  "Referrer-Policy": "no-referrer",
  "X-Content-Type-Options": "nosniff",
};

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

/** Returns the link on a page of another site: an IDM, or a portal that names a connection. */
export function linkOfOthers(
  address: string,
  path: string,
  connection: string | null,
): string | undefined {
  if (path === "/portal") {
    return `<a href="${address}/sign-in?connection=${connection ?? ""}">Mycelvion</a>`;
  }
  if (path === "/idm") {
    const back = `${address}/signed-in?state=1&amp;iss=https:%2F%2Fidm.example&amp;code=1`;
    return `<p>IDM: ${connection ?? "the first one"}</p><a href="${back}">Go on</a>`;
  }
  return undefined;
}
