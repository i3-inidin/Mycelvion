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
import { controlOf, Field, useWayToFault } from "./field.tsx";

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
  const form = useRef<HTMLFormElement>(null);
  const [justification, setJustification] = useState("");
  const [minutes, setMinutes] = useState("");
  const [faults, setFaults] = useState<ConsentFaults>({});
  useWayToFault(form, faults);
  const numbers = new Intl.NumberFormat(code);
  const sizes = {
    shortest: numbers.format(JUSTIFICATION.shortest),
    longest: numbers.format(JUSTIFICATION.longest),
    minutes: numbers.format(LONGEST_OBSERVATION),
  };
  const why = {
    id: `${id}-why`,
    hint: filled(texts.why_hint, sizes),
    fault: faults.justification && filled(texts[faults.justification], sizes),
  };
  const time = {
    id: `${id}-minutes`,
    hint: filled(texts.minutes_hint, sizes),
    fault: faults.minutes && filled(texts[faults.minutes], sizes),
  };

  function send(event: SubmitEvent): void {
    event.preventDefault();
    if (isBusy) {
      return;
    }
    const written = consentOf(justification, minutes);
    if ("consent" in written) {
      setFaults({});
      onRelease(written.consent);
    } else {
      setFaults(written.faults);
    }
  }

  return (
    <form noValidate onSubmit={send} ref={form}>
      <Field label={texts.why} {...why}>
        <textarea
          {...controlOf(why)}
          dir="auto"
          lang=""
          onChange={(event) => {
            setJustification(event.target.value);
          }}
          readOnly={isBusy}
          rows={3}
          value={justification}
        />
      </Field>
      <Field label={texts.minutes} {...time}>
        <input
          {...controlOf(time)}
          inputMode="numeric"
          onChange={(event) => {
            setMinutes(event.target.value);
          }}
          readOnly={isBusy}
          type="text"
          value={minutes}
        />
      </Field>
      <p>
        <button aria-disabled={isBusy} className="first" type="submit">
          {texts.send}
        </button>
      </p>
    </form>
  );
}
