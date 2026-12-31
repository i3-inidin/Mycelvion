// The texts of the application, and which language a person gets.

import de from "./de.json" with { type: "json" };
import en from "./en.json" with { type: "json" };

/** All texts of the application in one language. */
export type Texts = typeof en;

/** The languages of the application, by the names that browsers use. */
export const LANGUAGES: ReadonlyMap<string, Texts> = new Map([
  ["de", de],
  ["en", en],
]);

/** The language for everybody who reads none of the others. */
const EVERYBODY = "en";

/** Returns the first of the languages of a person that the application has. */
export function languageFor(wanted: readonly string[]): string {
  const languages = wanted.map((each) => each.toLowerCase().replace(/-.*$/, ""));
  return languages.find((each) => LANGUAGES.has(each)) ?? EVERYBODY;
}

/** Returns the language in which a person works, in two letters, if their browser names one. */
export function ownLanguageOf([first = ""]: readonly string[]): string | undefined {
  return /^[a-z]{2}(?=-|$)/i.exec(first)?.[0].toLowerCase();
}

/** Returns the texts of a language that languageFor has chosen. */
export function textsOf(language: string): Texts {
  const texts = LANGUAGES.get(language);
  if (texts === undefined) {
    throw new Error(`there are no texts in the language ${language}`);
  }
  return texts;
}

/** Puts values into the places of a text, such as {area}. */
export function filled(text: string, values: Readonly<Record<string, string>>): string {
  return text.replaceAll(/\{([a-z_]+)\}/g, (_, name: string) => {
    const value = values[name];
    if (value === undefined) {
      throw new Error(`the text needs a value for ${name}`);
    }
    return value;
  });
}
