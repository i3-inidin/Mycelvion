// The way on after something did not work.

import type { Trouble } from "../domain/trouble.ts";
import { useTexts } from "./language.ts";

/** What the button needs. */
export interface AgainButtonProps {
  readonly trouble: Trouble;
  /** Tries again what did not work. */
  readonly onAgain: () => void;
}

/** Lets the person try again. If the page is out of date, only loading it anew can help. */
export function AgainButton({ trouble, onAgain }: AgainButtonProps) {
  const texts = useTexts().trouble;
  const isOutOfDate = trouble.text === "reload" || trouble.text === "other_session";
  return (
    <button
      className="first"
      type="button"
      onClick={() => {
        if (isOutOfDate) {
          location.reload();
        } else {
          onAgain();
        }
      }}
    >
      {isOutOfDate ? texts.load_again : texts.again}
    </button>
  );
}
