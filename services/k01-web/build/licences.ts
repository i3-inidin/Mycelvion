// Collects the licences of the packages that are in the script: whoever gets the script gets them.

import { readdir, readFile } from "node:fs/promises";
import { join } from "node:path";

const OURS = `Mycelvion is free software under the GNU Affero General Public License, version 3.
Its source code: https://github.com/i3-inidin/Mycelvion

This application also contains the packages below.
`;

/** The parts of a package.json that name a package. */
interface Manifest {
  readonly name: string;
  readonly version: string;
  readonly license: string;
}

/**
 * Returns the licences of all packages from which files went into the script. Throws an error if
 * one has no licence text.
 */
export async function licencesOf(unit: string, files: readonly string[]): Promise<string> {
  const packages = new Set<string>();
  for (const file of files) {
    const [, directory] = /^(.*node_modules\/(?:@[^/]+\/)?[^/]+)\//.exec(file) ?? [];
    if (directory !== undefined) {
      packages.add(join(unit, directory));
    }
  }
  const texts = await Promise.all([...packages].map(licenceOf));
  return [OURS, ...texts.sort()].join(`\n${"-".repeat(80)}\n\n`);
}

/** Returns name, version and licence text of a package. */
async function licenceOf(directory: string): Promise<string> {
  const manifest = await readFile(join(directory, "package.json"), "utf8");
  const { name, version, license } = JSON.parse(manifest) as Manifest;
  const file = (await readdir(directory)).find((each) => /^licen[cs]e(\.|$)/i.test(each));
  if (file === undefined) {
    throw new Error(`${name} has no licence text`);
  }
  return `${name} ${version} (${license})\n\n${await readFile(join(directory, file), "utf8")}`;
}
