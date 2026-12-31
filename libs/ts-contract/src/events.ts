// Splits a stream into its events (Server-Sent Events), as libs/go-service/eventstream does it.

import { Fault } from "./contract.ts";

/** The longest event, in characters. */
const LONGEST = 4 * 1024 * 1024;

/** One message of a stream. Its name is empty if the sender gives none. */
export interface Message {
  readonly name: string;
  readonly data: string;
}

/**
 * Returns the events of a text that comes in parts. An event that is not complete at the end is
 * lost, as the standard asks for. Throws a Fault if an event is too long.
 */
export async function* messagesOf(parts: AsyncIterable<string>): AsyncGenerator<Message, void> {
  let rest = "";
  let name = "";
  let data: string[] = [];
  let length = 0;
  for await (const part of parts) {
    const lines = `${rest}${part}`.split("\n");
    rest = lines.pop() ?? "";
    for (const line of lines.map((each) => each.replace(/\r$/, ""))) {
      if (line === "") {
        if (data.length > 0) {
          yield { name, data: data.join("\n") };
        }
        [name, data, length] = ["", [], 0];
        continue;
      }
      const [field, value] = fieldOf(line);
      if (field === "event") {
        name = value;
      } else if (field === "data") {
        data.push(value);
        length += value.length;
      }
    }
    if (length + rest.length > LONGEST) {
      throw new Fault(`an event has more than ${String(LONGEST)} characters`);
    }
  }
}

/** Splits a line into name and value. A comment has a value without a name. */
function fieldOf(line: string): [string, string] {
  const end = line.indexOf(":");
  return end < 0 ? [line, ""] : [line.slice(0, end), line.slice(end + 1).replace(/^ /, "")];
}
