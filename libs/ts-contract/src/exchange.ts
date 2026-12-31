// One request and its answer: how long they may take, and what the caller learns if they fail.

import { NotAProblem, Problem } from "@mycelvion/problem";

import { Fault } from "./contract.ts";
import { Failure } from "./failure.ts";

/** The longest answer that is not a stream, in characters. */
const LONGEST = 4 * 1024 * 1024;

/** The header in which a provider names the run of an answer. */
const RUN = "Mycelvion-Run";

/** One request and its answer. */
export class Exchange {
  /** Ends the request, at the end of the time or when the caller wants it. */
  readonly signal: AbortSignal;
  readonly #operation: string;
  readonly #caller: AbortSignal | undefined;
  readonly #controller = new AbortController();
  #timer: ReturnType<typeof setTimeout> | undefined;
  #run: string | undefined;

  constructor(operation: string, caller: AbortSignal | undefined) {
    this.#operation = operation;
    this.#caller = caller;
    this.signal = AbortSignal.any([this.#controller.signal, ...(caller ? [caller] : [])]);
  }

  /** The run that the provider has named in its answer. */
  get run(): string | undefined {
    return this.#run;
  }

  /** Lets the exchange go on for so many milliseconds from now, whatever was said before. */
  allow(milliseconds: number): void {
    clearTimeout(this.#timer);
    this.#timer = setTimeout(() => {
      this.#controller.abort(new Error(`nothing came for ${String(milliseconds)} ms`));
    }, milliseconds);
  }

  /** Ends the exchange, even if there is more to come. */
  end(): void {
    clearTimeout(this.#timer);
    this.#controller.abort();
  }

  /** Waits for the beginning of the answer. */
  async open(answer: Promise<Response>): Promise<Response> {
    const response = await this.#reach(answer);
    this.#run = response.headers.get(RUN) ?? undefined;
    return response;
  }

  /**
   * Returns the text of an answer in the parts in which it comes. If a time for silence is given,
   * the exchange may go on as long as something comes within it.
   */
  async *parts(response: Response, silence?: number): AsyncGenerator<string, void> {
    const body: ReadableStream<Uint8Array> | null = response.body;
    if (body === null) {
      return;
    }
    const reader = body.getReader();
    const decoder = new TextDecoder("utf-8", { fatal: true });
    for (;;) {
      if (silence !== undefined) {
        this.allow(silence);
      }
      const { done, value } = await this.#reach(reader.read());
      yield decoded(decoder, value, !done);
      if (done) {
        return;
      }
    }
  }

  /** Returns the whole text of an answer. */
  async text(response: Response): Promise<string> {
    let text = "";
    for await (const part of this.parts(response)) {
      text += part;
      if (text.length > LONGEST) {
        throw new Fault(`the answer has more than ${String(LONGEST)} characters`);
      }
    }
    return text;
  }

  /** Returns what the caller learns of an error. A fault of this program stays what it is. */
  failure(error: unknown): unknown {
    if (error instanceof Problem) {
      return new Failure("refused", this.#operation, this.#run, error);
    }
    if (error instanceof Fault || error instanceof NotAProblem) {
      return new Failure("bad_answer", this.#operation, this.#run, error);
    }
    return error;
  }

  /** Returns what the caller learns if nothing comes from the provider, or no more. */
  unreachable(cause: unknown): Failure {
    return new Failure("unreachable", this.#operation, this.#run, cause);
  }

  /** Waits for the network. A caller that has ended the call gets the reason that it gave. */
  async #reach<T>(work: Promise<T>): Promise<T> {
    try {
      return await work;
    } catch (error) {
      this.#caller?.throwIfAborted();
      throw this.unreachable(error);
    }
  }
}

/** Decodes a part of a text. Throws a Fault at bytes that are no UTF-8. */
function decoded(decoder: TextDecoder, bytes: Uint8Array | undefined, stream: boolean): string {
  try {
    return decoder.decode(bytes, { stream });
  } catch (error) {
    throw new Fault("the answer is no text", { cause: error });
  }
}
