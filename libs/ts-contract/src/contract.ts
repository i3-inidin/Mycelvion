// A contract with its operations, and the checks for everything that goes in and comes out. It is
// read from what tools/contracts/generate.py writes (I-21).

import { type Check, type Compile, demand, every, type Fields, RULES } from "./rules.ts";

/** Keywords that only explain something, and the two that belong to "if". */
const WITHOUT_RULE = new Set([
  "$comment",
  "contentEncoding",
  "contentMediaType",
  "contentSchema",
  "default",
  "deprecated",
  "description",
  "discriminator",
  "else",
  "example",
  "examples",
  "readOnly",
  "then",
  "title",
  "writeOnly",
]);

/** The names of schemas by the media type of a body, or by the name of an event. */
export type Schemas = Readonly<Record<string, string>>;

/** One parameter of an operation. */
export interface Parameter {
  readonly name: string;
  readonly in: "path" | "query" | "header";
  readonly required: boolean;
  readonly schema: string;
}

/** One operation of a contract. */
export interface Operation {
  readonly id: string;
  readonly method: string;
  readonly path: string;
  /** What a caller has to show; one of the lists is enough. */
  readonly security: readonly (readonly string[])[];
  readonly parameters: readonly Parameter[];
  readonly request: { readonly required: boolean; readonly content: Schemas } | null;
  /** The answers by status. */
  readonly responses: Readonly<Record<string, Schemas>>;
  readonly events?: Schemas;
}

/** Something that goes in or comes out does not follow the contract. */
export class Fault extends Error {
  override readonly name = "Fault";
}

/** What this library reads of a generated file. */
interface Generated {
  readonly contract: string;
  readonly version: string;
  readonly operations: readonly Operation[];
  readonly schemas: { readonly $defs: Fields };
}

/** The operations of a contract, and the checks for what they send and receive. */
export class Contract {
  /** The identifier, e.g. k01.web.v1. */
  readonly id: string;
  /** The version of the file, e.g. 0.1.0. */
  readonly version: string;
  /** All operations, in the order of the file. */
  readonly operations: readonly Operation[];
  readonly #checks: ReadonlyMap<string, Check>;

  private constructor({ contract, version, operations, schemas }: Generated) {
    this.id = contract;
    this.version = version;
    this.operations = operations;
    this.#checks = checksOf(schemas.$defs);
  }

  /**
   * Reads the JSON that tools/contracts/generate.py has made of a contract. Throws a TypeError if
   * it belongs to another contract, or if a schema has a keyword that this library does not know:
   * without its rule, wrong values would pass.
   */
  static load(id: string, generated: unknown): Contract {
    const document = Object(generated) as Partial<Generated>;
    if (document.contract !== id || !Array.isArray(document.operations)) {
      throw new TypeError(`these are not the operations of ${id}`);
    }
    return new Contract(document as Generated);
  }

  /** Returns an operation. Throws a TypeError if the contract does not have it. */
  operation(id: string): Operation {
    const found = this.operations.find((operation) => operation.id === id);
    if (found === undefined) {
      throw new TypeError(`${this.id} has no operation ${id}`);
    }
    return found;
  }

  /** Throws a Fault if a value does not follow a schema; it calls the value by the given name. */
  check(schema: string, value: unknown, name: string): void {
    const check = this.#checks.get(schema);
    if (check === undefined) {
      throw new TypeError(`${this.id} has no schema ${schema}`);
    }
    const fault = check(value, name);
    if (fault !== undefined) {
      throw new Fault(`${this.id}: ${fault}`);
    }
  }

  /** Returns the value of a JSON text. Throws a Fault if it does not follow the schema. */
  parse(schema: string, text: string, name: string): unknown {
    let value: unknown;
    try {
      value = JSON.parse(text);
    } catch (error) {
      throw new Fault(`${this.id}: ${name} is no JSON`, { cause: error });
    }
    this.check(schema, value, name);
    return value;
  }
}

/** Makes the check of every schema. A schema can refer to every other, and to itself. */
function checksOf(schemas: Fields): ReadonlyMap<string, Check> {
  const checks = new Map<string, Check>();
  const reference =
    (name: string): Check =>
    (value, place) => {
      const check = checks.get(name);
      if (check === undefined) {
        throw new TypeError(`there is no schema ${name}`);
      }
      return check(value, place);
    };
  const compile: Compile = (schema) => {
    if (typeof schema === "boolean") {
      return demand(() => schema, "is not allowed");
    }
    const fields = schema as Fields;
    return every(
      Object.entries(fields)
        .filter(([keyword]) => !WITHOUT_RULE.has(keyword) && !keyword.startsWith("x-"))
        .map(([keyword, said]) => {
          if (keyword === "$ref") {
            return reference(String(said).replace("#/$defs/", ""));
          }
          const rule = Object.hasOwn(RULES, keyword) ? RULES[keyword] : undefined;
          if (rule === undefined) {
            throw new TypeError(`there is no rule for the keyword ${keyword}`);
          }
          return rule(said, compile, fields);
        }),
    );
  };
  for (const [name, schema] of Object.entries(schemas)) {
    checks.set(name, compile(schema));
  }
  return checks;
}
