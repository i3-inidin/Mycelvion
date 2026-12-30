// Reads errors from answers and from the events of a stream. What is not a well-formed problem is
// an error of its own and never taken for success (ADR-0042, 3).

import {
  type Fields,
  faultyField,
  isCount,
  isFlag,
  isLike,
  isListOf,
  isObjectOf,
  isOneOf,
  isOptional,
  isText,
} from "./fields.ts";
import {
  type EvidenceRef,
  type Hop,
  type Origin,
  Problem,
  PROBLEM_CLASSES,
  type ProblemBody,
} from "./problem.ts";

const MEDIA_TYPE = "application/problem+json";
const CODE = new RegExp(`^k[0-9]{2}\\.(${PROBLEM_CLASSES.join("|")})\\.[a-z0-9_]+$`);

const EVIDENCE: Fields<EvidenceRef> = {
  sequence: isCount,
  hash: isLike(/^(sha256|sha384|sha512|sha3-256):[0-9a-f]+$/),
};
const ORIGIN: Fields<Origin> = {
  code: isLike(CODE),
  evidence: isOptional(isObjectOf(EVIDENCE)),
};
const HOP: Fields<Hop> = { component: isText, operation: isText, code: isLike(CODE) };
const BODY: Fields<ProblemBody> = {
  type: isText,
  title: isText,
  status: isCount,
  code: isLike(CODE),
  retryable: isFlag,
  detail: isOptional(isText),
  class: isOptional(isOneOf(PROBLEM_CLASSES)),
  evidence: isOptional(isObjectOf(EVIDENCE)),
  origin: isOptional(isObjectOf(ORIGIN)),
  hops: isOptional(isListOf(isObjectOf(HOP))),
};

/** What is read of an answer. The answers of a browser and of Node.js have these parts. */
export interface Answer {
  readonly status: number;
  readonly headers: { get(name: string): string | null };
  text(): Promise<string>;
}

/** An error answer that does not follow the contract. */
export class NotAProblem extends Error {
  constructor(message: string, options?: ErrorOptions) {
    super(`the answer is not a problem: ${message}`, options);
    this.name = "NotAProblem";
  }
}

/** Reads the problem in an answer. Throws NotAProblem if there is none that is well-formed. */
export async function readProblem(answer: Answer): Promise<Problem> {
  const contentType = answer.headers.get("content-type") ?? "";
  if (contentType.split(";")[0]?.trim().toLowerCase() !== MEDIA_TYPE) {
    throw new NotAProblem(`status ${String(answer.status)} with content type "${contentType}"`);
  }
  const body = bodyOf(await answer.text());
  if (body.status !== answer.status) {
    throw new NotAProblem(
      `${body.code} with status ${String(body.status)} in an answer with status ${String(answer.status)}`,
    );
  }
  const seconds = Number(answer.headers.get("retry-after"));
  return new Problem(body, seconds > 0 ? { retryAfter: seconds * 1000 } : {});
}

/** Reads the message of the event with which a stream ends that failed after it had begun. */
export function decodeProblem(message: string): Problem {
  return new Problem(bodyOf(message));
}

/** Parses a problem and checks every field that the contract knows. */
function bodyOf(message: string): ProblemBody {
  let value: unknown;
  try {
    value = JSON.parse(message);
  } catch (error) {
    throw new NotAProblem("it is no JSON", { cause: error });
  }
  const field = faultyField(value, BODY);
  if (field !== undefined) {
    throw new NotAProblem(`its field ${field} does not follow the contract`);
  }
  return value as ProblemBody;
}
