// Calls the operations of a contract. What is sent and what comes back is checked against it, so
// that a program never works with a value that is something else than its type says (I-21).

import { decodeProblem, readProblem } from "@mycelvion/problem";

import { type Contract, Fault, type Operation, type Schemas } from "./contract.ts";
import { messagesOf } from "./events.ts";
import { Exchange } from "./exchange.ts";

const JSON_TYPE = "application/json";
const PROBLEM_TYPE = "application/problem+json";
const STREAM_TYPE = "text/event-stream";

/** The event with which a stream ends that failed after it had begun; its data is the error. */
const ERROR = "error";

/** What the generated types say about every operation of a contract. */
type Shapes<Operations> = Readonly<
  Record<
    keyof Operations,
    { readonly input: object; readonly answers: object; readonly events?: object }
  >
>;

/** The names of the operations that answer with a stream. */
type Streaming<Operations> = {
  [Id in keyof Operations]: Operations[Id] extends { readonly events: object } ? Id : never;
}[keyof Operations];

/** An answer without an error; it has one form for every status that the contract names. */
export type Answer<Operations extends Shapes<Operations>, Id extends keyof Operations> = {
  [Status in keyof Operations[Id]["answers"]]: {
    readonly status: Status;
    readonly body: Operations[Id]["answers"][Status];
    /** The run that the provider has named. */
    readonly run: string | undefined;
  };
}[keyof Operations[Id]["answers"]];

/** An event of a stream; it has one form for every name. An error ends the stream instead. */
export type StreamEvent<Operations, Id extends keyof Operations> = Operations[Id] extends {
  readonly events: infer Events;
}
  ? {
      [Name in Exclude<keyof Events, typeof ERROR>]: {
        readonly name: Name;
        readonly data: Events[Name];
      };
    }[Exclude<keyof Events, typeof ERROR>]
  : never;

/** How a client reaches its provider. */
export interface Options {
  /** What stands before the paths of the contract, e.g. https://platform.example. */
  readonly base: string;
  /** Milliseconds until an answer has to be complete, and until a stream has to begin. */
  readonly timeout: number;
  /** Milliseconds for which a stream may be silent. */
  readonly silence: number;
  /** Returns more headers for an operation, e.g. a proof of where the request comes from. */
  readonly headers?: (operation: Operation) => Readonly<Record<string, string>>;
  /** Sends a request; without it, fetch does. */
  readonly send?: (request: Request) => Promise<Response>;
}

/**
 * Calls the operations of one provider; Operations are the generated types of its contract. An
 * operation without a result throws a Failure, and an input that does not follow the contract a
 * Fault. Nothing is sent a second time.
 */
export class Client<Operations extends Shapes<Operations>> {
  readonly #contract: Contract;
  readonly #options: Options;

  constructor(contract: Contract, options: Options) {
    this.#contract = contract;
    this.#options = options;
  }

  /** Returns the address of an operation that a browser opens by itself, such as a page. */
  address<Id extends keyof Operations & string>(id: Id, input: Operations[Id]["input"]): string {
    const given = new Map<string, unknown>(Object.entries(input));
    const target = this.#target(this.#contract.operation(id), given, new Headers());
    return `${this.#options.base}${target}`;
  }

  /** Calls an operation and returns its answer. */
  async call<Id extends keyof Operations & string>(
    id: Id,
    input: Operations[Id]["input"],
    signal?: AbortSignal,
  ): Promise<Answer<Operations, Id>> {
    const operation = this.#contract.operation(id);
    const exchange = new Exchange(id, signal);
    const request = this.#request(operation, input, JSON_TYPE, exchange.signal);
    try {
      const response = await this.#open(exchange, request);
      const schemas = await accepted(operation, exchange, response);
      const body = await this.#body(schemas, exchange, response);
      const answer: unknown = { status: response.status, body, run: exchange.run };
      return answer as Answer<Operations, Id>;
    } catch (error) {
      throw exchange.failure(error);
    } finally {
      exchange.end();
    }
  }

