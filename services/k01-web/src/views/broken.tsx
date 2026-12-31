// What a person sees after a fault of the application itself.

import { Headline } from "./headline.tsx";
import { useTexts } from "./language.ts";

/** Tells the person to load the page again, because the application cannot go on. */
export function Broken() {
  const { trouble } = useTexts();
  return (
    <main>
      <Headline>{trouble.heading}</Headline>
      <p role="alert">{trouble.text.reload}</p>
      <button
        type="button"
        onClick={() => {
          location.reload();
        }}
      >
        {trouble.load_again}
      </button>
    </main>
  );
}
