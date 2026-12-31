// What else a person has to know about an answer.

import type { Answer, Remembered } from "../../domain/conversation/answer.ts";
import { filled, type Texts } from "../../languages/languages.ts";
import { useTexts } from "../language.ts";
import { SourceList } from "./source-list.tsx";

/** What else a person has to know about an answer: what is missing, differs or was remembered. */
export function Hints({ answer }: { readonly answer: Answer }) {
  const texts = useTexts();
  const { outcome, evidence } = answer;
  const hints = hintsOf(answer, texts);
  const differing = outcome.kind === "answered" ? outcome.differing : [];
  return (
    <>
      <SourceList heading={texts.answer.differing} sources={differing} />
      {hints.length > 0 && (
        <ul className="hints">
          {hints.map((hint, index) => (
            <li key={index}>{hint}</li>
          ))}
        </ul>
      )}
      <p className="quiet">{filled(texts.answer.proof, { entry: String(evidence) })}</p>
    </>
  );
}

function hintsOf(answer: Answer, texts: Texts): string[] {
  const { silent, memory, remembered } = answer;
  const { hint } = texts;
  const hints: string[] = [];
  if (silent !== undefined) {
    const kinds = silent.map((kind) => nameOf(kind, texts.kind)).join(", ");
    hints.push(kinds === "" ? hint.partial : filled(hint.partial_named, { kinds }));
  }
  hints.push(...gapsOf(answer, hint));
  if (memory === "applied" || memory === "unavailable") {
    hints.push(hint.memory[memory]);
  }
  return [...hints, ...remembered.map((each) => sayingOf(each, texts))];
}

/** Says what the answer had once and does not show now. */
function gapsOf(answer: Answer, hint: Texts["hint"]): string[] {
  const { outcome, removedContradictions, withheldContradictions } = answer;
  const { removed, withheld } = outcome.kind === "answered" ? outcome : { removed: 0, withheld: 0 };
  const gaps: readonly (readonly [string, number])[] = [
    [hint.removed, removed],
    [hint.withheld, withheld],
    [hint.removed_contradictions, removedContradictions],
    [hint.withheld_contradictions, withheldContradictions],
  ];
  return gaps
    .filter(([, number]) => number > 0)
    .map(([text, number]) => filled(text, { number: String(number) }));
}

/** Returns the name of a kind of sources. One that is newer than this page keeps its own name. */
function nameOf(kind: string, names: Texts["kind"]): string {
  return Object.hasOwn(names, kind) ? names[kind as keyof Texts["kind"]] : kind;
}

function sayingOf(remembered: Remembered, { remembered: texts }: Texts): string {
  return remembered.state === "unclear"
    ? texts.unclear
    : filled(texts[remembered.state], { text: remembered.text });
}
