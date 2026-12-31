// The halts at the stand-in for K01.

import type { ServerResponse } from "node:http";

import type { Halt, K01ApiHaltScopes } from "../../src/adapters/k01/generated/k01.api.v1.ts";
import { refuse, say } from "./answers.ts";

const OPERATIONS: ReadonlySet<string> = new Set(["listHalts", "listHaltScopes"]);

/** The halts, and what the person may do with them. */
export class Brake {
  /** The halts that the person may see, the newest first. */
  halts: Halt[] = [];
  /** What the person may do. */
  scopes: K01ApiHaltScopes["scopes"] = {
    decided: true,
    order: ["installation", "area", "agent"],
    release: ["installation", "area", "agent"],
  };

  /** Tells whether an operation is about halts. */
  knows(operation: string): boolean {
    return OPERATIONS.has(operation);
  }

  /** Answers a person. */
  answer(operation: string, query: URLSearchParams, response: ServerResponse): void {
    if (operation === "listHaltScopes") {
      say(response, { now: new Date().toISOString(), scopes: this.scopes });
    } else {
      this.#list(query, response);
    }
  }

  /** Gives a page of the halts, unless the one is gone after which it begins. */
  #list(query: URLSearchParams, response: ServerResponse): void {
    const before = query.get("before");
    const start = before === null ? 0 : this.halts.findIndex(({ id }) => id === before) + 1;
    if (before !== null && start === 0) {
      refuse(response, "invalid.not_found");
      return;
    }
    const end = start + Number(query.get("limit") ?? 100);
    say(response, { now: new Date().toISOString(), halts: this.halts.slice(start, end) });
  }
}

/** Returns a halt of an agent that is in force, with whatever a test wants to be different. */
export function haltWith(number: number, changes: Partial<Halt> = {}): Halt {
  return {
    id: `019b7000-0000-7000-8000-${String(number).padStart(12, "0")}`,
    scope: "agent",
    ...(changes.scope === undefined && { target: `a-${"1".repeat(26)}` }),
    effect: "stop",
    reason: { code: "incident", text: "It writes to customers." },
    state: "active",
    authors: [`p-${"2".repeat(26)}`],
    created: new Date().toISOString(),
    ...changes,
  };
}

/** Returns a time that is some milliseconds away. */
export function inTime(milliseconds: number): string {
  return new Date(Date.now() + milliseconds).toISOString();
}
