// One halt: what it stops, and how it stands with it.

import { useId } from "react";

import { type Halt, hasSpoken, waitsUntil } from "../../domain/halts/halt.ts";
import { filled, type Texts } from "../../languages/languages.ts";
import { useTexts } from "../language.ts";
import { momentOf } from "../times.ts";
import { HaltFacts } from "./halt-facts.tsx";

/** What a halt needs. */
export interface HaltEntryProps {
  readonly halt: Halt;
  /** Whether somebody had agreed to its end, but no second person in time. */
  readonly isLapsed: boolean;
  /** The pseudonym of the person in front of the page. */
  readonly person: string;
}

/** One halt. */
export function HaltEntry({ halt, isLapsed, person }: HaltEntryProps) {
  const texts = useTexts();
  const id = useId();
  const until = waitsUntil(halt);
  return (
    <article aria-labelledby={id}>
      <h3 id={id}>{filled(texts.halt.scope[halt.scope], { target: halt.target ?? "" })}</h3>
      <p>
        <strong>{stateOf(halt, texts)}</strong>
      </p>
      {until !== undefined && (
        <p>{filled(waitingOf(halt, person, texts), { time: momentOf(until, texts.code) })}</p>
      )}
      {isLapsed && <p>{texts.halt.consent_lapsed}</p>}
      <HaltFacts halt={halt} person={person} />
    </article>
  );
}

/** Returns what a halt stops now, which can be less than what somebody has ordered. */
function stateOf({ effect, scope, state }: Halt, { halt: { state: texts } }: Texts): string {
  switch (state) {
    case "pending":
      return effect === "stop" ? texts.pending_stop : texts.pending_read_only;
    case "active":
      return effect === "stop" ? texts.stop : texts.read_only;
    case "observation":
      return scope === "installation" ? texts.observation_of_all : texts.observation;
    case "released":
      return texts.released;
    case "lapsed":
      return texts.lapsed;
  }
}

/** Returns for whom a halt or its end waits. */
function waitingOf(halt: Halt, person: string, { halt: { waiting } }: Texts): string {
  const isOther = hasSpoken(halt, person);
  if (halt.state === "pending") {
    return isOther ? waiting.other_confirms : waiting.confirm;
  }
  return isOther ? waiting.other_agrees : waiting.agree;
}