  /**
   * Calls an operation that answers with a stream and returns its events as they come. The caller
   * leaves the loop at the last event: a stream that ends before that is an error. Events that the
   * contract does not name are left out, like fields that a program does not know.
   */
  async *stream<Id extends Streaming<Operations> & string>(
    id: Id,
    input: Operations[Id]["input"],
    signal?: AbortSignal,
  ): AsyncGenerator<StreamEvent<Operations, Id>, void> {
    const operation = this.#contract.operation(id);
    const exchange = new Exchange(id, signal);
    const request = this.#request(operation, input, STREAM_TYPE, exchange.signal);
    try {
      const response = await this.#open(exchange, request);
      const schemas = await accepted(operation, exchange, response);
      if (typeOf(response) !== STREAM_TYPE || own(schemas, STREAM_TYPE) === undefined) {
        throw new Fault(`the answer is no stream but "${typeOf(response)}"`);
      }
      for await (const message of messagesOf(exchange.parts(response, this.#options.silence))) {
        const schema = own(operation.events ?? {}, message.name);
        if (schema === undefined) {
          continue;
        }
        const data = this.#contract.parse(schema, message.data, `the event ${message.name}`);
        if (message.name === ERROR) {
          throw decodeProblem(message.data);
        }
        const event: unknown = { name: message.name, data };
        yield event as StreamEvent<Operations, Id>;
      }
      throw exchange.unreachable(new Error("the stream has ended"));
    } catch (error) {
      throw exchange.failure(error);
    } finally {
      exchange.end();
    }
  }

  #open(exchange: Exchange, request: Request): Promise<Response> {
    exchange.allow(this.#options.timeout);
    return exchange.open((this.#options.send ?? fetch)(request));
  }

  #request(operation: Operation, input: object, accept: string, signal: AbortSignal): Request {
    const given = new Map<string, unknown>(Object.entries(input));
    const headers = new Headers(this.#options.headers?.(operation));
    headers.set("Accept", `${accept}, ${PROBLEM_TYPE}`);
    const target = this.#target(operation, given, headers);
    const body = this.#json(operation, given.get("body"));
    if (body !== null) {
      headers.set("Content-Type", JSON_TYPE);
    }
    return new Request(`${this.#options.base}${target}`, {
      method: operation.method,
      headers,
      body,
      signal,
      // What a cache holds may be out of date, and none of our contracts leads a program elsewhere.
      cache: "no-store",
      redirect: "error",
    });
  }

  /** Returns path and query with their parameters, and puts the others into the headers. */
  #target(operation: Operation, given: ReadonlyMap<string, unknown>, headers: Headers): string {
    let path = operation.path;
    const query = new URLSearchParams();
    for (const { name, in: place, required, schema } of operation.parameters) {
      const value = given.get(name);
      if (value === undefined) {
        if (required) {
          throw new Fault(`${operation.id} lacks ${name}`);
        }
        continue;
      }
      this.#contract.check(schema, value, name);
      // A parameter is a text, a number or a flag; none of our contracts has lists there.
      const text = typeof value === "string" ? value : JSON.stringify(value);
      if (place === "path") {
        path = path.replace(`{${name}}`, segment(text));
      } else if (place === "query") {
        query.set(name, text);
      } else {
        headers.set(name, text);
      }
    }
    return query.size === 0 ? path : `${path}?${query.toString()}`;
  }

  /** Returns the body to send, or null if there is none. */
  #json(operation: Operation, body: unknown): string | null {
    if (body === undefined) {
      if (operation.request?.required === true) {
        throw new Fault(`${operation.id} lacks its body`);
      }
      return null;
    }
    const schema = own(operation.request?.content ?? {}, JSON_TYPE);
    if (schema === undefined) {
      throw new TypeError(`${operation.id} takes no JSON`);
    }
    this.#contract.check(schema, body, "the body");
    return JSON.stringify(body);
  }

  /** Returns what an answer holds: the value of its JSON, its text, or undefined. */
  async #body(schemas: Schemas, exchange: Exchange, response: Response): Promise<unknown> {
    if (Object.keys(schemas).length === 0) {
      return undefined;
    }
    const type = typeOf(response);
    const schema = type === STREAM_TYPE ? undefined : own(schemas, type);
    if (schema === undefined) {
      throw new Fault(`the content type "${type}" is not in the contract`);
    }
    const text = await exchange.text(response);
    if (type === JSON_TYPE) {
      return this.#contract.parse(schema, text, "the answer");
    }
    this.#contract.check(schema, text, "the answer");
    return text;
  }
}

/** Returns the schemas of a good answer. Throws the error if the provider has sent one instead. */
async function accepted(
  operation: Operation,
  exchange: Exchange,
  response: Response,
): Promise<Schemas> {
  const { status, headers } = response;
  if (status >= 400) {
    throw await readProblem({ status, headers, text: () => exchange.text(response) });
  }
  const schemas = own(operation.responses, String(status));
  if (schemas === undefined) {
    throw new Fault(`the status ${String(status)} is not in the contract`);
  }
  return schemas;
}

/** Returns a member of a generated object, but nothing that every object has. */
function own<T>(members: Readonly<Record<string, T>>, name: string): T | undefined {
  return Object.hasOwn(members, name) ? members[name] : undefined;
}

/** Returns the media type of an answer without its parameters. */
function typeOf(response: Response): string {
  const type = response.headers.get("Content-Type") ?? "";
  return type.replace(/;.*$/, "").trim().toLowerCase();
}

/** Returns a text as one part of a path. "." and ".." would lead to another operation. */
function segment(text: string): string {
  if (["", ".", ".."].includes(text)) {
    throw new Fault(`"${text}" cannot stand in a path`);
  }
  return encodeURIComponent(text);
}
