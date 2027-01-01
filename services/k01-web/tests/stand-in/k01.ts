// A stand-in for K01 that runs inside a test. It gives out the application, signs everybody in and
// answers what a test wants. For the person at the browser it behaves as K01 does (K01 LLD part 4).

import { once } from "node:events";
import { readFile } from "node:fs/promises";
import { createServer, type IncomingMessage, type Server, type ServerResponse } from "node:http";
import type { AddressInfo } from "node:net";
import { extname, join } from "node:path";
import { text } from "node:stream/consumers";
import { setTimeout } from "node:timers/promises";

import { Contract, type Operation } from "@mycelvion/contract";

import api from "../../src/adapters/k01/generated/k01.api.v1.json" with { type: "json" };
import type { HaltOrder } from "../../src/adapters/k01/generated/k01.api.v1.ts";
import web from "../../src/adapters/k01/generated/k01.web.v1.json" with { type: "json" };
import { lead, linkOfOthers, PROTECTION, refuse, say } from "./answers.ts";
import { Brake } from "./brake.ts";
import { Desk } from "./desk.ts";
import { Letterbox } from "./letterbox.ts";

/** The reference of everything that this K01 answers. */
export const RUN = "019b7000-0000-7000-8000-000000000001";

const API = Contract.load("k01.api.v1", api);
const WEB = Contract.load("k01.web.v1", web);
const OPERATIONS = [...WEB.operations, ...API.operations];
const CONVERSATION = "019b7000-0000-7000-8000-000000000002";
const COOKIE = "session=open";
const PROOF = "proof-".padEnd(43, "x");
const MINUTE = 60_000;
const TYPES: Readonly<Record<string, string>> = {
  ".css": "text/css",
  ".html": "text/html",
  ".js": "text/javascript",
  ".svg": "image/svg+xml",
  ".txt": "text/plain",
};

/** A K01 for one test. */
export class K01 {
  /** Where the browser finds it. */
  readonly address: string;
  /** Where the browser finds pages of others, such as the IDM. */
  readonly elsewhere: string;
  /** The operations that somebody has called, in their order. */
  readonly called: string[] = [];
  /** Requests that K01 would not get from its application. */
  readonly faults: string[] = [];
  /** The questions that people have asked, for a test to answer them. */
  readonly desk = new Desk();
  /** The messages for the person. */
  readonly letterbox = new Letterbox();
  /** The halts, and who may do what with them. */
  readonly brake = new Brake();
  /** Operations that fail, with the code of their error; without one there is no answer at all. */
  readonly failing = new Map<string, string | undefined>();
  /** Operations whose answer gets lost after K01 has done what the person wanted. */
  readonly losing = new Set<string>();
  /** The areas of the person. */
  areas = ["estonia"];
  /** The area in which they work. */
  area = "estonia";
  /** Whether K02 refuses a token for another area, because the person has lost it. */
  refusesAreas = false;
  /** The connections to IDMs that a link can name. */
  readonly connections = ["partners"];
  /** Whether the browser of the person keeps cookies. */
  hasCookies = true;
  /** Who is signed in. */
  person = `p-${"0".repeat(26)}`;
  /** When the session ends if nobody uses it, in milliseconds. A sign-in sets both times. */
  unusedUntil = 0;
  /** When it ends in any case. */
  ends = 0;
  /** Operations that take their time, in milliseconds. */
  readonly slow = new Map<string, number>();
  /** Whether somebody has ended the session, so that nothing brings it back. */
  #isGone = true;
  readonly #files: string;
  readonly #server: Server;
  #wanted = "/";
  /** The connection of the sign-in that has begun last, and that of the session. */
  #named: string | undefined;
  #connection: string | undefined;

  private constructor(files: string, server: Server) {
    const { port } = server.address() as AddressInfo;
    this.address = `http://localhost:${String(port)}`;
    this.elsewhere = `http://127.0.0.1:${String(port)}`;
    this.#files = files;
    this.#server = server;
    server.on("request", (request, response) => {
      void this.#answer(request, response);
    });
  }

  /** Starts a K01 that gives out the files of a directory. */
  static async start(files: string): Promise<K01> {
    const server = createServer().listen(0, "127.0.0.1");
    await once(server, "listening");
    return new K01(files, server);
  }

  /** Ends it, whatever is still open. */
  stop(): void {
    this.#server.closeAllConnections();
    this.#server.close();
  }

