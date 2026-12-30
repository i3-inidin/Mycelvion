// An error of the platform (RFC 9457, interface catalogue 5) and the chain from an answer back to
// the origin of the error (ADR-0042, 1).

/** The classes of errors; whoever is denied learns nothing else (interface catalogue 5). */
export const PROBLEM_CLASSES = [
  "forbidden",
  "halted",
  "invalid",
  "unavailable",
  "conflict",
  "internal",
] as const;

/** One of the classes of errors. */
export type ProblemClass = (typeof PROBLEM_CLASSES)[number];

/** The place of an entry in the evidence chain. */
export interface EvidenceRef {
  readonly sequence: number;
  readonly hash: string;
}

/** The first cause of an error that was passed on. */
export interface Origin {
  readonly code: string;
  readonly evidence?: EvidenceRef;
}

/** One component that failed on the way back, as its caller saw it. */
export interface Hop {
  readonly component: string;
  readonly operation: string;
  readonly code: string;
}

/** What is sent of an error (common.yaml, Problem). */
export interface ProblemBody {
  readonly type: string;
  readonly title: string;
  readonly status: number;
  readonly code: string;
  readonly retryable: boolean;
  readonly detail?: string;
  readonly class?: ProblemClass;
  readonly evidence?: EvidenceRef;
  readonly origin?: Origin;
  readonly hops?: readonly Hop[];
}

/** What stays with an error in the process that holds it. */
export interface Kept {
  /** The exact cause, for logs and evidence. */
  readonly cause?: unknown;
  /** Milliseconds to wait before a repeat can succeed; they travel in the header Retry-After. */
  readonly retryAfter?: number;
}

/**
 * An error of the platform, created by a Catalogue or read from an answer. Its message is for logs
 * and holds the exact cause; only the body is ever sent.
 */
export class Problem extends Error {
  /** What is sent. */
  readonly body: ProblemBody;
  /** Milliseconds to wait before a repeat can succeed, if anybody said so. */
  readonly retryAfter: number | undefined;

  constructor(body: ProblemBody, kept: Kept = {}) {
    const reason = kept.cause instanceof Error ? kept.cause.message : kept.cause;
    const text = typeof reason === "string" ? reason : body.detail;
    super(text === undefined ? body.code : `${body.code}: ${text}`, { cause: kept.cause });
    this.name = "Problem";
    this.body = body;
    this.retryAfter = kept.retryAfter;
  }

  /** Returns the origin of the error: the recorded one, or this problem itself. */
  first(): Origin {
    const { code, evidence, origin } = this.body;
    return origin ?? (evidence === undefined ? { code } : { code, evidence });
  }

  /** Tells whether the code is a given <class>.<reason>, whatever the component. */
  hasReason(reason: string): boolean {
    return this.body.code.slice(this.body.code.indexOf(".") + 1) === reason;
  }

  /** Returns what is sent, so that no JSON of a problem holds its cause. */
  toJSON(): ProblemBody {
    return this.body;
  }
}
