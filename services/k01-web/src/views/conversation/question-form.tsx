// Where a person writes a question.

import { type KeyboardEvent, type SubmitEvent, useEffect, useId, useRef, useState } from "react";

import type { Conversation } from "../../domain/conversation/conversation.ts";
import {
  faultIn,
  lengthOf,
  LONGEST_QUESTION,
  type QuestionFault,
} from "../../domain/conversation/question.ts";
import { filled } from "../../languages/languages.ts";
import { takeOver } from "../focus.ts";
import { useTexts } from "../language.ts";

/** What the form needs. */
export interface QuestionFormProps {
  readonly conversation: Conversation;
  /** Whether a question is in work. */
  readonly isBusy: boolean;
}

/**
 * Takes a question. What the person has written stays theirs until the question is settled: if
 * they stop it or something does not work, it is back in the field.
 */
export function QuestionForm({ conversation, isBusy }: QuestionFormProps) {
  const { code, question: texts } = useTexts();
  const id = useId();
  const field = useRef<HTMLTextAreaElement>(null);
  const [text, setText] = useState("");
  const [fault, setFault] = useState<QuestionFault>();
  useEffect(() => {
    if (!isBusy) {
      return undefined;
    }
    return () => {
      // The person may be reading the answer, so the page stays where it is.
      takeOver(field.current, { preventScroll: true });
    };
  }, [isBusy]);

  function send(event: SubmitEvent): void {
    event.preventDefault();
    if (isBusy) {
      return;
    }
    const found = faultIn(text);
    setFault(found);
    if (found === undefined) {
      void ask();
    } else {
      field.current?.focus();
    }
  }

  async function ask(): Promise<void> {
    if (await conversation.ask(text)) {
      setText("");
    }
  }

  return (
    <form noValidate onSubmit={send}>
      <label htmlFor={`${id}-text`}>{texts.label}</label>
      <textarea
        aria-describedby={fault === undefined ? `${id}-hint` : `${id}-hint ${id}-fault`}
        aria-invalid={fault !== undefined}
        dir="auto"
        id={`${id}-text`}
        lang=""
        onChange={(event) => {
          setText(event.target.value);
          setFault(undefined);
        }}
        onKeyDown={sendWithEnter}
        readOnly={isBusy}
        ref={field}
        rows={3}
        value={isBusy ? "" : text}
      />
      <p className="quiet" id={`${id}-hint`}>
        {texts.hint}
      </p>
      {fault !== undefined && (
        <p className="fault" id={`${id}-fault`} role="alert">
          {filled(texts[fault], sizesOf(text, code))}
        </p>
      )}
      <button aria-disabled={isBusy} className="first" type="submit">
        {texts.send}
      </button>
      {isBusy && (
        <button
          type="button"
          onClick={() => {
            conversation.stop();
          }}
        >
          {texts.stop}
        </button>
      )}
    </form>
  );
}

/** Sends the form with Enter. With Shift, or while an input method is at work, Enter is a key. */
function sendWithEnter(event: KeyboardEvent<HTMLTextAreaElement>): void {
  if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing) {
    event.preventDefault();
    event.currentTarget.form?.requestSubmit();
  }
}

/** Returns how long a question is and can be, as people write numbers in a language. */
function sizesOf(text: string, language: string): Record<string, string> {
  const numbers = new Intl.NumberFormat(language);
  return { longest: numbers.format(LONGEST_QUESTION), length: numbers.format(lengthOf(text)) };
}
