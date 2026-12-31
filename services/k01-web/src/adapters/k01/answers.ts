// Turns what K01 says about an answer (contract k01.api.v1) into what the domain knows about one.

import type {
  Answer,
  Claim,
  Outcome,
  Remembered,
  Source,
} from "../../domain/conversation/answer.ts";
import { Trouble } from "../../domain/trouble.ts";
import type {
  Answer as Sent,
  Citation,
  Claim as SentClaim,
  Remembered as SentRemembered,
} from "./generated/k01.api.v1.ts";

/** Returns an answer. An answer that does not say everything about its own outcome is a Trouble. */
export function answerOf(sent: Sent): Answer {
  const { id, question, completeness, missing_source_types = [], memory, remembered = [] } = sent;
  return {
    id,
    question,
    outcome: outcomeOf(sent),
    removedContradictions: sent.removed_contradictions ?? 0,
    withheldContradictions: sent.withheld_contradictions ?? 0,
    silent: completeness === "partial" ? missing_source_types : undefined,
    memory,
    remembered: remembered.map(rememberedOf),
    evidence: sent.evidence.sequence,
  };
}

/** Returns a part of an answer. */
export function claimOf({ text, citations }: SentClaim): Claim {
  return { text, sources: citations.map(sourceOf) };
}

function outcomeOf(sent: Sent): Outcome {
  const { claims = [], status, differing = [] } = sent;
  const { removed_claims: removed = 0, withheld_claims: withheld = 0 } = sent;
  const { abstention, conflicting = [], unavailable } = sent;
  if (sent.outcome === "answered" && claims.length + removed + withheld > 0) {
    return {
      kind: "answered",
      claims: claims.map(claimOf),
      status,
      differing: differing.map(sourceOf),
      removed,
      withheld,
    };
  }
  if (sent.outcome === "abstained" && abstention !== undefined) {
    return { kind: "abstained", reason: abstention, conflicting: conflicting.map(sourceOf) };
  }
  if (sent.outcome === "unavailable" && unavailable !== undefined) {
    return { kind: "unavailable", missing: unavailable };
  }
  throw incomplete(`the answer is ${sent.outcome}`);
}

function rememberedOf({ state, text }: SentRemembered): Remembered {
  if (state === "unclear") {
    return { state };
  }
  if (text !== undefined) {
    return { state, text };
  }
  throw incomplete(`something is ${state}`);
}

function incomplete(what: string): Trouble {
  return new Trouble("reload", undefined, new Error(`${what}, and nobody says more`));
}

function sourceOf({ passage, status, title, link, quote, ...times }: Citation): Source {
  return {
    passage,
    status,
    title,
    address: link,
    quote,
    modified: timeOf(times.modified),
    validUntil: timeOf(times.valid_until),
  };
}

function timeOf(time: string | undefined): Date | undefined {
  return time === undefined ? undefined : new Date(time);
}
