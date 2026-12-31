// Tests what the build makes, because K01 gives these files out as they are.

import assert from "node:assert/strict";
import { mkdir, mkdtemp, readdir, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, test } from "node:test";

import { Client, Contract } from "@mycelvion/contract";

import { buildInto } from "../build/build.ts";
import { licencesOf } from "../build/licences.ts";
import contract from "../src/adapters/k01/generated/k01.web.v1.json" with { type: "json" };
import type { Operations } from "../src/adapters/k01/generated/k01.web.v1.ts";

const directory = await mkdtemp(join(tmpdir(), "k01-web-"));
after(() => rm(directory, { recursive: true }));
await buildInto(join(directory, "first"), "1.2.3", join(directory, "packages"));
const page = await readFile(join(directory, "first", "index.html"), "utf8");
const files = await readdir(join(directory, "first", "assets"));

test("the page names all files, and nothing else", () => {
  const named = [...page.matchAll(/(?:src|href)="([^"]*)"/g)].map(([, address]) => address);
  assert.deepEqual(named.sort(), files.map((file) => `/assets/${file}`).sort());
  assert.match(page, /<meta name="version" content="1\.2\.3" \/>/);
  assert.doesNotMatch(page, /%/);
});

test("the page has nothing that the content security policy of K01 forbids", () => {
  assert.doesNotMatch(page, /<style|<script(?![^>]* src=)| style=| on[a-z]+=/);
});

test("K01 has an address for every file", () => {
  const options = { base: "", timeout: 1, silence: 1 };
  const client = new Client<Operations>(Contract.load("k01.web.v1", contract), options);
  for (const file of files) {
    assert.equal(client.address("getAsset", { file }), `/assets/${file}`);
  }
});

test("whoever gets the script gets the licences of everything in it", async () => {
  const [file = ""] = files.filter((each) => each.startsWith("licences-"));
  const licences = await readFile(join(directory, "first", "assets", file), "utf8");
  const names = [...licences.matchAll(/^(\S+) \d+\.\d+\.\d+ \(MIT\)$/gm)].map(([, name]) => name);
  assert.deepEqual(names, ["react", "react-dom", "scheduler"]);
  assert.match(licences, /^Mycelvion is free software/);
});

test("a scan of the image finds the packages that are in the script", async () => {
  const found = (await readdir(join(directory, "packages"))).sort();
  assert.deepEqual(found, ["react", "react-dom", "scheduler"]);
  for (const name of found) {
    const versions = await readdir(join(directory, "packages", name));
    assert.equal(versions.length, 1);
    const place = join(directory, "packages", name, versions[0] ?? "", "package.json");
    const text = await readFile(place, "utf8");
    const manifest = JSON.parse(text) as Readonly<Record<string, string>>;
    assert.equal(manifest["name"], name);
    assert.match(manifest["version"] ?? "", /^\d+\.\d+\.\d+$/);
    assert.equal(manifest["version"], versions[0]);
    assert.equal(manifest["license"], "MIT");
  }
});

test("a package without a licence text stops the build", async () => {
  const unit = join(directory, "unit");
  await mkdir(join(unit, "node_modules", "@some", "lamp"), { recursive: true });
  const manifest = JSON.stringify({ name: "@some/lamp", version: "1.0.0", license: "MIT" });
  await writeFile(join(unit, "node_modules", "@some", "lamp", "package.json"), manifest);
  const inside = ["src/main.tsx", "node_modules/@some/lamp/index.js"];
  await assert.rejects(licencesOf(unit, inside), /@some\/lamp has no licence text/);
});

test("the same source gives the same files", async () => {
  await buildInto(join(directory, "second"), "1.2.3");
  assert.deepEqual(await readdir(join(directory, "second", "assets")), files);
  await assert.rejects(buildInto(join(directory, "third"), '1"><script>'), /cannot be a version/);
});
