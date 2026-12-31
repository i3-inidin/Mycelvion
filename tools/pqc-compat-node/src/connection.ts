// One TLS connection with the settings every component uses: 1.3, X25519MLKEM768, ML-DSA-65.

import { once } from "node:events";
import { readFileSync } from "node:fs";
import type { AddressInfo } from "node:net";
import { join } from "node:path";
import tls from "node:tls";

/** The name in the certificate of every server in these tests. */
const PEER = "peer.test";

const GREETING = "greetings from node\n";

/** Prints the address, accepts one connection, sends its first line back and prints a report. */
export async function serve(directory: string): Promise<void> {
  const server = tls.createServer(settings(directory, "server"));
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  console.log(`127.0.0.1:${String((server.address() as AddressInfo).port)}`);
  const socket = await firstConnection(server);
  server.close();
  const line = await firstLine(socket);
  report(socket);
  socket.end(line);
}

/** Opens one connection, sends a line, expects it back and prints a report. */
export async function dial(directory: string, address: string): Promise<void> {
  const [host, port] = address.split(":");
  const target = { host, port: Number(port), servername: PEER };
  const socket = tls.connect({ ...settings(directory, "client"), ...target });
  socket.write(GREETING);
  const answer = await firstLine(socket);
  if (answer !== GREETING) {
    throw new Error(`got ${JSON.stringify(answer)} back`);
  }
  report(socket);
  socket.end();
}

/** Returns the settings of a component with the certificate of one role, server or client. */
function settings(
  directory: string,
  role: string,
): tls.SecureContextOptions & tls.CommonConnectionOptions {
  const read = (name: string): string => readFileSync(join(directory, name), "utf8");
  return {
    minVersion: "TLSv1.3",
    ecdhCurve: "X25519MLKEM768",
    sigalgs: "mldsa65",
    ca: read("authority.pem"),
    cert: read(`${role}.pem`),
    key: read(`${role}.key`),
    requestCert: true,
    rejectUnauthorized: true,
  };
}

/** Waits for one client. One that the server refuses is an error. */
function firstConnection(server: tls.Server): Promise<tls.TLSSocket> {
  return new Promise((resolve, reject) => {
    server.once("secureConnection", resolve);
    server.once("tlsClientError", reject);
  });
}

/** Returns the first line that the other side sends. */
function firstLine(socket: tls.TLSSocket): Promise<string> {
  return new Promise((resolve, reject) => {
    let text = "";
    socket.setEncoding("utf8");
    socket.on("data", (part: string) => {
      text += part;
      if (text.endsWith("\n")) {
        resolve(text);
      }
    });
    socket.once("error", reject);
    socket.once("close", () => {
      reject(new Error("the connection ended early"));
    });
  });
}

/** Prints what a connection used. Node.js tells only a client which group it was. */
function report(socket: tls.TLSSocket): void {
  const exchange = socket.getEphemeralKeyInfo();
  const peer = socket.getPeerX509Certificate();
  const used = {
    version: socket.getProtocol(),
    group: exchange !== null && "name" in exchange ? exchange.name : null,
    peer: peer?.subjectAltName?.replace("DNS:", ""),
    signature: peer?.signatureAlgorithm,
  };
  console.log(JSON.stringify(used));
}
