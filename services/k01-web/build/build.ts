// Builds the application: one script, one style sheet, the icon, the licences of what is inside,
// and the page that loads them. The names of the files have a hash of their content, so a browser
// may keep them for good, and a page never meets the files of another version.
// Usage: node build/build.ts <directory> <version> [<directory for the names of the packages>]

import { createHash } from "node:crypto";
import { mkdir, readFile, writeFile } from "node:fs/promises";
import { basename, extname, join } from "node:path";
import { argv } from "node:process";

import { build } from "esbuild";

import { describePackages, licencesOf } from "./licences.ts";

const UNIT = join(import.meta.dirname, "..");

/**
 * Writes the application into a directory. The version is what the page tells about itself. Whoever
 * puts the application into an image also names a directory for what the script is made of.
 */
export async function buildInto(
  directory: string,
  version: string,
  packages?: string,
): Promise<void> {
  if (!/^[A-Za-z0-9._-]+$/.test(version)) {
    throw new Error(`"${version}" cannot be a version`);
  }
  const assets = join(directory, "assets");
  await mkdir(assets, { recursive: true });
  const { metafile } = await build({
    absWorkingDir: UNIT,
    entryPoints: [
      { in: "src/main.tsx", out: "app" },
      { in: "src/style.css", out: "app" },
    ],
    entryNames: "[name]-[hash]",
    outdir: assets,
    bundle: true,
    minify: true,
    format: "esm",
    target: "es2024",
    jsx: "automatic",
    define: { "process.env.NODE_ENV": '"production"' },
    // The licences have a file of their own, with their whole text.
    legalComments: "none",
    metafile: true,
  });
  if (packages !== undefined) {
    await describePackages(UNIT, Object.keys(metafile.inputs), packages);
  }
  const names = new Map([["version", version]]);
  for (const output of Object.keys(metafile.outputs)) {
    names.set(`app${extname(output)}`, basename(output));
  }
  const others = {
    "icon.svg": await readFile(join(UNIT, "src", "icon.svg")),
    "licences.txt": Buffer.from(await licencesOf(UNIT, Object.keys(metafile.inputs))),
  };
  for (const [name, content] of Object.entries(others)) {
    const hash = createHash("sha256").update(content).digest("hex").slice(0, 8);
    const file = name.replace(".", `-${hash}.`);
    names.set(name, file);
    await writeFile(join(assets, file), content);
  }
  const page = await readFile(join(UNIT, "src", "index.html"), "utf8");
  await writeFile(join(directory, "index.html"), completed(page, names));
}

/** Puts the version and the names of the files into the page. */
function completed(page: string, names: ReadonlyMap<string, string>): string {
  return page.replaceAll(/%([a-z.]+)%/g, (_, name: string) => {
    const value = names.get(name);
    if (value === undefined) {
      throw new Error(`the page names ${name}, which is not there`);
    }
    return value;
  });
}

if (import.meta.main) {
  const [directory, version, packages] = argv.slice(2);
  if (directory === undefined || version === undefined) {
    throw new Error("usage: node build/build.ts <directory> <version> [<directory for packages>]");
  }
  await buildInto(directory, version, packages);
}
