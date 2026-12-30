// Checks values that come from outside the program, field by field.

/** Tells whether a value has the form that a contract asks for. */
export type Check = (value: unknown) => boolean;

/** A check for every field of a type; the compiler makes sure that none is missing. */
export type Fields<T> = Readonly<Record<keyof T, Check>>;

/** Accepts a text. */
export const isText: Check = (value) => typeof value === "string";

/** Accepts true and false. */
export const isFlag: Check = (value) => typeof value === "boolean";

/** Accepts a whole number from zero on. */
export const isCount: Check = (value) => Number.isSafeInteger(value) && Number(value) >= 0;

/** Accepts one of the given texts. */
export function isOneOf(texts: readonly string[]): Check {
  return (value) => typeof value === "string" && texts.includes(value);
}

/** Accepts a text with the given form. */
export function isLike(pattern: RegExp): Check {
  return (value) => typeof value === "string" && pattern.test(value);
}

/** Accepts a field that is left out, or one that passes the check. */
export function isOptional(check: Check): Check {
  return (value) => value === undefined || check(value);
}

/** Accepts a list in which every item passes the check. */
export function isListOf(check: Check): Check {
  return (value) => Array.isArray(value) && value.every(check);
}

/** Accepts an object in which every field passes its check. */
export function isObjectOf(fields: Readonly<Record<string, Check>>): Check {
  return (value) => faultyField(value, fields) === undefined;
}

/**
 * Returns the name of the first field that does not pass its check, or undefined if all do. A value
 * that is no object has no fields, so the first required one is named.
 */
export function faultyField(
  value: unknown,
  fields: Readonly<Record<string, Check>>,
): string | undefined {
  const known = new Map<string, unknown>(Object.entries(Object(value) as object));
  return Object.entries(fields).find(([name, check]) => !check(known.get(name)))?.[0];
}
