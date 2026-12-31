// What a caller learns when an operation has no result.

import { Problem } from "@mycelvion/problem";

/**
 * Why an operation has no result: the provider answered with an error (refused), it did not answer
 * or not in time (unreachable), or its answer does not follow the contract (bad_answer).
 */
export type FailureKind = "refused" | "unreachable" | "bad_answer";

/** An operation without a result. Its message is for logs; a person reads a text of the program. */
export class Failure extends Error {
  override readonly name = "Failure";
  /** Why there is no result. */
  readonly kind: FailureKind;
  /** The operation, by its name in the contract. */
  readonly operation: string;
  /** The run that the provider has named; whoever helps finds everything about the call with it. */
  readonly run: string | undefined;
  /** The error of the provider, if it has sent one. */
  readonly problem: Problem | undefined;

  constructor(kind: FailureKind, operation: string, run: string | undefined, cause: unknown) {
    const reason = cause instanceof Error ? cause.message : String(cause);
    super(`${operation}: ${kind}: ${reason}`, { cause });
    this.kind = kind;
    this.operation = operation;
    this.run = run;
    this.problem = cause instanceof Problem ? cause : undefined;
  }
}
