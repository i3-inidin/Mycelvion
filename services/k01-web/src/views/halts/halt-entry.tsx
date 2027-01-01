// One halt: what it stops, how it stands with it, and what the person can do about it.

import { useEffect, useId, useRef } from "react";

import {
  type Actor,
  canConfirm,
  canRelease,
  type Halt,
  hasSpoken,
  waitsUntil,
} from "../../domain/halts/halt.ts";
import type { Failure, Success } from "../../domain/halts/halts.ts";
import type { Consent } from "../../domain/halts/release.ts";
import { filled, type Texts } from "../../languages/languages.ts";
import { OtherAreaNote } from "../access/other-area.tsx";
import { takeOver } from "../focus.ts";
import { useTexts } from "../language.ts";
import { momentOf } from "../times.ts";
import { TroubleNote } from "../trouble-note.tsx";
import { HaltFacts } from "./halt-facts.tsx";
import { ReleaseWay } from "./release-form.tsx";

/** What a halt needs. */
export interface HaltEntryProps {
  readonly actor: Actor;
  readonly halt: Halt;
  /** Whether the application is doing something with a halt at the moment. */
  readonly isBusy: boolean;
  /** Whether somebody had agreed to its end, but no second person in time. */
  readonly isLapsed: boolean;
  /** What the person has just wanted with this halt and has not worked. */
  readonly failure: Failure | undefined;
  /** What has just worked. */
  readonly success: Success | undefined;
  readonly onConfirm: () => void;
  readonly onRelease: (consent: Consent) => void;
}

/** One halt. It offers only what can help now; K14 decides whether the person may do it. */
export function HaltEntry(props: HaltEntryProps) {
  const { actor, halt, isBusy, isLapsed, failure, success, onConfirm, onRelease } = props;
  const texts = useTexts();
  const id = useId();
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (failure !== undefined || success !== undefined) {
      // The button can be gone with which the person has done something.
      takeOver(heading.current);
    }
  }, [failure, success]);
  const until = waitsUntil(halt);
  return (
    <article aria-labelledby={id}>
      <h3 id={id} ref={heading} tabIndex={-1}>
        {filled(texts.halt.scope[halt.scope], { target: halt.target ?? "" })}
      </h3>
      <p>
        <strong>{stateOf(halt, texts)}</strong>
      </p>
      {halt.returned !== undefined && <p>{texts.halt.returned[halt.returned.cause]}</p>}
      {until !== undefined && (
        <p>{filled(waitingOf(halt, actor.person, texts), { time: momentOf(until, texts.code) })}</p>
      )}
      {isLapsed && <p>{texts.halt.consent_lapsed}</p>}
      <HaltFacts halt={halt} person={actor.person} />
      {failure !== undefined && <Failed failure={failure} />}
      {canConfirm(halt, actor) && (
        <button
          aria-describedby={id}
          aria-disabled={isBusy}
          className="first"
          type="button"
          onClick={onConfirm}
        >
          {texts.halt.confirm}
        </button>
      )}
      {canRelease(halt, actor) && (
        // Whoever was about to end it before it changed has to read it anew.
        <ReleaseWay
          halt={halt}
          isBusy={isBusy}
          key={halt.revision}
          name={id}
          onRelease={onRelease}
        />
      )}
    </article>
  );
}

/** Says what has not worked, and what holds now. */
function Failed({ failure }: { readonly failure: Failure }) {
  const { failed } = useTexts().halt;
  return (
    <>
      <TroubleNote trouble={failure.trouble} />
      {failure.trouble.text === "other_area" && <OtherAreaNote />}
      <p>{failed[failure.known]}</p>
    </>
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
