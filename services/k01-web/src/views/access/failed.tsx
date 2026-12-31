// The page for the case that nobody can say whether the person is signed in.

import type { Access } from "../../domain/access/access.ts";
import type { Trouble } from "../../domain/trouble.ts";
import { AgainButton } from "../again-button.tsx";
import { Headline } from "../headline.tsx";
import { useTexts } from "../language.ts";
import { TroubleNote } from "../trouble-note.tsx";

/** What the page needs. */
export interface FailedProps {
  readonly access: Access;
  readonly trouble: Trouble;
}

/** Says what did not work, and lets the person try again. */
export function Failed({ access, trouble }: FailedProps) {
  const texts = useTexts().trouble;
  return (
    <>
      <Headline>{texts.heading}</Headline>
      <TroubleNote trouble={trouble} />
      <AgainButton
        trouble={trouble}
        onAgain={() => {
          void access.enter();
        }}
      />
    </>
  );
}