  async #answer(request: IncomingMessage, response: ServerResponse): Promise<void> {
    const { pathname, searchParams } = new URL(request.url ?? "", this.address);
    const link = linkOfOthers(this.address, pathname, searchParams.get("connection"));
    if (link !== undefined) {
      // Another name is another site: the first request after it brings no cookie of ours along.
      response.setHeader("Content-Type", "text/html");
      response.end(`<!doctype html><title>${pathname}</title>${link}`);
      return;
    }
    const operation = OPERATIONS.find((each) => fits(each, request.method, pathname));
    if (operation === undefined) {
      this.faults.push(`${String(request.method)} ${pathname} is not in the contract`);
      response.writeHead(404).end();
      return;
    }
    this.called.push(operation.id);
    for (const [name, value] of Object.entries({ ...PROTECTION, "Mycelvion-Run": RUN })) {
      response.setHeader(name, value);
    }
    if (this.failing.has(operation.id)) {
      refuse(response, this.failing.get(operation.id));
    } else if (operation.security.length > 0 && !this.#knows(request)) {
      this.#isGone ||= operation.id === "signOut";
      refuse(response, this.losing.has(operation.id) ? undefined : "forbidden.signed_out");
    } else if (this.#isElsewhere(operation, request)) {
      refuse(response, "conflict.area");
    } else {
      this.#checkProof(operation, request);
      if (this.brake.knows(operation.id)) {
        await this.#halt(operation, request, response, { pathname, searchParams });
      } else if (operation.request === null) {
        const isLink = request.headers["sec-fetch-site"] !== "same-origin";
        await this.#serve(operation, response, pathname, searchParams, isLink);
      } else {
        await this.#take(operation, response, pathname, await this.#bodyOf(operation, request));
      }
    }
  }

  /** Takes what a person wants with halts. */
  async #halt(
    operation: Operation,
    request: IncomingMessage,
    response: ServerResponse,
    { pathname, searchParams }: Pick<URL, "pathname" | "searchParams">,
  ): Promise<void> {
    const body = operation.request && (await this.#bodyOf(operation, request));
    const key = request.headers["idempotency-key"]?.toString();
    if (this.#isOfAnotherArea(operation.id, body)) {
      refuse(response, "forbidden.denied");
      return;
    }
    const wish = { path: pathname, searchParams, body, key };
    this.brake.answer(operation.id, wish, this.person, response);
  }

  /** Tells whether somebody wants to halt an area in which they are not. K03 refuses that. */
  #isOfAnotherArea(operation: string, body: unknown): boolean {
    return (
      operation === "orderHalt" &&
      (body as HaltOrder).scope === "area" &&
      (body as HaltOrder).target !== this.area
    );
  }

  /** Tells whether a request comes over a session that goes on. */
  #knows({ headers }: IncomingMessage): boolean {
    const isInTime = Date.now() < Math.min(this.unusedUntil, this.ends);
    return headers.cookie === COOKIE && isInTime && !this.#isGone;
  }

  /** Tells whether a request is for another area than that of the session. It has to name one. */
  #isElsewhere({ id, parameters }: Operation, { headers }: IncomingMessage): boolean {
    if (!parameters.some(({ name }) => name === "Mycelvion-Area")) {
      return false;
    }
    const area = headers["mycelvion-area"];
    if (area === undefined) {
      this.faults.push(`${id} does not say for which area it is`);
    }
    return area !== this.area;
  }

  /** Lets the session wait for the whole time again. */
  #renew(): void {
    this.unusedUntil = Date.now() + 30 * MINUTE;
  }

  /** Takes what a person has written. */
  async #take(
    { id }: Operation,
    response: ServerResponse,
    path: string,
    body: unknown,
  ): Promise<void> {
    switch (id) {
      case "startConversation": {
        const conversation = { id: CONVERSATION, created: new Date().toISOString() };
        response.writeHead(201, { "Content-Type": "application/json" });
        response.end(JSON.stringify(conversation));
        return;
      }
      case "ask":
        if (!path.includes(`/${CONVERSATION}/`)) {
          this.faults.push(`nobody has begun the conversation of ${path}`);
        }
        this.desk.take(body as { readonly question: string }, response);
        return;
      case "chooseArea":
        await setTimeout(this.slow.get(id) ?? 0);
        if (this.refusesAreas) {
          this.#isGone = true;
          refuse(response, "forbidden.signed_out");
          return;
        }
        ({ area: this.area } = body as { readonly area: string });
        this.#renew();
        if (this.losing.has(id)) {
          response.destroy();
          return;
        }
        say(response, this.#session());
        return;
      case "seenMessages":
        this.letterbox.note(body as { readonly messages: readonly string[] });
        response.writeHead(204).end();
        return;
      default:
        refuse(response, "unavailable.not_built");
    }
  }

  /** Returns what a request holds. What the contract does not allow is a fault. */
  async #bodyOf(operation: Operation, message: IncomingMessage): Promise<unknown> {
    const { id, request } = operation;
    const body: unknown = JSON.parse(await text(message));
    try {
      const contract = [...WEB.operations].includes(operation) ? WEB : API;
      contract.check(request?.content["application/json"] ?? "", body, id);
    } catch (error) {
      this.faults.push(String(error));
    }
    return body;
  }

  async #serve(
    { id }: Operation,
    response: ServerResponse,
    path: string,
    query: URLSearchParams,
    isLink: boolean,
  ): Promise<void> {
    switch (id) {
      case "openApplication":
      case "openConversation":
      case "openMessages":
      case "openHalts":
        await this.#give(response, "index.html");
        return;
      case "getAsset":
        await this.#give(response, path);
        return;
      case "signIn":
        this.#signIn(response, query, isLink);
        return;
      case "signedIn":
        this.#begin(response);
        return;
      case "getSession":
        say(response, this.#session());
        return;
      case "glanceAtSession":
        say(response, { session: this.#session(), messages: this.letterbox.count() });
        return;
      case "continueSession":
        await setTimeout(this.slow.get(id) ?? 0);
        this.#goOn(response);
        return;
      case "myMessages":
        say(response, this.letterbox.give(query));
        return;
      case "signOut":
        this.#signOut(response, query);
        return;
      default:
        refuse(response, "unavailable.not_built");
    }
  }

  /** Leads to the IDM of a connection. Only the application itself can begin a sign-in. */
  #signIn(response: ServerResponse, query: URLSearchParams, isLink: boolean): void {
    const connection = query.get("connection");
    const named = connection === null ? "" : `?connection=${connection}`;
    if (isLink) {
      lead(response, `${query.get("return_to") ?? "/"}${named}`);
    } else if (connection !== null && !this.connections.includes(connection)) {
      response.setHeader("Content-Type", "text/html");
      const link = `<a href="/sign-in">to the sign-in</a>`;
      response.writeHead(400);
      response.end(`<!doctype html><title>K01</title>This address is wrong. ${link}`);
    } else {
      this.#wanted = query.get("return_to") ?? "/";
      this.#named = connection ?? undefined;
      lead(response, `${this.elsewhere}/idm${named}`);
    }
  }

  /** Ends the session. One that goes on stays if the page has only taken it for over. */
  #signOut(response: ServerResponse, query: URLSearchParams): void {
    if (query.get("only_if_over") === "true") {
      refuse(response, "conflict.goes_on");
      return;
    }
    this.#isGone = true;
    if (this.losing.has("signOut")) {
      response.destroy();
      return;
    }
    response.setHeader("Set-Cookie", "session=; Path=/; HttpOnly; Max-Age=0");
    response.writeHead(204).end();
  }

  /** Begins a session and leads to the page that the person wanted. */
  #begin(response: ServerResponse): void {
    this.#renew();
    this.ends = Date.now() + 480 * MINUTE;
    this.#isGone = false;
    this.#connection = this.#named;
    if (this.hasCookies) {
      response.setHeader("Set-Cookie", `${COOKIE}; Path=/; HttpOnly; SameSite=Strict`);
    }
    lead(response, this.#wanted);
  }

  /** Goes on with the session, also when the time has run out while K02 worked on the answer. */
  #goOn(response: ServerResponse): void {
    if (this.#isGone) {
      refuse(response, "forbidden.signed_out");
      return;
    }
    this.#renew();
    say(response, this.#session());
  }

  async #give(response: ServerResponse, file: string): Promise<void> {
    response.setHeader("Content-Type", TYPES[extname(file)] ?? "");
    response.end(await readFile(join(this.#files, file)));
  }

  #session(): object {
    const at = (time: number): string => new Date(time).toISOString();
    return {
      person: this.person,
      area: this.area,
      areas: this.areas,
      ...(this.#connection !== undefined && { connection: this.#connection }),
      halted: this.brake.standstills,
      signed_in: at(this.ends - 480 * MINUTE),
      unused_until: at(Math.min(this.unusedUntil, this.ends)),
      ends: at(this.ends),
      now: at(Date.now()),
      csrf: PROOF,
    };
  }

  #checkProof({ id, security }: Operation, { headers }: IncomingMessage): void {
    const isProven =
      headers["mycelvion-csrf"] === PROOF && headers["sec-fetch-site"] === "same-origin";
    if (security.some((way) => way.includes("csrf")) && !isProven) {
      this.faults.push(`${id} came without the proof that it is from the application`);
    }
  }
}

/** Tells whether a request is for an operation. */
function fits(operation: Operation, method: string | undefined, path: string): boolean {
  const pattern = operation.path.replaceAll(/\{\w+\}/g, "[^/]+");
  return operation.method === method && new RegExp(`^${pattern}$`).test(path);
}
