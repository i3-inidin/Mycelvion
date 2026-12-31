// One message: what it says, where it comes from, and whether the person has seen it.

import { useEffect, useId, useRef } from "react";

import { canBeOpened } from "../../domain/address.ts";
import { canBeSeen, type Content, type Message } from "../../domain/messages/message.ts";
import type { Trouble } from "../../domain/trouble.ts";
import { filled, type Texts } from "../../languages/languages.ts";
import { takeOver } from "../focus.ts";
import { useTexts } from "../language.ts";
import { TroubleNote } from "../trouble-note.tsx";

/** What a message needs. */
export interface MessageEntryProps {
  readonly message: Message;
  /** Whether it says to which area it belongs. */
  readonly showsArea: boolean;
  /** Whether the application is doing something else at the moment. */
  readonly isBusy: boolean;
  /** Why K01 has not noted that the person has seen it. */
  readonly failure: Trouble | undefined;
  readonly onSeen: () => void;
}

/** One message. It is new until K01 has noted that the person has seen it. */
export function MessageEntry({ message, showsArea, isBusy, failure, onSeen }: MessageEntryProps) {
  const texts = useTexts();
  const id = useId();
  const heading = useRef<HTMLHeadingElement>(null);
  const { content, isSeen } = message;
  useEffect(() => {
    if (isSeen) {
      return undefined;
    }
    return () => {
      // The button is gone with which the person has said that they have seen the message.
      takeOver(heading.current, { preventScroll: true });
    };
  }, [isSeen]);
  const language = content.kind === "message" ? content.language : undefined;
  return (
    <article aria-labelledby={id}>
      <h2 dir="auto" id={id} lang={language} ref={heading} tabIndex={-1}>
        {headingOf(content, texts)}
      </h2>
      <p className="quiet">
        {!isSeen && <strong>{texts.message.unseen} · </strong>}
        {aboutOf(message, showsArea, texts).join(" · ")}
      </p>
      <Words content={content} id={message.id} />
      {canBeSeen(message) && (
        <button aria-describedby={id} aria-disabled={isBusy} type="button" onClick={onSeen}>
          {texts.message.seen}
        </button>
      )}
      {failure !== undefined && <TroubleNote trouble={failure} />}
    </article>
  );
}

/** What a message says. Words of others are shown as text, never as HTML. */
function Words({ content, id }: { readonly content: Content; readonly id: string }) {
  const { message: texts, source } = useTexts();
  switch (content.kind) {
    case "message":
      return (
        <>
          <p className="written" dir="auto" lang={content.language}>
            {content.text}
          </p>
          {content.address !== undefined && <Address address={content.address} />}
          {content.address !== undefined && canBeOpened(content.address) && (
            <p className="quiet">{source.new_tab}</p>
          )}
          {content.hasTask && <p>{texts.has_task}</p>}
        </>
      );
    case "task":
      return (
        <>
          <p className="written" dir="auto" lang="">
            {content.title}
          </p>
          <p>{texts.task.not_here}</p>
        </>
      );
    case "incident":
      return (
        <>
          <p>{texts.incident.text}</p>
          <p>{filled(texts.incident.severity, { severity: texts.severity[content.severity] })}</p>
          <Reference name={texts.incident.reference} value={content.incident} />
        </>
      );
    case "data_request":
      return (
        <>
          <p>{texts.data_request[content.outcome]}</p>
          <Reference name={texts.data_request.reference} value={content.request} />
        </>
      );
    case "incomplete":
      return (
        <>
          <p>{texts.incomplete}</p>
          <Reference name={texts.reference} value={id} />
        </>
      );
  }
}

/** An address in full, so that everybody sees where it leads. */
function Address({ address }: { readonly address: string }) {
  return (
    <p className="written">
      {canBeOpened(address) ? (
        <a href={address} rel="noreferrer" target="_blank">
          {address}
        </a>
      ) : (
        <code>{address}</code>
      )}
    </p>
  );
}

/** With what somebody else can find the same thing. */
function Reference({ name, value }: { readonly name: string; readonly value: string }) {
  return (
    <p className="quiet">
      {name}: <code>{value}</code>
    </p>
  );
}

function headingOf(content: Content, { message: texts }: Texts): string {
  return content.kind === "message"
    ? content.subject
    : texts.heading[content.kind === "incomplete" ? content.about : content.kind];
}

/** Returns since when a message is there, and where it comes from. */
function aboutOf({ time, area, workflow }: Message, showsArea: boolean, texts: Texts): string[] {
  const times = new Intl.DateTimeFormat(texts.code, { dateStyle: "medium", timeStyle: "short" });
  const about = [times.format(time)];
  if (workflow !== undefined) {
    about.push(filled(texts.message.workflow, { workflow }));
  }
  if (showsArea && area !== undefined) {
    about.push(filled(texts.access.areas.here, { area }));
  }
  return about;
}
