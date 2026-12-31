// The halts at the stand-in for K01. It goes on with them as K14 does (K14 LLD 2, 3.3 and 3.4).

import type { ServerResponse } from "node:http";

import type {
  Halt,
  HaltOrder,
  HaltView,
  K01ApiHaltScopes,
} from "../../src/adapters/k01/generated/k01.api.v1.ts";
import type { Standstill } from "../../src/adapters/k01/generated/k01.web.v1.ts";
import { refuse, say } from "./answers.ts";

/** Milliseconds for the second person. */
const TEN_MINUTES = 600_000;

const OPERATIONS: ReadonlySet<string> = new Set([
  "listHalts",
  "listHaltScopes",
  "getHalt",
  "orderHalt",
  "confirmHalt",
  "releaseHalt",
]);

/** What a person asks for. */
export interface Wish {
  readonly path: string;
  readonly searchParams: URLSearchParams;
  readonly body: unknown;
  /** The key with which K14 takes the same order only once. */
  readonly key: string | undefined;
}

/** The halts, and what the person may do with them. */
export class Brake {
  /** The halts that the person may see, the newest first. */
  halts: Halt[] = [];
  /** What stands still for the person, as the session says it. */
  standstills: Standstill[] = [];
  /** What the person may do. */
  scopes: K01ApiHaltScopes["scopes"] = {
    decided: true,
    order: ["installation", "area", "agent"],
    release: ["installation", "area", "agent"],
  };
  /** Whether answers to orders, confirmations and consents get lost, although all of it is done. */
  losesAnswers = false;
  /** What K01 finds out about what somebody halts. */
  check: NonNullable<HaltView["target_check"]> = "found";
  /** The IDs of the halts that somebody has ordered, by the keys of the orders. */
  readonly ordered = new Map<string, string>();

  /** Tells whether an operation is about halts. */
  knows(operation: string): boolean {
    return OPERATIONS.has(operation);
  }

  /** Answers a person. */
  answer(operation: string, wish: Wish, person: string, response: ServerResponse): void {
    const now = new Date().toISOString();
    if (operation === "listHaltScopes") {
      say(response, { now, scopes: this.scopes });
      return;
    }
    if (operation === "listHalts") {
      this.#list(wish.searchParams, response);
      return;
    }
    if (operation === "orderHalt") {
      const halt = this.#order(wish, person);
      response.statusCode = 201;
      this.#give(response, { now, halt, target_check: this.check });
      return;
    }
    const halt = this.halts.find(({ id }) => wish.path.includes(id));
    if (halt === undefined) {
      refuse(response, "invalid.not_found");
      return;
    }
    if (operation === "getHalt") {
      say(response, { now, halt } satisfies HaltView);
      return;
    }
    const next =
      operation === "confirmHalt"
        ? confirmed(halt, person, wish.body as Seen)
        : released(halt, person, wish.body as Consent);
    if (typeof next === "string") {
      refuse(response, next);
      return;
    }
    this.#keep(next);
    this.#give(response, { now, halt: next });
  }

  /** Halts something, or confirms the same halt of somebody else. */
  #order({ body, key = "" }: Wish, person: string): Halt {
    const before = this.halts.find(({ id }) => id === this.ordered.get(key));
    if (before !== undefined) {
      return before;
    }
    const order = body as HaltOrder;
    const { scope, target, effect, reason } = order;
    const waiting = this.halts.find((each) => each.state === "pending" && each.effect === effect);
    const joined = scope === "installation" && waiting && confirmed(waiting, person, waiting);
    const needsSecond = scope === "installation" && order.review_ref === undefined;
    const halt =
      typeof joined === "object"
        ? joined
        : haltWith(900 + this.ordered.size, {
            scope,
            effect,
            reason,
            authors: [person],
            ...(target !== undefined && { target }),
            ...(needsSecond && { state: "pending", confirm_until: inTime(TEN_MINUTES) }),
          });
    this.ordered.set(key, halt.id);
    this.#keep(halt);
    return halt;
  }

  #keep(halt: Halt): void {
    const isKnown = this.halts.some(({ id }) => id === halt.id);
    this.halts = isKnown
      ? this.halts.map((each) => (each.id === halt.id ? halt : each))
      : [halt, ...this.halts];
  }

  #give(response: ServerResponse, view: HaltView): void {
    if (this.losesAnswers) {
      refuse(response, undefined);
    } else {
      say(response, view);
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

/** Which halt a person has seen. */
interface Seen {
  readonly revision: number;
}

/** What a person says when they end a halt. */
interface Consent extends Seen {
  readonly justification: string;
  readonly observation_minutes?: number;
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
    revision: 1,
    ...changes,
  };
}

/** Returns a time that is some milliseconds away. */
export function inTime(milliseconds: number): string {
  return new Date(Date.now() + milliseconds).toISOString();
}

/** Returns a halt after a second person has confirmed it, or why they cannot. */
function confirmed(halt: Halt, person: string, { revision }: Seen): Halt | string {
  if (halt.state === "active" && halt.authors[1] === person) {
    return halt;
  }
  if (halt.state !== "pending") {
    return "conflict.halt_state";
  }
  if (halt.authors.includes(person)) {
    return "conflict.same_person";
  }
  if (revision !== halt.revision) {
    return "conflict.halt_changed";
  }
  const since = new Date().toISOString();
  return { ...changed(halt), state: "active", since, authors: [...halt.authors, person] };
}

/** Returns a halt after a person has agreed that it ends, or why they cannot. */
function released(halt: Halt, person: string, consent: Consent): Halt | string {
  if (halt.state !== "active" || halt.scope === "system") {
    return "conflict.halt_state";
  }
  const before = halt.release?.approvals ?? [];
  if (before.some(({ author }) => author === person)) {
    return "conflict.same_person";
  }
  if (consent.revision !== halt.revision) {
    return "conflict.halt_changed";
  }
  const { justification, observation_minutes = 15 } = consent;
  const approvals = [
    ...before,
    { author: person, justification, approved: new Date().toISOString() },
  ];
  const minutes = Math.max(observation_minutes, halt.release?.observation_minutes ?? 0);
  if (halt.scope === "installation" && approvals.length < 2) {
    const until = inTime(TEN_MINUTES);
    const release = { approvals, confirm_until: until, observation_minutes: minutes };
    return { ...essenceOf(halt), release };
  }
  return {
    ...changed(halt),
    state: "observation",
    observation_until: inTime(minutes * 60_000),
    release: { approvals, observation_minutes: minutes },
  };
}

/** Returns a halt with the number of its next state. */
function changed(halt: Halt): Halt {
  return { ...essenceOf(halt), revision: halt.revision + 1 };
}

/** Returns what stays the same about a halt whatever happens to it. */
function essenceOf(halt: Halt): Halt {
  const { id, revision, scope, target, effect, reason, state, authors, created, since } = halt;
  const named = target !== undefined && { target };
  const active = since !== undefined && { since };
  return { id, revision, scope, ...named, effect, reason, state, authors, created, ...active };
}
