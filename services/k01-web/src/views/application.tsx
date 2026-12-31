// Everything that a person sees, by whether they are signed in.

import type { About } from "../domain/about.ts";
import type { Access, AccessState } from "../domain/access/access.ts";
import type { Assistant } from "../domain/conversation/conversation.ts";
import { filled } from "../languages/languages.ts";
import { Failed } from "./access/failed.tsx";
import { SessionBar } from "./access/session-bar.tsx";
import { SignedOut } from "./access/signed-out.tsx";
import { ConversationPage } from "./conversation/conversation-page.tsx";
import { Headline } from "./headline.tsx";
import { useTexts } from "./language.ts";
import { useChanging } from "./use-changing.ts";

const SOURCE = "https://github.com/i3-inidin/Mycelvion";

/** What the application needs. */
export interface ApplicationProps {
  readonly about: About;
  readonly access: Access;
  readonly assistant: Assistant;
  /** The page that the person has opened, as a path. */
  readonly page: string;
}

/** Everything that a person sees. */
export function Application({ about, access, assistant, page }: ApplicationProps) {
  const texts = useTexts();
  const state = useChanging(access.state);
  return (
    <>
      <header>
        <p className="name">{texts.application.name}</p>
        {state.kind === "signed_in" && <SessionBar access={access} state={state} />}
      </header>
      <main>
        <Content access={access} assistant={assistant} page={page} state={state} />
      </main>
      <footer>
        <p>{filled(texts.application.version, { version: about.version })}</p>
        <a href={SOURCE}>{texts.application.source}</a>
        <a href={about.licences}>{texts.application.licences}</a>
      </footer>
    </>
  );
}

/** What the content needs. */
interface ContentProps extends Omit<ApplicationProps, "about"> {
  readonly state: AccessState;
}

function Content({ access, assistant, page, state }: ContentProps) {
  const texts = useTexts();
  switch (state.kind) {
    case "starting":
      return <p role="status">{texts.access.starting}</p>;
    case "signed_in":
      return page === "/" ? (
        <ConversationPage assistant={assistant} />
      ) : (
        <>
          <Headline>{texts.application.name}</Headline>
          <p>{texts.trouble.text.not_available_yet}</p>
        </>
      );
    case "signed_out":
      return <SignedOut access={access} why={state.why} />;
    case "failed":
      return <Failed access={access} trouble={state.trouble} />;
  }
}
