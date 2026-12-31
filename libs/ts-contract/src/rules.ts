// The rules of JSON Schema that our contracts use, one for each keyword.

/**
 * Returns what is wrong with a value, or undefined if nothing is. The text names a place in the
 * value and the rule, never the value itself, so it may be logged.
 */
export type Check = (value: unknown, place: string) => string | undefined;

/** The members of a JSON object. */
export type Fields = Readonly<Record<string, unknown>>;

/** Makes a check of a schema. */
export type Compile = (schema: unknown) => Check;

/** Makes the check for a keyword from what stands behind it, and from the schema as a whole. */
export type Rule = (said: unknown, compile: Compile, schema: Fields) => Check;

const DATE = /^\d{4}-\d{2}-\d{2}$/;
const DATE_TIME = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$/;
const DURATION = /^P(?!$)(\d+Y)?(\d+M)?(\d+W)?(\d+D)?(T(?=\d)(\d+H)?(\d+M)?(\d+S)?)?$/;

/** The formats of our contracts. "binary" says how a body is sent, so there is nothing to check. */
const FORMATS = new Map<string, (text: string) => boolean>([
  ["binary", () => true],
  ["date", (text) => DATE.test(text) && !Number.isNaN(Date.parse(text))],
  ["date-time", (text) => DATE_TIME.test(text) && !Number.isNaN(Date.parse(text))],
  ["duration", (text) => DURATION.test(text)],
  ["email", (text) => /^[^\s@]+@[^\s@]+$/.test(text)],
  ["uri", (text) => URL.canParse(text)],
  ["uri-reference", (text) => URL.canParse(text, "https://example.org")],
]);

const text = limitedTo((value) => typeof value === "string");
const number = limitedTo((value) => typeof value === "number");
const list = limitedTo(isList);
const object = limitedTo(isObject);

/** The rules by keyword. "then" and "else" belong to "if" and have none of their own. */
export const RULES: Readonly<Record<string, Rule>> = {
  type(said) {
    const kinds = [said].flat().map(String);
    return demand(
      (value) => kinds.some((kind) => isA(kind, value)),
      `is not of the type ${kinds.join(" or ")}`,
    );
  },
  const: (said) => demand((value) => isSame(value, said), "is not the value of the contract"),
  enum(said) {
    const values = listed(said);
    return demand(
      (value) => values.some((each) => isSame(value, each)),
      "is none of the values of the contract",
    );
  },

  minLength: (said) =>
    text((value) => lengthOf(value) >= Number(said), `is shorter than ${String(said)}`),
  maxLength: (said) =>
    text((value) => lengthOf(value) <= Number(said), `is longer than ${String(said)}`),
  pattern(said) {
    const pattern = new RegExp(String(said), "u");
    return text((value) => pattern.test(value), "does not match its pattern");
  },
  format(said) {
    const format = FORMATS.get(String(said));
    if (format === undefined) {
      throw new TypeError(`the format ${String(said)} is not known`);
    }
    return text(format, `is no ${String(said)}`);
  },

  minimum: (said) => number((value) => value >= Number(said), `is less than ${String(said)}`),
  maximum: (said) => number((value) => value <= Number(said), `is more than ${String(said)}`),

  minItems: (said) =>
    list((items) => items.length >= Number(said), `has fewer than ${String(said)} items`),
  maxItems: (said) =>
    list((items) => items.length <= Number(said), `has more than ${String(said)} items`),
  uniqueItems: (said) =>
    list((items) => said !== true || !hasTwins(items), "has the same item more than once"),
  items(said, compile) {
    const check = compile(said);
    return (value, place) =>
      isList(value)
        ? firstFault(value.entries(), ([at, item]) => check(item, `${place}/${String(at)}`))
        : undefined;
  },

  minProperties: (said) =>
    object(
      (value) => Object.keys(value).length >= Number(said),
      `has fewer than ${String(said)} members`,
    ),
  maxProperties: (said) =>
    object(
      (value) => Object.keys(value).length <= Number(said),
      `has more than ${String(said)} members`,
    ),
  required(said) {
    const names = listed(said).map(String);
    return every(
      names.map((name) => object((value) => Object.hasOwn(value, name), `lacks ${name}`)),
    );
  },
  properties(said, compile) {
    const checks = Object.entries(said as Fields).map(
      ([name, schema]) => [name, compile(schema)] as const,
    );
    return (value, place) =>
      isObject(value)
        ? firstFault(checks, ([name, check]) =>
            Object.hasOwn(value, name) ? check(value[name], `${place}/${name}`) : undefined,
          )
        : undefined;
  },
  additionalProperties(said, compile, schema) {
    const check = compile(said);
    const named = new Set(Object.keys(schema["properties"] ?? {}));
    return (value, place) =>
      isObject(value)
        ? firstFault(Object.entries(value), ([name, member]) =>
            named.has(name) ? undefined : check(member, `${place}/${name}`),
          )
        : undefined;
  },
  propertyNames(said, compile) {
    const check = compile(said);
    return (value, place) =>
      isObject(value)
        ? firstFault(Object.keys(value), (name) => check(name, `the name of ${place}/${name}`))
        : undefined;
  },
  dependentRequired(said, compile) {
    const pairs = Object.entries(said as Fields);
    return every(
      pairs.map(([name, others]) =>
        compile({ if: { type: "object", required: [name] }, then: { required: others } }),
      ),
    );
  },

  allOf: (said, compile) => every(listed(said).map(compile)),
  anyOf(said, compile) {
    const checks = listed(said).map(compile);
    return demand(
      (value) => checks.some((check) => passes(check, value)),
      "has none of the forms of the contract",
    );
  },
  oneOf(said, compile) {
    const checks = listed(said).map(compile);
    return demand(
      (value) => checks.filter((check) => passes(check, value)).length === 1,
      "does not have exactly one of the forms of the contract",
    );
  },
  not(said, compile) {
    const check = compile(said);
    return demand((value) => !passes(check, value), "has a form that the contract excludes");
  },
  if(said, compile, schema) {
    const condition = compile(said);
    const then = compile(schema["then"] ?? true);
    const otherwise = compile(schema["else"] ?? true);
    return (value, place) => (passes(condition, value) ? then : otherwise)(value, place);
  },
};

