// The Node.js side of the compatibility tests in tools/pqc-compat. It accepts or opens one TLS
// connection the way a component does (guideline 7.4). All input is in a directory that the test
// fills. An error ends the program, and Node.js prints it.

import process from "node:process";

import { dial, serve } from "./connection.ts";

const LONGEST_RUN = 20_000;

setTimeout(() => {
  throw new Error("the connection hangs");
}, LONGEST_RUN).unref();

const [task, ...words] = process.argv.slice(2);
const [directory = "", address = ""] = words;
if (task === "serve" && words.length === 1) {
  await serve(directory);
} else if (task === "dial" && words.length === 2) {
  await dial(directory, address);
} else {
  throw new Error("usage: main.ts serve <directory> | dial <directory> <address>");
}
