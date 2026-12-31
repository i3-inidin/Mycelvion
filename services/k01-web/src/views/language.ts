// The language of the views.

import { createContext, useContext } from "react";

import type { Texts } from "../languages/languages.ts";

/** Gives the texts of one language to everything inside it. */
export const Language = createContext<Texts | undefined>(undefined);

/** Returns the texts for a view. */
export function useTexts(): Texts {
  const texts = useContext(Language);
  if (texts === undefined) {
    throw new Error("the view is not inside of Language");
  }
  return texts;
}
