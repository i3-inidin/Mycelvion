// A question and what has come of it so far.

import type { Answer, Outcome } from "../../domain/conversation/answer.ts";
import type { OpenQuestion } from "../../domain/conversation/conversation.ts";
import { beginOf } from "../../domain/conversation/question.ts";
import { useTexts } from "../language.ts";
import { Claims } from "./claims.tsx";
import { Hints } from "./hints.tsx";
import { SourceList } from "./source-list.tsx";

/** What a turn needs: the question, and either the answer or what there is before it. */
export interface TurnProps {
  /** Which question of the conversation this is, beginning with 0. */
  readonly place: number;
  readonly question: string;
  readonly answer?: Answer;
  readonly open?: OpenQuestion;
}

/** A question and what has come of it so far, always with the notice that an AI has made it. */
export function Turn({ place, question, answer, open }: TurnProps) {
  const texts = useTexts().answer;
  const heading = `question-${String(place)}`;
  const begin = beginOf(question);
  const outcome = answer?.outcome;
  const claims = outcome?.kind === "answered" ? outcome.claims : (open?.claims ?? []);
  return (
    <article aria-labelledby={heading}>
      <h2 dir="auto" id={heading} lang="" ref={showWhole}>
        {begin ?? question}
      </h2>
      {begin !== undefined && (
        <details>
          <summary>{texts.whole_question}</summary>
          <p className="written" dir="auto" lang="">
            {question}
          </p>
        </details>
      )}
      <p className="quiet">{texts.made_by_ai}</p>
      <Claims claims={claims} place={place} />
      {outcome !== undefined && <Ending outcome={outcome} />}
      {answer !== undefined && <Hints answer={answer} />}
    </article>
  );
}

/** Says how far a person can rely on an answer, or why there is none. */
function Ending({ outcome }: { readonly outcome: Outcome }) {
  const { answer: texts, status, unavailable, abstained } = useTexts();
  switch (outcome.kind) {
    case "answered":
      return (
        outcome.status !== undefined && (
          <p>
            <strong>{status[outcome.status].name}:</strong> {status[outcome.status].meaning}
          </p>
        )
      );
    case "abstained":
      return (
        <>
          <p>{abstained[outcome.reason]}</p>
          <SourceList heading={texts.conflicting} sources={outcome.conflicting} />
        </>
      );
    case "unavailable":
      return <p>{unavailable[outcome.missing]}</p>;
  }
}

/** Brings a new question to the top of the window, so that there is room for its answer. */
function showWhole(heading: HTMLHeadingElement | null): void {
  heading?.scrollIntoView();
}
