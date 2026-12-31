// The page on which a person reads what the platform has to tell them.

import { useEffect, useRef, useState } from "react";

import type { Session } from "../../domain/access/access.ts";
import type { Count, Elsewhere, Inbox, InboxState } from "../../domain/messages/inbox.ts";
import { canBeSeen } from "../../domain/messages/message.ts";
import { filled, type Texts } from "../../languages/languages.ts";
import { AreaButton } from "../access/area-way.tsx";
import { AgainButton } from "../again-button.tsx";
import { takeOver } from "../focus.ts";
import { Headline } from "../headline.tsx";
import { useTexts } from "../language.ts";
import { TroubleNote } from "../trouble-note.tsx";
import { useChanging } from "../use-changing.ts";
import { MessageEntry } from "./message-entry.tsx";

/** What the page needs. */
export interface MessagesPageProps {
  readonly inbox: Inbox;
  readonly session: Session;
}

/** The messages for the person, the newest first. It looks for them anew when somebody opens it. */
export function MessagesPage({ inbox, session }: MessagesPageProps) {
  const texts = useTexts();
  const state = useChanging(inbox.state);
  const [timesShown, setTimesShown] = useState(0);
  useEffect(() => {
    void inbox.look();
  }, [inbox]);
  return (
    <>
      {/* Another key is another heading, so whoever has asked again goes on there. */}
      <Headline key={`${String(state.kind === "failed")} ${String(timesShown)}`}>
        {texts.messages.heading}
      </Headline>
      <p>{texts.messages.introduction}</p>
      <p role="status">{sayingOf(state, texts)}</p>
      {state.kind === "failed" && (
        <>
          <TroubleNote trouble={state.trouble} />
          <AgainButton
            trouble={state.trouble}
            onAgain={() => {
              void inbox.look();
            }}
          />
        </>
      )}
      {state.kind === "there" && (
        <Found
          inbox={inbox}
          showsArea={session.areas.length > 1}
          state={state}
          onShow={() => {
            setTimesShown(timesShown + 1);
            void inbox.look();
          }}
        />
      )}
    </>
  );
}

/** What the messages need that are there. */
interface FoundProps {
  readonly inbox: Inbox;
  /** Whether a message says to which area it belongs. */
  readonly showsArea: boolean;
  readonly state: Extract<InboxState, { readonly kind: "there" }>;
  /** Shows the messages as they are now. */
  readonly onShow: () => void;
}

function Found({ inbox, showsArea, state, onShow }: FoundProps) {
  const texts = useTexts().messages;
  const { part, open, failed } = state;
  const count = useChanging(inbox.count);
  const unseen = part.messages.filter(canBeSeen);
  const wish = failed?.wish;
  const notNoted = wish?.kind === "seen" ? wish.messages : [];
  return (
    <>
      {count.kind === "there" && !isSame(count.count, part) && (
        <>
          <p role="status">{texts.changed}</p>
          <button type="button" onClick={onShow}>
            {texts.show}
          </button>
        </>
      )}
      <OtherAreas elsewhere={part.elsewhere} />
      {unseen.length > 1 && (
        <button
          aria-disabled={open !== undefined}
          type="button"
          onClick={() => {
            void inbox.see(unseen);
          }}
        >
          {texts.all_seen}
        </button>
      )}
      {failed !== undefined && notNoted.length > 1 && <TroubleNote trouble={failed.trouble} />}
      {part.messages.map((message) => (
        <MessageEntry
          failure={isOnly(notNoted, message.id) ? failed?.trouble : undefined}
          isBusy={open !== undefined}
          key={message.id}
          message={message}
          showsArea={showsArea}
          onSeen={() => {
            void inbox.see([message]);
          }}
        />
      ))}
      {failed?.wish.kind === "older" && <TroubleNote trouble={failed.trouble} />}
      {part.messages.length > 0 && (
        <Older inbox={inbox} isBusy={open !== undefined} isLast={part.isLast} />
      )}
    </>
  );
}

/** What the end of the messages needs. */
interface OlderProps {
  readonly inbox: Inbox;
  readonly isBusy: boolean;
  readonly isLast: boolean;
}

/** Leads to older messages, or says that there are none. */
function Older({ inbox, isBusy, isLast }: OlderProps) {
  const texts = useTexts().messages;
  const end = useRef<HTMLParagraphElement>(null);
  useEffect(() => {
    if (isLast) {
      return undefined;
    }
    return () => {
      // The button is gone with which the person has asked for the last ones.
      takeOver(end.current, { preventScroll: true });
    };
  }, [isLast]);
  if (isLast) {
    return (
      <p className="quiet" ref={end} tabIndex={-1}>
        {texts.no_older}
      </p>
    );
  }
  return (
    <button
      aria-disabled={isBusy}
      type="button"
      onClick={() => {
        void inbox.lookFurther();
      }}
    >
      {texts.older}
    </button>
  );
}

/** Says in which other areas something waits, and nothing about what it is (I-15). */
function OtherAreas({ elsewhere }: { readonly elsewhere: readonly Elsewhere[] }) {
  const { code, messages: texts } = useTexts();
  if (elsewhere.length === 0) {
    return null;
  }
  const numbers = new Intl.NumberFormat(code);
  return (
    <>
      <h2>{texts.elsewhere.heading}</h2>
      <p>{texts.elsewhere.text}</p>
      <ul>
        {elsewhere.map(({ area, unseen }) => (
          <li key={area}>
            {filled(texts.elsewhere.number, { area, number: numbers.format(unseen) })}
          </li>
        ))}
      </ul>
      <AreaButton />
    </>
  );
}

/** Returns what the page says about the messages, also to people who do not see it. */
function sayingOf(state: InboxState, { code, messages: { saying } }: Texts): string {
  switch (state.kind) {
    case "looking":
      return saying.looking;
    case "failed":
      return "";
    case "there": {
      const { part, open } = state;
      if (open !== undefined) {
        return open.kind === "older" ? saying.looking : saying.noting;
      }
      if (part.unseen > 0) {
        return filled(saying.unseen, { number: new Intl.NumberFormat(code).format(part.unseen) });
      }
      return part.messages.length === 0 ? saying.none : saying.all_seen;
    }
  }
}

/** Tells whether the same messages wait, as far as their numbers can say it. */
function isSame(one: Count, other: Count): boolean {
  const numberIn = (count: Count, area: string) =>
    count.elsewhere.find((each) => each.area === area)?.unseen;
  return (
    one.unseen === other.unseen &&
    one.elsewhere.length === other.elsewhere.length &&
    one.elsewhere.every(({ area, unseen }) => unseen === numberIn(other, area))
  );
}

function isOnly(messages: readonly string[], id: string): boolean {
  return messages.length === 1 && messages[0] === id;
}
