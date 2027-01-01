// What an order will do, and what has come of it.

import { useEffect, useRef } from "react";

import { groupOf, type Halt } from "../../domain/halts/halt.ts";
import type { Ordered } from "../../domain/halts/halts.ts";
import type { Draft } from "../../domain/halts/order.ts";
import { filled } from "../../languages/languages.ts";
import { takeOver } from "../focus.ts";
import { useTexts } from "../language.ts";
import { momentOf } from "../times.ts";

/** Says before the order what it will do, because nobody asks a second time. */
export function Preview({ draft, area }: { readonly draft: Draft; readonly area: string }) {
  const { halt, order } = useTexts();
  const { scope, effect } = draft;
  if (scope === undefined) {
    return null;
  }
  const target = scope === "area" ? area : draft.target.trim();
  if (scope !== "installation" && target === "") {
    return null;
  }
  const what = filled(halt.scope[scope], { target });
  const needsSecond = scope === "installation" && draft.review.trim() === "";
  return (
    <p>
      <strong>{filled(order.will[effect], { what })}</strong> {needsSecond && order.will.second}
    </p>
  );
}

/** What the result of an order needs. */
export interface ResultProps {
  readonly ordered: Ordered;
  /** The pseudonym of the person. */
  readonly person: string;
  /** The person wants to halt something else. */
  readonly onNext: () => void;
}

/** Says what has come of an order, and what nobody has checked. */
export function Result({ ordered, person, onNext }: ResultProps) {
  const { code, halt: names, order: texts } = useTexts();
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    // The form is gone with which the person has ordered the halt.
    takeOver(heading.current);
  }, []);
  const { halt, check } = ordered;
  const what = filled(names.scope[halt.scope], { target: halt.target ?? "" });
  const time = momentOf(halt.confirmUntil ?? halt.created, code);
  return (
    <section>
      <h2 ref={heading} tabIndex={-1}>
        {filled(texts.done.heading, { what })}
      </h2>
      <p role="status">{filled(texts.done[resultOf(halt, person)], { time })}</p>
      {halt.target !== undefined && halt.scope !== "area" && <p>{texts.check[check]}</p>}
      <button type="button" onClick={onNext}>
        {texts.next}
      </button>
    </section>
  );
}

/** Returns what has come of an order: two people who order the same have confirmed each other. */
function resultOf(halt: Halt, person: string): "in_force" | "confirms" | "waits" | "changed" {
  const isOfOther = halt.authors[0] !== person;
  switch (groupOf(halt)) {
    case "in_force":
      return isOfOther ? "confirms" : "in_force";
    case "waiting":
      return halt.state === "pending" ? "waits" : "changed";
    case "observation":
    case "over":
      return "changed";
  }
}
