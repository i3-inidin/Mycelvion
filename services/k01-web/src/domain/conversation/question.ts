// What can be asked.

/** The longest question that the contract allows, in characters. */
export const LONGEST_QUESTION = 8000;

/** The longest question that is a heading as a whole, in characters. */
const LONGEST_HEADING = 150;

/** What is wrong with a question. */
export type QuestionFault = "empty" | "too_long";

/** Returns what is wrong with a question, or undefined if it can be asked. */
export function faultIn(question: string): QuestionFault | undefined {
  if (question.trim() === "") {
    return "empty";
  }
  return lengthOf(question) > LONGEST_QUESTION ? "too_long" : undefined;
}

/** Returns the number of characters, as the contract counts them. */
export function lengthOf(question: string): number {
  return Array.from(question).length;
}

/** Returns the begin of a question if it is too long for a heading. */
export function beginOf(question: string): string | undefined {
  const characters = Array.from(question);
  return characters.length > LONGEST_HEADING
    ? `${characters.slice(0, LONGEST_HEADING).join("")}…`
    : undefined;
}
