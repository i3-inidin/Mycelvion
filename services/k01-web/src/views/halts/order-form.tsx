// Where a person halts something. Stopping has to be fast, so there is one form and one button.

import { type SubmitEvent, useId, useRef, useState } from "react";

import type { Halt, Scope } from "../../domain/halts/halt.ts";
import {
  type Draft,
  type DraftFaults,
  LONGEST_REASON,
  type Order,
  orderFrom,
  REASONS,
} from "../../domain/halts/order.ts";
import { filled } from "../../languages/languages.ts";
import { useTexts } from "../language.ts";
import { controlOf, Field, useWayToFault } from "./field.tsx";
import { Preview } from "./order-result.tsx";

const EMPTY: Draft = {
  scope: undefined,
  target: "",
  // Somebody in a hurry wants to stop.
  effect: "stop",
  reason: undefined,
  text: "",
  review: "",
};

/** What the form needs. */
export interface OrderFormProps {
  /** The area in which the person works. */
  readonly area: string;
  /** What the person may halt, as far as somebody knows it. */
  readonly scopes: readonly Scope[];
  /** A halt of the installation that the person could confirm instead. */
  readonly waiting: Halt | undefined;
  /** Whether an order is under way. */
  readonly isBusy: boolean;
  readonly onOrder: (order: Order) => void;
}

/** Takes an order. What the person has entered stays until K14 has taken it. */
export function OrderForm({ area, scopes, waiting, isBusy, onOrder }: OrderFormProps) {
  const texts = useTexts().order;
  const form = useRef<HTMLFormElement>(null);
  const [first, ...others] = scopes;
  const only = others.length === 0 ? first : undefined;
  const [entered, setEntered] = useState<Draft>({ ...EMPTY, scope: only });
  const [faults, setFaults] = useState<DraftFaults>({});
  useWayToFault(form, faults);
  // What the person may halt can change while they write.
  const isOffered = entered.scope !== undefined && scopes.includes(entered.scope);
  const draft = isOffered ? entered : { ...entered, scope: undefined };

  function change(changes: Partial<Draft>): void {
    if (!isBusy) {
      setEntered({ ...draft, ...changes });
      setFaults({});
    }
  }

  function send(event: SubmitEvent): void {
    event.preventDefault();
    if (isBusy) {
      return;
    }
    const result = orderFrom(draft, area);
    if ("order" in result) {
      onOrder(result.order);
    } else {
      setFaults(result.faults);
    }
  }

  const parts = { draft, faults, onChange: change };
  return (
    <form noValidate onSubmit={send} ref={form}>
      <What {...parts} area={area} scopes={scopes} />
      {draft.scope === "installation" && waiting !== undefined && <p>{texts.waiting}</p>}
      <Effects {...parts} />
      <Why {...parts} />
      {draft.scope === "installation" && <Review {...parts} />}
      {draft.scope !== undefined && <Preview area={area} draft={draft} />}
      <p>
        <button aria-disabled={isBusy} className="first" type="submit">
          {texts.send}
        </button>
      </p>
    </form>
  );
}

/** What every part of the form needs. */
interface PartProps {
  readonly draft: Draft;
  readonly faults: DraftFaults;
  readonly onChange: (changes: Partial<Draft>) => void;
}

/** Asks what to halt. */
function What(props: PartProps & Pick<OrderFormProps, "area" | "scopes">) {
  const { draft, faults, onChange, area, scopes } = props;
  const texts = useTexts().order;
  const id = useId();
  const { scope } = draft;
  const what = { id: `${id}-scope`, fault: faults.scope && texts.choose };
  return (
    <>
      <Field label={texts.what} {...what}>
        <select
          {...controlOf(what)}
          onChange={(event) => {
            const chosen = scopes.find((each) => each === event.target.value);
            onChange({ scope: chosen, target: "" });
          }}
          value={scope ?? ""}
        >
          {scope === undefined && <option value="">{texts.choose}</option>}
          {scopes.map((each) => (
            <option key={each} value={each}>
              {filled(texts.scope[each], { area })}
            </option>
          ))}
        </select>
      </Field>
      {scope !== undefined && scope !== "installation" && scope !== "area" && (
        <Which {...props} scope={scope} />
      )}
    </>
  );
}

/** Asks for the name of what to halt. The page has no list to choose from during a halt. */
function Which(props: PartProps & { readonly scope: Exclude<Scope, "installation" | "area"> }) {
  const { draft, faults, onChange, scope } = props;
  const texts = useTexts().order;
  const id = useId();
  const which = {
    id: `${id}-target`,
    hint: texts.target_hint[scope],
    fault: faults.target && texts.target_fault[scope],
  };
  return (
    <Field label={texts.target} {...which}>
      <input
        {...controlOf(which)}
        autoCapitalize="off"
        autoComplete="off"
        onChange={(event) => {
          onChange({ target: event.target.value });
        }}
        spellCheck={false}
        type="text"
        value={draft.target}
      />
    </Field>
  );
}

/** Asks whether everything stops or only actions. */
function Effects({ draft, onChange }: PartProps) {
  const texts = useTexts().order;
  const name = useId();
  return (
    <fieldset>
      <legend>{texts.effect}</legend>
      {(["stop", "read_only"] as const).map((effect) => (
        <label className="option" key={effect}>
          <input
            checked={draft.effect === effect}
            name={name}
            onChange={() => {
              onChange({ effect });
            }}
            type="radio"
          />
          {texts.effects[effect]}
        </label>
      ))}
    </fieldset>
  );
}

/** Asks for the reason. */
function Why({ draft, faults, onChange }: PartProps) {
  const { code, order: texts, halt } = useTexts();
  const id = useId();
  const reason = { id: `${id}-reason`, fault: faults.reason && texts.choose };
  const longest = new Intl.NumberFormat(code).format(LONGEST_REASON);
  const text = {
    id: `${id}-text`,
    hint: filled(texts.text_hint, { longest }),
    fault: faults.text && filled(texts.too_long, { longest }),
  };
  return (
    <>
      <Field label={texts.why} {...reason}>
        <select
          {...controlOf(reason)}
          onChange={(event) => {
            onChange({ reason: REASONS.find((each) => each === event.target.value) });
          }}
          value={draft.reason ?? ""}
        >
          {draft.reason === undefined && <option value="">{texts.choose}</option>}
          {REASONS.map((each) => (
            <option key={each} value={each}>
              {halt.reasons[each]}
            </option>
          ))}
        </select>
      </Field>
      <Field label={texts.text} {...text}>
        <textarea
          {...controlOf(text)}
          dir="auto"
          lang=""
          onChange={(event) => {
            onChange({ text: event.target.value });
          }}
          rows={2}
          value={draft.text}
        />
      </Field>
    </>
  );
}

/** Asks for a review that stands in for the second person. */
function Review({ draft, faults, onChange }: PartProps) {
  const texts = useTexts().order;
  const id = useId();
  const review = {
    id: `${id}-review`,
    hint: texts.review_hint,
    fault: faults.review && texts.review_fault,
  };
  return (
    <Field label={texts.review} {...review}>
      <input
        {...controlOf(review)}
        autoComplete="off"
        onChange={(event) => {
          onChange({ review: event.target.value });
        }}
        spellCheck={false}
        type="text"
        value={draft.review}
      />
    </Field>
  );
}
