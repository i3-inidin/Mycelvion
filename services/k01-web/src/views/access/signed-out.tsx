// The page for somebody who is not signed in and whom the application does not lead to the sign-in.

import type { Access, AccessState } from "../../domain/access/access.ts";
import { AgainButton } from "../again-button.tsx";
import { Headline } from "../headline.tsx";
import { useTexts } from "../language.ts";
import { TroubleNote } from "../trouble-note.tsx";

/** What the page needs. */
export interface SignedOutProps {
  readonly access: Access;
  readonly state: Extract<AccessState, { readonly kind: "signed_out" }>;
}

/** Says why nobody is signed in, and lets the person sign in. */
export function SignedOut({ access, state }: SignedOutProps) {
  const { why, trouble, isFromLink } = state;
  const texts = useTexts().access;
  return (
    <>
      <Headline>{texts[why].heading}</Headline>
      <p>{texts[why].text}</p>
      {trouble !== undefined && (
        <>
          <TroubleNote trouble={trouble} />
          <AgainButton
            trouble={trouble}
            onAgain={() => {
              void access.endAgain();
            }}
          />
        </>
      )}
      {isFromLink && <p>{texts.link.text}</p>}
      <button
        className={trouble === undefined ? "first" : undefined}
        type="button"
        onClick={() => {
          access.signIn();
        }}
      >
        {texts.sign_in}
      </button>
      {isFromLink && (
        <button
          type="button"
          onClick={() => {
            access.signInAnotherWay();
          }}
        >
          {texts.link.another_way}
        </button>
      )}
    </>
  );
}
