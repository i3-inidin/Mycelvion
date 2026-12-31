// The page on which a person asks questions and reads the answers.

import { useEffect, useState } from "react";

import type { Whereabouts } from "../../domain/access/whereabouts.ts";
import {
  type Assistant,
  Conversation,
  type ConversationState,
} from "../../domain/conversation/conversation.ts";
import { Trouble } from "../../domain/trouble.ts";
import type { Texts } from "../../languages/languages.ts";
import { Headline } from "../headline.tsx";
import { useTexts } from "../language.ts";
import { TroubleNote } from "../trouble-note.tsx";
import { useChanging } from "../use-changing.ts";
import { QuestionForm } from "./question-form.tsx";
import { Turn } from "./turn.tsx";

/** What the page needs. */
export interface ConversationPageProps {
  readonly assistant: Assistant;
  /** Whether the person sees it. Otherwise it waits, together with everything on it. */
  readonly isOpen: boolean;
  readonly whereabouts: Whereabouts;
}

/** A conversation that begins with the first question and is gone when the person signs out. */
export function ConversationPage({ assistant, isOpen, whereabouts }: ConversationPageProps) {
  const texts = useTexts().conversation;
  const [conversation] = useState(() => new Conversation(assistant, whereabouts));
  useEffect(
    () => () => {
      conversation.stop();
    },
    [conversation],
  );
  const state = useChanging(conversation.state);
  const { answers, open, ended } = state;
  // The answer takes the place of the question in work, so a text stays where somebody reads it.
  const turns = [
    ...answers.map((answer) => ({ question: answer.question, answer })),
    ...(open === undefined ? [] : [{ question: open.question, open }]),
  ];
  return (
    <div hidden={!isOpen}>
      {/* Another key is another heading, so whoever comes back goes on there. */}
      <Headline key={String(isOpen)}>{texts.heading}</Headline>
      <p>{texts.introduction}</p>
      {turns.map((turn, index) => (
        <Turn key={index} place={index} {...turn} />
      ))}
      <p role="status">{sayingOf(state, texts.saying)}</p>
      {ended instanceof Trouble && <TroubleNote trouble={ended} />}
      <QuestionForm conversation={conversation} isBusy={open !== undefined} />
    </div>
  );
}

/** Returns what the page says about the last question, also to people who do not see it. */
function sayingOf(
  { answers, open, ended }: ConversationState,
  texts: Texts["conversation"]["saying"],
): string {
  if (open !== undefined) {
    return texts[open.step ?? "sent"];
  }
  if (ended !== undefined) {
    return ended === "stopped" ? texts.stopped : "";
  }
  const last = answers.at(-1);
  if (last === undefined) {
    return "";
  }
  return last.outcome.kind === "answered" ? texts.answered : texts.not_answered;
}