/** Joins checks; the first fault counts. */
export function every(checks: readonly Check[]): Check {
  return (value, place) => firstFault(checks, (check) => check(value, place));
}

/** Makes a check that has to hold for every value. */
export function demand(holds: (value: unknown) => boolean, fault: string): Check {
  return (value, place) => (holds(value) ? undefined : `${place} ${fault}`);
}

/**
 * Returns a way to make checks for values of one kind. Every other value passes them: it is for the
 * keyword "type" to refuse it.
 */
function limitedTo<T>(isKind: (value: unknown) => value is T) {
  return (holds: (value: T) => boolean, fault: string): Check =>
    demand((value) => !isKind(value) || holds(value), fault);
}

function firstFault<T>(
  parts: Iterable<T>,
  check: (part: T) => string | undefined,
): string | undefined {
  for (const part of parts) {
    const fault = check(part);
    if (fault !== undefined) {
      return fault;
    }
  }
  return undefined;
}

function passes(check: Check, value: unknown): boolean {
  return check(value, "") === undefined;
}

function isA(kind: string, value: unknown): boolean {
  switch (kind) {
    case "null":
      return value === null;
    case "array":
      return isList(value);
    case "object":
      return isObject(value);
    case "integer":
      return Number.isInteger(value);
    default:
      return typeof value === kind;
  }
}

function isList(value: unknown): value is readonly unknown[] {
  return Array.isArray(value);
}

function isObject(value: unknown): value is Fields {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** Returns the list that has to stand behind a keyword. */
function listed(said: unknown): readonly unknown[] {
  if (!isList(said)) {
    throw new TypeError("a keyword of a schema lacks its list");
  }
  return said;
}

/** Counts the characters of a text as JSON Schema does it, one for each code point. */
function lengthOf(value: string): number {
  return Array.from(value).length;
}

function hasTwins(items: readonly unknown[]): boolean {
  return items.some((item, at) => items.slice(at + 1).some((other) => isSame(item, other)));
}

/** Tells whether two JSON values are the same, whatever the order of their members. */
function isSame(one: unknown, other: unknown): boolean {
  if (isList(one) && isList(other)) {
    return one.length === other.length && one.every((item, at) => isSame(item, other[at]));
  }
  if (isObject(one) && isObject(other)) {
    const names = Object.keys(one);
    return (
      names.length === Object.keys(other).length &&
      names.every((name) => Object.hasOwn(other, name) && isSame(one[name], other[name]))
    );
  }
  return one === other;
}
