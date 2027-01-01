// What people see who are signed in: the way to every page, and the page that is open.

import { useEffect, useMemo, useState } from "react";

import type { Access, AccessState } from "../domain/access/access.ts";
import { isEverywhere } from "../domain/access/standstill.ts";
import type { Watch } from "../domain/access/watch.ts";
import type { Assistant } from "../domain/conversation/conversation.ts";
import { HaltBook } from "../domain/halts/book.ts";
import type { Halts } from "../domain/halts/halts.ts";
import { Inbox, type Post } from "../domain/messages/inbox.ts";
import { HALTS, MESSAGES, type Places, QUESTIONS } from "../domain/places.ts";
import { filled, type Texts } from "../languages/languages.ts";
import { AreaWay, useOpening } from "./access/area-way.tsx";
import { EndingNote } from "./access/ending-note.tsx";
import { StandpointHere } from "./access/other-area.tsx";
import { usePlace } from "./access/place.ts";
import { SessionBar } from "./access/session-bar.tsx";
import { StandstillNote } from "./access/standstill-note.tsx";
import { ConversationPage } from "./conversation/conversation-page.tsx";
import { HaltsPage } from "./halts/halts-page.tsx";
import { Headline } from "./headline.tsx";
import { useTexts } from "./language.ts";
import { MessagesPage } from "./messages/messages-page.tsx";
import { Navigation } from "./navigation.tsx";
import { timeOf } from "./times.ts";
import { useChanging } from "./use-changing.ts";

/** Milliseconds after which K01 knows of a halt that K14 has taken (K14 LLD 3.1). */
const SPREADING = 3_000;

/** The pages that this version has. */
const PAGES: ReadonlySet<string> = new Set([QUESTIONS, MESSAGES, HALTS]);

/** What people need who are signed in. */
export interface SignedInProps {
  readonly access: Access;
  readonly assistant: Assistant;
  readonly halts: Halts;
  readonly places: Places;
  readonly post: Post;
  readonly state: Extract<AccessState, { readonly kind: "signed_in" }>;
}

/**
 * The pages for people who are signed in. The conversation stays there while another page is open;
 * nothing stays when the session ends. While nobody knows whether it goes on, nothing can be seen.
 */
export function SignedIn({ access, assistant, halts, places, post, state }: SignedInProps) {
  const texts = useTexts();
  const { access: accessTexts, application, code } = texts;
  const [inbox] = useState(() => new Inbox(post));
  const page = useChanging(places.open);
  const { watch } = access;
  const [book] = useState(() => bookFor(halts, state.session.person, watch));
  const halted = useChanging(watch.halted);
  const ending = useChanging(watch.state);
  const isHidden = ending.kind === "checking";
  const keepPlace = usePlace(watch, ending.kind);
  const opening = useOpening(state.session);
  const { area } = state.session;
  const standpoint = useMemo(() => ({ access, area }), [access, area]);
  useEffect(() => {
    void inbox.look();
    return watch.glimpse.follow(() => {
      const glimpse = watch.glimpse.now();
      if (glimpse !== undefined) {
        inbox.hear(glimpse.count, glimpse.asked);
      }
    });
  }, [inbox, watch]);
  useEffect(() => {
    if (page !== HALTS) {
      // Only there something is left that belongs to the area before.
      watch.goOnElsewhere();
    }
  }, [page, watch]);
  let about = headingOf(page, texts);
  if (ending.kind === "ending") {
    // Whoever works in another window sees only the title of this tab.
    about = filled(accessTexts.ending.text, { time: timeOf(ending.at, code) });
  }
  useTitle(about === undefined ? application.name : `${about} · ${application.name}`);
  return (
    <AreaWay value={isEverywhere(halted) ? undefined : opening.way}>
      <header hidden={isHidden}>
        <p className="name">{application.name}</p>
        <SessionBar access={access} opening={opening} state={state} />
        <Navigation inbox={inbox} page={page} places={places} />
        <StandstillNote halted={halted} />
      </header>
      {ending.kind === "ending" && (
        <EndingNote state={ending} watch={watch} onArrival={keepPlace} />
      )}
      {isHidden && (
        <main>
          <p role="status">{accessTexts.starting}</p>
        </main>
      )}
      <main hidden={isHidden}>
        <ConversationPage
          assistant={assistant}
          isOpen={page === QUESTIONS}
          whereabouts={watch.area}
        />
        {page === MESSAGES && <MessagesPage inbox={inbox} session={state.session} />}
        {page === HALTS && (
          <StandpointHere value={standpoint}>
            <HaltsPage area={area} book={book} />
          </StandpointHere>
        )}
        {!PAGES.has(page) && (
          <>
            <Headline>{application.name}</Headline>
            <p>{texts.trouble.text.not_available_yet}</p>
          </>
        )}
      </main>
    </AreaWay>
  );
}

/** Returns the book in which a person finds the halts. */
function bookFor(halts: Halts, person: string, watch: Watch): HaltBook {
  return new HaltBook(halts, person, {
    changed: () => {
      setTimeout(() => {
        watch.wake();
      }, SPREADING);
    },
    explain: (trouble) => watch.explain(trouble),
  });
}

/** Returns the name of the page that is open, if it has another one than the application. */
function headingOf(page: string, { halts, messages }: Texts): string | undefined {
  switch (page) {
    case HALTS:
      return halts.heading;
    case MESSAGES:
      return messages.heading;
    default:
      return undefined;
  }
}

/** Gives the window the name of the page that is open. */
function useTitle(title: string): void {
  useEffect(() => {
    const before = document.title;
    document.title = title;
    return () => {
      document.title = before;
    };
  }, [title]);
}
