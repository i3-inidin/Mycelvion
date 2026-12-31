// What people see who are signed in: the way to every page, and the page that is open.

import { useEffect, useState } from "react";

import type { Access, AccessState } from "../domain/access/access.ts";
import type { Assistant } from "../domain/conversation/conversation.ts";
import { Inbox, type Post } from "../domain/messages/inbox.ts";
import { MESSAGES, type Places, QUESTIONS } from "../domain/places.ts";
import { SessionBar } from "./access/session-bar.tsx";
import { ConversationPage } from "./conversation/conversation-page.tsx";
import { Headline } from "./headline.tsx";
import { useTexts } from "./language.ts";
import { MessagesPage } from "./messages/messages-page.tsx";
import { Navigation } from "./navigation.tsx";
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
 * nothing stays when the person signs out.
 */
export function SignedIn({ access, assistant, places, post, state }: SignedInProps) {
  const { application, messages, trouble } = useTexts();
  const [inbox] = useState(() => new Inbox(post));
  const page = useChanging(places.open);
  useEffect(() => {
    void inbox.look();
  }, [inbox]);
  useTitle(page === MESSAGES ? `${messages.heading} · ${application.name}` : application.name);
  return (
    <>
      <header>
        <p className="name">{application.name}</p>
        <SessionBar access={access} state={state} />
        <Navigation inbox={inbox} page={page} places={places} />
      </header>
      <main>
        <ConversationPage assistant={assistant} isOpen={page === QUESTIONS} />
        {page === MESSAGES && <MessagesPage inbox={inbox} session={state.session} />}
        {page !== MESSAGES && page !== QUESTIONS && (
          <>
            <Headline>{application.name}</Headline>
            <p>{trouble.text.not_available_yet}</p>
          </>
        )}
      </main>
    </>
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
