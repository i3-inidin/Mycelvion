// Where a person says why a halt can end.

import { type SubmitEvent, useId, useRef, useState } from "react";

import type { Halt } from "../../domain/halts/halt.ts";
import {
  type Consent,
  type ConsentFaults,
  consentOf,
  JUSTIFICATION,
  LONGEST_OBSERVATION,
} from "../../domain/halts/release.ts";
import { filled } from "../../languages/languages.ts";
import { useTexts } from "../language.ts";

/** What the way to the end of a halt needs. */
export interface ReleaseWayProps {
  readonly halt: Halt;
  /** Whether the application is doing something with a halt at the moment. */
  readonly isBusy: boolean;
  /** The ID of the element that names the halt. */
  readonly name: string;
  readonly onRelease: (consent: Consent) => void;
}

/** Leads to the form with which a person ends a halt. */
export function ReleaseWay({ halt, isBusy, name, onRelease }: ReleaseWayProps) {
  const texts = useTexts().release;
  const [isOpen, setIsOpen] = useState(false);
  return (
    <>
      <button
        aria-describedby={name}
        aria-expanded={isOpen}
        type="button"
        onClick={() => {
          setIsOpen(!isOpen);
        }}
      >
        {texts.open}
      </button>
      {isOpen && (
        <>
          <p>{halt.scope === "installation" ? texts.all_comes_back : texts.comes_back}</p>
          {halt.scope === "installation" && (
            <p>{halt.release === undefined ? texts.first_of_two : texts.second_of_two}</p>
          )}
          <ReleaseForm isBusy={isBusy} onRelease={onRelease} />
        </>
      )}
    </>
  );
}

/** Takes the justification. What the person has written stays until the halt has changed. */
function ReleaseForm({ isBusy, onRelease }: Pick<ReleaseWayProps, "isBusy" | "onRelease">) {
  const { code, release: texts } = useTexts();
  const id = useId();
  const justification = useRef<HTMLTextAreaElement>(null);
  const minutes = useRef<HTMLInputElement>(null);
  const [faults, setFaults] = useState<ConsentFaults>({});
  const numbers = new Intl.NumberFormat(code);
  const sizes = {
    shortest: numbers.format(JUSTIFICATION.shortest),
    longest: numbers.format(JUSTIFICATION.longest),
    minutes: numbers.format(LONGEST_OBSERVATION),
  };

  function send(event: SubmitEvent): void {
    event.preventDefault();
    if (isBusy) {
      return;
    }
    const written = consentOf(justification.current?.value ?? "", minutes.current?.value ?? "");
    if ("consent" in written) {
      setFaults({});
      onRelease(written.consent);
    } else {
      setFaults(written.faults);
      (written.faults.justification === undefined ? minutes : justification).current?.focus();
    }
  }

  return (
    <form noValidate onSubmit={send}>
      <label htmlFor={`${id}-why`}>{texts.why}</label>
      <textarea
        aria-describedby={describing(`${id}-why`, faults.justification)}
        aria-invalid={faults.justification !== undefined}
        dir="auto"
        id={`${id}-why`}
        lang=""
        readOnly={isBusy}
        ref={justification}
        rows={3}
      />
      <p className="quiet" id={`${id}-why-hint`}>
        {filled(texts.why_hint, sizes)}
      </p>
      {faults.justification !== undefined && (
        <p className="fault" id={`${id}-why-fault`} role="alert">
          {filled(texts[faults.justification], sizes)}
        </p>
      )}
      <label htmlFor={`${id}-minutes`}>{texts.minutes}</label>
      <input
        aria-describedby={describing(`${id}-minutes`, faults.minutes)}
        aria-invalid={faults.minutes !== undefined}
        id={`${id}-minutes`}
        inputMode="numeric"
        readOnly={isBusy}
        ref={minutes}
        type="text"
      />
      <p className="quiet" id={`${id}-minutes-hint`}>
        {filled(texts.minutes_hint, sizes)}
      </p>
      {faults.minutes !== undefined && (
        <p className="fault" id={`${id}-minutes-fault`} role="alert">
          {filled(texts[faults.minutes], sizes)}
        </p>
      )}
      <button aria-disabled={isBusy} className="first" type="submit">
        {texts.send}
      </button>
    </form>
  );
}

/** Returns the IDs of what describes a field: its hint, and what is wrong with it. */
function describing(field: string, fault: string | undefined): string {
  return fault === undefined ? `${field}-hint` : `${field}-hint ${field}-fault`;
}
