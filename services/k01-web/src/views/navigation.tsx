// The way to every page of the application.

import type { MouseEvent } from "react";

import type { Inbox, InboxState } from "../domain/messages/inbox.ts";
import { MESSAGES, type Places, QUESTIONS } from "../domain/places.ts";
import { filled, type Texts } from "../languages/languages.ts";
import { useTexts } from "./language.ts";
import { useChanging } from "./use-changing.ts";

/** What the navigation needs. */
export interface NavigationProps {
  readonly inbox: Inbox;
  /** The address of the page that is open. */
  readonly page: string;
  readonly places: Places;
}

/** Leads to every page, and says how many messages the person has not seen. */
export function Navigation({ inbox, page, places }: NavigationProps) {
  const texts = useTexts();
  const state = useChanging(inbox.state);

  function wayTo(to: string, name: string) {
    return (
      <a
        aria-current={page === to ? "page" : undefined}
        href={to}
        onClick={(event) => {
          if (isForThisTab(event)) {
            event.preventDefault();
            places.goTo(to);
          }
        }}
      >
        {name}
      </a>
    );
  }

  return (
    <nav aria-label={texts.navigation.label}>
      {wayTo(QUESTIONS, texts.navigation.questions)}
      {wayTo(MESSAGES, nameOf(state, texts))}
    </nav>
  );
}

/** Returns the name of the messages, with everything about them that the person has to know. */
function nameOf(state: InboxState, { code, messages, navigation }: Texts): string {
  if (state.kind === "looking") {
    return messages.heading;
  }
  if (state.kind === "failed") {
    return `${messages.heading} (${navigation.unknown})`;
  }
  const { unseen, elsewhere } = state.part;
  const others = elsewhere.reduce((sum, each) => sum + each.unseen, 0);
  const numbers = new Intl.NumberFormat(code);
  const about = [
    ...(unseen > 0 ? [filled(navigation.unseen, { number: numbers.format(unseen) })] : []),
    ...(others > 0 ? [filled(navigation.elsewhere, { number: numbers.format(others) })] : []),
  ];
  return about.length === 0 ? messages.heading : `${messages.heading} (${about.join(", ")})`;
}

/** Tells whether a click opens a page here, and not in a new tab or window. */
function isForThisTab({ button, altKey, ctrlKey, metaKey, shiftKey }: MouseEvent): boolean {
  return button === 0 && !altKey && !ctrlKey && !metaKey && !shiftKey;
}
