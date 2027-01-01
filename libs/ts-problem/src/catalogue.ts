// The error catalogue of a component (ADR-0042, 2; contracts/error-catalogue.schema.yaml).

import {
  type Fields,
  faultyField,
  isCount,
  isFlag,
  isLike,
  isOneOf,
  isOptional,
  isText,
} from "./fields.ts";
import reasons from "./generated/errors.reasons.v1.json" with { type: "json" };
import {
  type EvidenceRef,
  type Hop,
  type Kept,
  type Origin,
  Problem,
  PROBLEM_CLASSES,
  type ProblemClass,
} from "./problem.ts";

/** What a caller can do with an error (ADR-0042, 4); none of it invents a result. */
export const REACTIONS = ["abort", "halt", "wait_once", "queue", "person"] as const;

/** What a caller does with an error; each code names exactly one. */
export type Reaction = (typeof REACTIONS)[number];

/** The keys of the texts that a person reads. */
export const PERSON_MESSAGES = [
  "not_allowed",
  "another_person",
  "check_input",
  "paused",
  "try_again_later",
  "queued",
  "being_looked_at",
  "not_available_yet",
  "changed_meanwhile",
  "sign_in",
  "not_supported",
] as const;

/** The key of the text that a person reads. */
export type PersonMessage = (typeof PERSON_MESSAGES)[number];

/** What K15 can do with an error. */
export const ALERTS = ["none", "warning", "page"] as const;

/** What K15 does with an error. */
export type Alert = (typeof ALERTS)[number];

/** What a catalogue says about one code; the names of the fields are those of the contract. */
export interface Entry {
  /** The code without the number of the component: <class>.<reason>. */
  readonly code: string;
  readonly status: number;
  readonly title: string;
  readonly retryable?: boolean;
  readonly reaction: Reaction;
  readonly wait_ms?: number;
  readonly person_message: PersonMessage;
  readonly admin_message: string;
  readonly alert: Alert;
  readonly evidence?: boolean;
}

/** The answer of a provider that is the reason for an error. */
export interface Received {
  readonly component: string;
  readonly operation: string;
  readonly problem: Problem;
}

/** The optional parts of a new problem. */
export interface Details extends Kept {
  /** A text for the caller: no content, no names, and never the reason of a denial. */
  readonly detail?: string;
  /** The entry of the evidence chain that records the error. */
  readonly evidence?: EvidenceRef;
  /** The answer that is the reason for the new problem; its origin is kept. */
  readonly received?: Received;
}

const ENTRY: Fields<Entry> = {
  code: isLike(new RegExp(`^(${PROBLEM_CLASSES.join("|")})\\.[a-z0-9_]+$`)),
  status: isCount,
  title: isText,
  retryable: isOptional(isFlag),
  reaction: isOneOf(REACTIONS),
  wait_ms: isOptional(isCount),
  person_message: isOneOf(PERSON_MESSAGES),
  admin_message: isText,
  alert: isOneOf(ALERTS),
  evidence: isOptional(isFlag),
};

/** The shared reason for an error that nobody named; every catalogue has it. */
const UNEXPECTED = "internal.unexpected";

/** The longest chain; a longer one means that components call in a circle (common.yaml). */
const MOST_HOPS = 16;

/** The errors that one component can answer with. */
export class Catalogue {
  /** The number of the component, e.g. k01. */
  readonly component: string;
  readonly #entries: ReadonlyMap<string, Entry>;
  readonly #unexpected: Entry;

  private constructor(component: string, contract: string, generated: unknown) {
    const document = Object(generated) as { contract?: unknown; errors?: unknown };
    if (document.contract !== contract || !Array.isArray(document.errors)) {
      throw new TypeError(`this is not the error catalogue ${contract}`);
    }
    const entries = new Map(document.errors.map(entryOf).map((entry) => [entry.code, entry]));
    const unexpected = entries.get(UNEXPECTED);
    if (unexpected === undefined) {
      throw new TypeError(`the error catalogue ${contract} lacks the shared reasons`);
    }
    this.component = component;
    this.#entries = entries;
    this.#unexpected = unexpected;
  }

  /**
   * Reads the error catalogue that tools/contracts/generate.py made for a component, e.g. k01.
   * Throws a TypeError if it belongs to another one or does not follow its contract.
   */
  static load(component: string, generated: unknown): Catalogue {
    return new Catalogue(component, `${component}.errors.v1`, generated);
  }

  /** Returns a catalogue with only the reasons that every component has. */
  static shared(component: string): Catalogue {
    return new Catalogue(component, "errors.reasons.v1", reasons);
  }

  /** Returns what the catalogue says about a code, with or without the number of the component. */
  entry(code: string): Entry | undefined {
    const own = `${this.component}.`;
    return this.#entries.get(code.startsWith(own) ? code.slice(own.length) : code);
  }

  /** Returns every error of the component, the shared reasons included. */
  entries(): Entry[] {
    return [...this.#entries.values()];
  }

  /**
   * Creates a problem for a code of the catalogue, given as <class>.<reason>. A code that is not in
   * it is a fault of the program: the problem becomes internal.unexpected and names the code in its
   * cause, so that it shows up in logs and alerts instead of leaving the component.
   */
  create(code: string, details: Details = {}): Problem {
    const known = this.#entries.get(code);
    const { code: reason, status, title, retryable = false, wait_ms } = known ?? this.#unexpected;
    const problemClass = reason.slice(0, reason.indexOf(".")) as ProblemClass;
    const retryAfter = details.retryAfter ?? wait_ms;
    return new Problem(
      {
        type: `urn:mycelvion:problem:${problemClass}`,
        title,
        status,
        code: `${this.component}.${reason}`,
        class: problemClass,
        retryable,
        ...(details.detail === undefined ? {} : { detail: details.detail }),
        ...(details.evidence === undefined ? {} : { evidence: details.evidence }),
        ...(details.received === undefined ? {} : chain(details.received)),
      },
      {
        cause: known === undefined ? unknownCode(code, details) : causeOf(details),
        ...(retryAfter === undefined ? {} : { retryAfter }),
      },
    );
  }

  /**
   * Turns whatever was thrown into a problem of this component. One that already belongs to it stays
   * as it is; everything else becomes internal.unexpected with its cause.
   */
  from(thrown: unknown): Problem {
    if (thrown instanceof Problem && thrown.body.code.startsWith(`${this.component}.`)) {
      return thrown;
    }
    return this.create(UNEXPECTED, { cause: thrown });
  }
}

/** Returns an entry of a catalogue, or throws if it does not follow the contract. */
function entryOf(value: unknown): Entry {
  const field = faultyField(value, ENTRY);
  if (field !== undefined) {
    throw new TypeError(`the field ${field} in an entry of an error catalogue is wrong`);
  }
  return value as Entry;
}

/** Returns the exact cause of a new problem: the given one, or the answer of the provider. */
function causeOf(details: Details): unknown {
  return details.cause ?? details.received?.problem;
}

/** Returns the cause of a problem whose code nobody put into the catalogue. */
function unknownCode(code: string, details: Details): Error {
  return new Error(`the code ${code} is not in the catalogue`, { cause: causeOf(details) });
}

/** Returns the origin of a received problem, and the way back with one more step. */
function chain({ component, operation, problem }: Received): { origin: Origin; hops: Hop[] } {
  const step: Hop = { component, operation, code: problem.body.code };
  return {
    origin: problem.first(),
    hops: [...(problem.body.hops ?? []), step].slice(0, MOST_HOPS),
  };
}
