// The page for somebody who is not signed in and whom the application does not lead to the sign-in.

import type { Access, SignedOut as Why } from "../../domain/access/access.ts";
import { Headline } from "../headline.tsx";
import { useTexts } from "../language.ts";

/** Says why nobody is signed in, and lets the person sign in. */
export function SignedOut({ access, why }: { readonly access: Access; readonly why: Why }) {
  const texts = useTexts().access;
  return (
    <>
      <Headline>{texts[why].heading}</Headline>
      <p>{texts[why].text}</p>
      <button
        className="first"
        type="button"
        onClick={() => {
          access.signIn();
        }}
      >
        {texts.sign_in}
      </button>
    </>
  );
}
