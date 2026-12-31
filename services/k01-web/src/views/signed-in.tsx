// What people see who are signed in: the way to every page, and the page that is open.

import { useEffect, useState } from "react";

import type { Access, AccessState } from "../domain/access/access.ts";
import type { Assistant } from "../domain/conversation/conversation.ts";
import { Inbox, type Post } from "../domain/messages/inbox.ts";
import { MESSAGES, type Places, QUESTIONS } from "../domain/places.ts";
import { filled } from "../languages/languages.ts";
import { AreaWay, useOpening } from "./access/area-way.tsx";
import { EndingNote } from "./access/ending-note.tsx";
import { usePlace } from "./access/place.ts";
import { SessionBar } from "./access/session-bar.tsx";
import { ConversationPage } from "./conversation/conversation-page.tsx";
import { Headline } from "./headline.tsx";
import { useTexts } from "./language.ts";
import { MessagesPage } from "./messages/messages-page.tsx";
import { Navigation } from "./navigation.tsx";
import { timeOf } from "./times.ts";
import { useChanging } from "./use-changing.ts";

/** What people need who are signed in. */
export interface SignedInProps {
  readonly access: Access;
  readonly assistant: Assistant;
  readonly places: Places;
  readonly post: Post;
  readonly state: Extract<AccessState, { readonly kind: "signed_in" }>;
}

/**
 * The pages for people who are signed in. The conversation stays there while another page is open;
 * nothing stays when the session ends. While nobody knows whether it goes on, nothing can be seen.
 */
export function SignedIn({ access, assistant, places, post, state }: SignedInProps) {
  const { access: accessTexts, application, code, messages, trouble } = useTexts();
  const [inbox] = useState(() => new Inbox(post));
  const page = useChanging(places.open);
  const { watch } = access;
  const ending = useChanging(watch.state);
  const isHidden = ending.kind === "checking";
  const keepPlace = usePlace(watch, ending.kind);
  const opening = useOpening(state.session);
  useEffect(() => {
    void inbox.look();
    return watch.glimpse.follow(() => {
      const glimpse = watch.glimpse.now();
      if (glimpse !== undefined) {
        inbox.hear(glimpse.count, glimpse.asked);
      }
    });
  }, [inbox, watch]);
  let about = page === MESSAGES ? messages.heading : undefined;
  if (ending.kind === "ending") {
    // Whoever works in another window sees only the title of this tab.
    about = filled(accessTexts.ending.text, { time: timeOf(ending.at, code) });
  }
  useTitle(about === undefined ? application.name : `${about} · ${application.name}`);
  return (
    <AreaWay value={opening.way}>
      <header hidden={isHidden}>
        <p className="name">{application.name}</p>
        <SessionBar access={access} opening={opening} state={state} />
        <Navigation inbox={inbox} page={page} places={places} />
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
        {page !== MESSAGES && page !== QUESTIONS && (
          <>
            <Headline>{application.name}</Headline>
            <p>{trouble.text.not_available_yet}</p>
          </>
        )}
      </main>
    </AreaWay>
  );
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
