// Everything that a person sees, by whether they are signed in.

import type { About } from "../domain/about.ts";
import type { Access, AccessState } from "../domain/access/access.ts";
import type { Assistant } from "../domain/conversation/conversation.ts";
import type { Halts } from "../domain/halts/halts.ts";
import type { Post } from "../domain/messages/inbox.ts";
import type { Places } from "../domain/places.ts";
import { filled } from "../languages/languages.ts";
import { Failed } from "./access/failed.tsx";
import { SignedOut } from "./access/signed-out.tsx";
import { useTexts } from "./language.ts";
import { SignedIn } from "./signed-in.tsx";
import { useChanging } from "./use-changing.ts";

const SOURCE = "https://github.com/i3-inidin/Mycelvion";

/** What the application needs. */
export interface ApplicationProps {
  readonly about: About;
  readonly access: Access;
  readonly assistant: Assistant;
  readonly halts: Halts;
  readonly places: Places;
  readonly post: Post;
}

/** Everything that a person sees. */
export function Application(props: ApplicationProps) {
  const { about, access, assistant, halts, places, post } = props;
  const texts = useTexts();
  const state = useChanging(access.state);
  return (
    <>
      {state.kind === "signed_in" ? (
        <SignedIn
          access={access}
          assistant={assistant}
          halts={halts}
          places={places}
          post={post}
          state={state}
        />
      ) : (
        <>
          <header>
            <p className="name">{texts.application.name}</p>
          </header>
          <main>
            <Outside access={access} state={state} />
          </main>
        </>
      )}
      <footer>
        <p>{filled(texts.application.version, { version: about.version })}</p>
        <a href={SOURCE}>{texts.application.source}</a>
        <a href={about.licences}>{texts.application.licences}</a>
      </footer>
    </>
  );
}

/** What somebody needs who is not signed in. */
interface OutsideProps {
  readonly access: Access;
  readonly state: Exclude<AccessState, { readonly kind: "signed_in" }>;
}

/** What people see who are not signed in, or of whom nobody can say it yet. */
function Outside({ access, state }: OutsideProps) {
  const texts = useTexts();
  switch (state.kind) {
    case "starting":
    case "leaving":
      return <p role="status">{texts.access.starting}</p>;
    case "signed_out":
      // Another reason is another page, so whoever has lost the focus goes on at its heading.
      return <SignedOut key={state.why} access={access} state={state} />;
    case "failed":
      return <Failed access={access} trouble={state.trouble} />;
  }
}
