// The page for the case that nobody can say whether the person is signed in.

import type { Access } from "../../domain/access/access.ts";
import type { Trouble } from "../../domain/trouble.ts";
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
  const isOutOfDate = trouble.text === "reload";
  return (
    <>
      <Headline>{texts.heading}</Headline>
      <TroubleNote trouble={trouble} />
      <button
        className="first"
        type="button"
        onClick={() => {
          if (isOutOfDate) {
            location.reload();
          } else {
            void access.enter();
          }
        }}
      >
        {isOutOfDate ? texts.load_again : texts.again}
      </button>
    </>
  );
}
