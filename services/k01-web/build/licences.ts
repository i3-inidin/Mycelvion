// Says which packages of others are in the script, and collects their licences: whoever gets the
// script gets them.

import { mkdir, readdir, readFile, writeFile } from "node:fs/promises";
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
  const texts = await Promise.all(packagesOf(unit, files).map(licenceOf));
  return [OURS, ...texts.sort()].join(`\n${"-".repeat(80)}\n\n`);
}

/**
 * Writes name, version and licence of these packages into a directory, each as its package.json in
 * <name>/<version>, because the script can have two versions of one package.
 * The script itself does not say what it is made of, so a scan of the image looks here (guideline
 * 6.4).
 */
export async function describePackages(
  unit: string,
  files: readonly string[],
  directory: string,
): Promise<void> {
  for (const source of packagesOf(unit, files)) {
    const { name, version, license } = await manifestOf(source);
    const place = join(directory, name, version);
    await mkdir(place, { recursive: true });
    await writeFile(join(place, "package.json"), JSON.stringify({ name, version, license }));
  }
}

/** Returns the directories of the packages from which files went into the script. */
function packagesOf(unit: string, files: readonly string[]): readonly string[] {
  const packages = new Set<string>();
  for (const file of files) {
    const [, directory] = /^(.*node_modules\/(?:@[^/]+\/)?[^/]+)\//.exec(file) ?? [];
    if (directory !== undefined) {
      packages.add(join(unit, directory));
    }
  }
  return [...packages];
}

async function manifestOf(directory: string): Promise<Manifest> {
  return JSON.parse(await readFile(join(directory, "package.json"), "utf8")) as Manifest;
}

/** Returns name, version and licence text of a package. */
async function licenceOf(directory: string): Promise<string> {
  const { name, version, license } = await manifestOf(directory);
  const file = (await readdir(directory)).find((each) => /^licen[cs]e(\.|$)/i.test(each));
  if (file === undefined) {
    throw new Error(`${name} has no licence text`);
  }
  return `${name} ${version} (${license})\n\n${await readFile(join(directory, file), "utf8")}`;
}
