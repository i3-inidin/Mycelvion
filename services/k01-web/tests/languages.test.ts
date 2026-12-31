// Tests that every language says the same.

import assert from "node:assert/strict";
import { test } from "node:test";

import { filled, languageFor, LANGUAGES, textsOf } from "../src/languages/languages.ts";

test("every language has all texts, with places for the same values", () => {
  const expected = placesOf(textsOf("en"));
  assert.ok(expected.length > 20);
  for (const [language, texts] of LANGUAGES) {
    assert.deepEqual(placesOf(texts), expected, language);
  }
});

test("a person gets the first of their languages that is there", () => {
  assert.equal(languageFor(["et", "de-AT", "en"]), "de");
  assert.equal(languageFor(["EN-gb", "de"]), "en");
  assert.equal(languageFor(["et", "fi"]), "en");
  assert.equal(languageFor([]), "en");
  assert.throws(() => textsOf("et"), /no texts in the language et/);
});

test("no text goes out without its values", () => {
  assert.equal(filled("{a} of {b_c}", { a: "1", b_c: "2" }), "1 of 2");
  assert.throws(() => filled("{a} of {b}", { a: "1" }), /a value for b/);
});

/** Returns the names of all texts, each with the places for values in it. */
function placesOf(texts: object, path = ""): string[] {
  return Object.entries(texts)
    .flatMap(([name, text]: [string, unknown]) => {
      if (typeof text === "object" && text !== null) {
        return placesOf(text, `${path}${name}.`);
      }
      assert.ok(typeof text === "string" && text.trim() !== "", `${path}${name} has no text`);
      return [[path + name, ...(text.match(/\{[a-z_]+\}/g) ?? []).sort()].join(" ")];
    })
    .sort();
}
